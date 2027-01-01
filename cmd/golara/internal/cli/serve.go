package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/cmd/golara/internal/dock"
	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

// serveConfig configures golara serve.
type serveConfig struct {
	pkg      string        // the main package to build ("." by default)
	root     string        // the directory watched for changes
	views    string        // the Katana views directory, regenerated first
	lines    bool          // line directives in generated views
	watch    bool          // rebuild and restart on changes
	interval time.Duration // how often the tree is polled
	args     []string      // arguments for the application
	out      io.Writer
}

func newServeCmd() *cobra.Command {
	cfg := serveConfig{pkg: ".", root: ".", views: defaultViewsDir, lines: true, interval: 300 * time.Millisecond}
	cmd := &cobra.Command{
		Use:   "serve [package] [-- app arguments]",
		Short: "Build and run the application, rebuilding it on changes with --watch",
		Long: "serve compiles the Katana views (" + defaultViewsDir + "), builds the main package " +
			"(the current directory by default) and runs it with the arguments after --. " +
			"With --watch it polls the project for changed Go files, templates and go.mod, " +
			"then regenerates the views, rebuilds and restarts the application; a failed " +
			"build leaves the running one in place. A changed .env restarts it without " +
			"a build.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if at := cmd.ArgsLenAtDash(); at >= 0 {
				cfg.args = args[at:]
				args = args[:at]
			}
			if len(args) > 1 {
				return errors.New("serve takes at most one package")
			}
			if len(args) == 1 {
				cfg.pkg = args[0]
			}
			cfg.out = cmd.OutOrStdout()
			// SIGTERM is how Docker stops a container: the application must
			// end its requests and jobs, not die with this process.
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return serve(ctx, cfg)
		},
	}
	cmd.Flags().BoolVar(&cfg.watch, "watch", false, "rebuild and restart when Go files, templates, go.mod or .env change")
	cmd.Flags().StringVar(&cfg.views, "views", cfg.views, "the Katana views directory (skipped when missing)")
	cmd.Flags().StringVar(&cfg.root, "root", cfg.root, "the directory watched for changes")
	cmd.Flags().BoolVar(&cfg.lines, "lines", true, "add /*line*/ directives to the generated views")
	cmd.Flags().DurationVar(&cfg.interval, "interval", cfg.interval, "how often --watch polls for changes")
	return cmd
}

// serve runs the build-and-run loop until ctx ends or, without watch,
// the application exits.
func serve(ctx context.Context, cfg serveConfig) error {
	tmp, err := os.MkdirTemp("", "golara-serve-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	bin := filepath.Join(tmp, "app")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	out := &lockedWriter{w: cfg.out}
	var app *appProcess
	defer func() { app.stop() }()
	build := func() bool {
		if err := genViews(cfg); err != nil {
			fmt.Fprintf(out, "golara serve: views: %v\n", err)
			return false
		}
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, cfg.pkg)
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Run(); err != nil {
			if ctx.Err() == nil {
				fmt.Fprintf(out, "golara serve: build failed: %v\n", err)
			}
			return false
		}
		return true
	}
	// Snapshots are taken before building, so a file saved during a build
	// is seen as a change after it. The files a build generates are not in
	// them.
	last := snapshot(cfg.root, cfg.views)
	if !build() {
		if !cfg.watch {
			return errors.New("serve: build failed")
		}
	} else {
		app = startApp(bin, cfg.args, out)
	}
	if !cfg.watch {
		if app == nil {
			return nil
		}
		select {
		case <-app.done:
			return app.err
		case <-ctx.Done():
			return nil
		}
	}
	fmt.Fprintf(out, "golara serve: watching %s\n", cfg.root)
	tick := time.NewTicker(cfg.interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		now := snapshot(cfg.root, cfg.views)
		if sameSnapshot(last, now) {
			continue
		}
		// The application reads .env when it starts, so new settings need a
		// restart but no build. Without an application to restart (the
		// first build failed), build.
		envOnly := sameSnapshot(withoutEnv(last), withoutEnv(now))
		last = now
		if app != nil && envOnly {
			fmt.Fprintln(out, "golara serve: .env changed, restarting")
			app.stop()
			app = startApp(bin, cfg.args, out)
			continue
		}
		if !build() {
			continue
		}
		fmt.Fprintln(out, "golara serve: restarting")
		app.stop()
		app = startApp(bin, cfg.args, out)
	}
}

