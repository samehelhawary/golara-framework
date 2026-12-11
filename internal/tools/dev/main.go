// Command dev is Golara's cross-platform task runner. It replaces a Makefile,
// so the same tasks run on Windows, macOS, Linux and in CI.
//
// Run it from the repository root:
//
//	go run ./internal/tools/dev <task> [flags]
//
// Run it with "help" to list the tasks.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/samehelhawary/golara-framework/internal/tools/benchgate"
)

// Pinned tool versions. Bump them deliberately, in their own commit.
const (
	golangciLintVersion = "v2.15.0"
	actionlintVersion   = "v1.7.12"
	gatedFile           = "bench/gated.txt"
	regressionThreshold = 0.10
)

type task struct {
	help string
	run  func(args []string) error
}

var tasks map[string]task

func init() {
	tasks = map[string]task{
		"setup":         {"install pinned golangci-lint and actionlint into GOPATH/bin", setup},
		"fmt":           {"format all modules (gofmt + goimports via golangci-lint)", fmtTask},
		"vet":           {"go vet every module", vet},
		"lint":          {"golangci-lint every module, then actionlint the workflows", lint},
		"test":          {"go test every module [-race] [-cover]", test},
		"vuln":          {"govulncheck every module", vuln},
		"bench":         {"run benchmarks into a file [-o bench-new.txt] [-count 10]", bench},
		"benchgate":     {"compare two benchmark files and fail on gated regressions: benchgate <old> <new>", benchGate},
		"compose-check": {"validate docker-compose.yml", composeCheck},
		"ci":            {"vet, lint, test (race where supported) and vuln, in that order", ci},
		"loadtest":      {"end-to-end throughput, golara vs raw net/http [-cores 1] [-rounds 3] [-d 5s] [-min 0.90]", loadtest},
	}
}

func main() {
	if len(os.Args) < 2 || os.Args[1] == "help" || os.Args[1] == "-h" {
		usage(os.Stdout)
		return
	}
	t, ok := tasks[os.Args[1]]
	if !ok {
		fmt.Fprintf(os.Stderr, "dev: unknown task %q\n\n", os.Args[1])
		usage(os.Stderr)
		os.Exit(2)
	}
	if err := t.run(os.Args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "dev %s: %v\n", os.Args[1], err)
		os.Exit(1)
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: go run ./internal/tools/dev <task> [flags]\n\ntasks:")
	names := make([]string, 0, len(tasks))
	for n := range tasks {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(w, "  %-14s %s\n", n, tasks[n].help)
	}
}