func genViews(cfg serveConfig) error {
	if st, err := os.Stat(cfg.views); err != nil || !st.IsDir() {
		return nil
	}
	if err := compilerTooOld(cfg.root); err != nil {
		return err
	}
	files, err := compiler.Generate(compiler.Options{Dir: cfg.views, LineDirectives: cfg.lines})
	if err != nil {
		return err
	}
	_, _, err = compiler.WriteFiles(cfg.views, files)
	return err
}

// appProcess is the running application; done is closed when it has
// exited, with err set.
type appProcess struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

func startApp(bin string, args []string, out io.Writer) *appProcess {
	cmd := exec.Command(bin, args...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = out, out, os.Stdin
	p := &appProcess{cmd: cmd, done: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(out, "golara serve: start: %v\n", err)
		p.err = err
		close(p.done)
		return p
	}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	return p
}

// stop ends the application: an interrupt first where the platform
// supports it, then a kill after a grace period.
func (p *appProcess) stop() {
	if p == nil || p.cmd.Process == nil {
		return
	}
	select {
	case <-p.done:
		return
	default:
	}
	if runtime.GOOS == "windows" || p.cmd.Process.Signal(os.Interrupt) != nil {
		_ = p.cmd.Process.Kill()
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-time.After(5 * time.Second): // the process is gone; its output pipe may linger
		}
	}
}

// fileStamp identifies a version of a watched file.
type fileStamp struct {
	mod  time.Time
	size int64
}

// snapshot records the Go files, templates and module files under the
// roots, skipping hidden directories, vendor, node_modules and generated
// views, and the environment files in the roots themselves.
func snapshot(roots ...string) map[string]fileStamp {
	out := map[string]fileStamp{}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if path != root && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			watched := isEnvFile(name) && filepath.Dir(path) == filepath.Clean(root) ||
				strings.HasSuffix(name, compiler.Suffix) || name == "go.mod" || name == "go.sum" ||
				strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, ".katana.go")
			if !watched {
				return nil
			}
			if info, err := d.Info(); err == nil {
				out[path] = fileStamp{info.ModTime(), info.Size()}
			}
			return nil
		})
	}
	return out
}

// isEnvFile reports whether name is a file the application may read its
// settings from: .env, or .env.<APP_ENV>.
func isEnvFile(name string) bool {
	return name == ".env" || strings.HasPrefix(name, ".env.") && name != ".env.example"
}

// withoutEnv returns the snapshot without the environment files.
func withoutEnv(s map[string]fileStamp) map[string]fileStamp {
	out := make(map[string]fileStamp, len(s))
	for path, stamp := range s {
		if !isEnvFile(filepath.Base(path)) {
			out[path] = stamp
		}
	}
	return out
}

func sameSnapshot(a, b map[string]fileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// lockedWriter serializes the output of the builds and the application.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// compilerTooOld stops a golara older than the framework the application
// in dir requires from writing its views: views of a newer framework can
// need its newer compiler, and the old one would overwrite the generated
// files with code that does not build. The usual case is a running golara
// dock of an older checkout while the files are switched to a newer one.
func compilerTooOld(dir string) error {
	cli, app := currentInfo().Version, dock.FrameworkVersion(dir)
	if !olderRelease(cli, app) {
		return nil
	}
	return fmt.Errorf("not regenerated: this golara is %s and the application requires the framework at %s; "+
		"install golara %s (in golara dock: golara dock build, then golara dock up -d)", cli, app, app)
}

// olderRelease reports whether release a (vX.Y.Z) is older than release
// b. Anything else, such as a development build, a pre-release or a
// pseudo-version, is not compared.
func olderRelease(a, b string) bool {
	pa, oka := releaseParts(a)
	pb, okb := releaseParts(b)
	if !oka || !okb {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return false
}

func releaseParts(v string) ([3]int, bool) {
	var p [3]int
	f := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if !strings.HasPrefix(v, "v") || len(f) != 3 {
		return p, false
	}
	for i, s := range f {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return p, false
		}
		p[i] = n
	}
	return p, true
}