// modules returns the root module and every contrib sub-module, as
// directories relative to the repository root.
func modules() ([]string, error) {
	if _, err := os.Stat("go.mod"); err != nil {
		return nil, errors.New("run dev from the repository root")
	}
	mods := []string{"."}
	matches, err := filepath.Glob(filepath.Join("contrib", "*", "go.mod"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	for _, m := range matches {
		mods = append(mods, filepath.Dir(m))
	}
	return mods, nil
}

// run executes a command in dir, streaming its output.
func run(dir, name string, args ...string) error {
	fmt.Printf("==> [%s] %s %s\n", dir, name, strings.Join(args, " "))
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func eachModule(name string, args ...string) error {
	mods, err := modules()
	if err != nil {
		return err
	}
	var failed []string
	for _, m := range mods {
		if err := run(m, name, args...); err != nil {
			failed = append(failed, m)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("failed in: %s", strings.Join(failed, ", "))
	}
	return nil
}

// tool finds an installed binary on PATH or in GOPATH/bin.
func tool(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	out, err := exec.Command("go", "env", "GOPATH").Output()
	if err == nil {
		p := filepath.Join(strings.TrimSpace(string(out)), "bin", name)
		if runtime.GOOS == "windows" {
			p += ".exe"
		}
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s not found; run: go run ./internal/tools/dev setup", name)
}

// goTool returns the arguments to run a tool pinned in tools/go.mod.
func goTool(name string, args ...string) ([]string, error) {
	modfile, err := filepath.Abs(filepath.Join("tools", "go.mod"))
	if err != nil {
		return nil, err
	}
	return append([]string{"tool", "-modfile=" + modfile, name}, args...), nil
}

func setup([]string) error {
	if err := run(".", "go", "install", "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@"+golangciLintVersion); err != nil {
		return err
	}
	return run(".", "go", "install", "github.com/rhysd/actionlint/cmd/actionlint@"+actionlintVersion)
}

func fmtTask([]string) error {
	bin, err := tool("golangci-lint")
	if err != nil {
		return err
	}
	return eachModule(bin, "fmt")
}

func vet([]string) error { return eachModule("go", "vet", "./...") }

func lint([]string) error {
	bin, err := tool("golangci-lint")
	if err != nil {
		return err
	}
	if err := eachModule(bin, "run", "./..."); err != nil {
		return err
	}
	al, err := tool("actionlint")
	if err != nil {
		return err
	}
	return run(".", al)
}

func test(args []string) error {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	race := fs.Bool("race", false, "enable the race detector (needs cgo)")
	cover := fs.Bool("cover", false, "report coverage")
	exclude := fs.String("exclude", "", "skip the packages of the root module whose import path matches this regexp")
	if err := fs.Parse(args); err != nil {
		return err
	}
	goArgs := []string{"test"}
	if *race {
		goArgs = append(goArgs, "-race")
	}
	if *cover {
		goArgs = append(goArgs, "-cover")
	}
	if *exclude == "" {
		return eachModule("go", append(goArgs, "./...")...)
	}
	re, err := regexp.Compile(*exclude)
	if err != nil {
		return fmt.Errorf("-exclude: %w", err)
	}
	mods, err := modules()
	if err != nil {
		return err
	}
	var failed []string
	for _, m := range mods {
		pkgs := []string{"./..."}
		if m == "." {
			out, err := exec.Command("go", "list", "./...").Output()
			if err != nil {
				return fmt.Errorf("go list: %w", err)
			}
			pkgs = nil
			for _, p := range strings.Fields(string(out)) {
				if re.MatchString(p) {
					fmt.Printf("==> skipping %s (-exclude)\n", p)
					continue
				}
				pkgs = append(pkgs, p)
			}
			if len(pkgs) == 0 {
				continue
			}
		}
		if err := run(m, "go", append(slices.Clone(goArgs), pkgs...)...); err != nil {
			failed = append(failed, m)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("failed in: %s", strings.Join(failed, ", "))
	}
	return nil
}

func vuln([]string) error {
	args, err := goTool("govulncheck", "./...")
	if err != nil {
		return err
	}
	return eachModule("go", args...)
}

func bench(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	out := fs.String("o", "bench-new.txt", "output file")
	count := fs.Int("count", 10, "runs per benchmark (benchstat needs several)")
	pattern := fs.String("bench", ".", "benchmark pattern")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	fmt.Printf("==> go test -run=^$ -bench=%s -benchmem -count=%d ./... > %s\n", *pattern, *count, *out)
	cmd := exec.Command("go", "test", "-run=^$", "-bench="+*pattern, "-benchmem", fmt.Sprintf("-count=%d", *count), "./...")
	cmd.Stdout = io.MultiWriter(f, os.Stdout)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func benchGate(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: benchgate <old.txt> <new.txt>")
	}
	gf, err := os.Open(gatedFile)
	if err != nil {
		return err
	}
	gated, err := benchgate.ParseGated(gf)
	gf.Close()
	if err != nil {
		return err
	}

	// The human-readable comparison, for logs and the CI job summary.
	textArgs, err := goTool("benchstat", args[0], args[1])
	if err != nil {
		return err
	}
	text, err := exec.Command("go", textArgs...).Output()
	if err != nil {
		return fmt.Errorf("benchstat: %w", err)
	}
	os.Stdout.Write(text)

	csvArgs, err := goTool("benchstat", "-format", "csv", args[0], args[1])
	if err != nil {
		return err
	}
	var csvOut bytes.Buffer
	cmd := exec.Command("go", csvArgs...)
	cmd.Stdout = &csvOut // benchstat's warnings go to stderr and are ignored
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("benchstat csv: %w", err)
	}
	regs, err := benchgate.Check(csvOut.Bytes(), gated, regressionThreshold)
	if err != nil {
		return err
	}

	summary := "### Benchmarks\n\n```\n" + string(text) + "```\n"
	if len(regs) > 0 {
		summary += "\n**Gated regressions:**\n"
		for _, r := range regs {
			summary += "- " + r.String() + "\n"
		}
	}
	if p := os.Getenv("GITHUB_STEP_SUMMARY"); p != "" {
		if err := appendFile(p, summary); err != nil {
			fmt.Fprintln(os.Stderr, "benchgate: could not write job summary:", err)
		}
	}
	if len(regs) > 0 {
		for _, r := range regs {
			fmt.Fprintln(os.Stderr, "REGRESSION:", r)
		}
		return fmt.Errorf("%d gated benchmark(s) regressed beyond %.0f%% (time) or allocate more", len(regs), regressionThreshold*100)
	}
	fmt.Printf("benchgate: no regressions in %d gated benchmark(s)\n", len(gated))
	return nil
}

func appendFile(path, s string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(s); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func composeCheck([]string) error { return run(".", "docker", "compose", "config", "-q") }

// raceSupported reports whether -race can run here. It needs cgo and a C
// compiler, which Windows machines often lack.
func raceSupported() bool {
	out, err := exec.Command("go", "env", "CGO_ENABLED", "CC").Output()
	if err != nil {
		return false
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 || fields[0] != "1" {
		return false
	}
	_, err = exec.LookPath(fields[1])
	return err == nil
}

func ci([]string) error {
	steps := []struct {
		name string
		fn   func() error
	}{
		{"vet", func() error { return vet(nil) }},
		{"lint", func() error { return lint(nil) }},
		{"test", func() error {
			if raceSupported() {
				return test([]string{"-race"})
			}
			fmt.Println("dev ci: race detector unavailable here (no cgo/C compiler); running tests without -race")
			return test(nil)
		}},
		{"vuln", func() error { return vuln(nil) }},
	}
	for _, s := range steps {
		if err := s.fn(); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
	}
	fmt.Println("dev ci: all checks passed")
	return nil
}

// loadtest builds the load-test tool and runs its compare mode. A built
// binary is used (not go run) so the servers re-execute a stable file.
func loadtest(args []string) error {
	dir, err := os.MkdirTemp("", "golara-loadtest")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	bin := filepath.Join(dir, "loadtest")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if err := run(".", "go", "build", "-o", bin, "./internal/tools/loadtest"); err != nil {
		return err
	}
	return run(".", bin, append([]string{"compare"}, args...)...)
}
