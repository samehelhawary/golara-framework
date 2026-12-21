package foundation

import (
	"context"
	"errors"
	"fmt"
	"io"
	stdhttp "net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/bridge"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/http"
)

// defaultBridgeConfig is the configuration of Golara Bridge's
// server-side rendering, off unless BRIDGE_SSR_ENABLED is true.
func defaultBridgeConfig(e *env.Env) map[string]any {
	return map[string]any{
		"ssr": map[string]any{
			"enabled": e.Bool("BRIDGE_SSR_ENABLED", false),
			"url":     e.String("BRIDGE_SSR_URL", bridge.DefaultSSRURL),
			"bundle":  e.String("BRIDGE_SSR_BUNDLE", filepath.Join("bootstrap", "ssr", "ssr.js")),
			// How long a page waits for its render: "500ms", or seconds.
			"timeout": e.Duration("BRIDGE_SSR_TIMEOUT", bridge.DefaultSSRTimeout),
		},
	}
}

// configureBridgeSSR turns on server-side rendering in the default
// Bridge when the configuration enables it and the Bridge has none of
// its own: render errors go to the exception handler.
func (a *App) configureBridgeSSR() {
	if !config.Get(a.config, "bridge.ssr.enabled", false) {
		return
	}
	cfg := bridge.Default().Config()
	if cfg.SSR.URL != "" {
		return
	}
	cfg.SSR = bridge.SSR{
		URL:     config.Get(a.config, "bridge.ssr.url", bridge.DefaultSSRURL),
		Timeout: config.Get(a.config, "bridge.ssr.timeout", bridge.DefaultSSRTimeout),
		Report:  func(c *http.Ctx, err error) { a.handler.Report(c, err) },
	}
	bridge.SetDefault(bridge.New(cfg))
}

func bridgeCommands(a *App) []console.Command {
	return []console.Command{&bridgeStartSSRCommand{app: a}, &bridgeStopSSRCommand{app: a}}
}

// bridgeStartSSRCommand runs the server-side rendering server: the
// bundle npm run build writes, with Node.
type bridgeStartSSRCommand struct{ app *App }

func (*bridgeStartSSRCommand) Signature() string {
	return `bridge:start-ssr
		{--runtime=node : The JavaScript runtime that runs the bundle}`
}

func (*bridgeStartSSRCommand) Description() string {
	return "Start the Bridge server-side rendering server"
}

func (c *bridgeStartSSRCommand) Handle(ctx context.Context, out *console.IO) error {
	bundle := config.Get(c.app.config, "bridge.ssr.bundle", filepath.Join("bootstrap", "ssr", "ssr.js"))
	if !filepath.IsAbs(bundle) {
		bundle = c.app.BasePath(bundle)
	}
	if _, err := os.Stat(bundle); err != nil {
		out.Components().Error("The server-side rendering bundle was not found at " + bundle + ". Run npm run build first.")
		return console.Exit(1)
	}
	if !config.Get(c.app.config, "bridge.ssr.enabled", false) {
		out.Components().Warn("Server-side rendering is not enabled: set BRIDGE_SSR_ENABLED=true for the application to use the server.")
	}
	runtime := out.Option("runtime")
	if runtime == "" {
		runtime = "node"
	}
	cmd := exec.CommandContext(ctx, runtime, bundle) //nolint:gosec // the configured bundle, run as the developer asked
	cmd.Dir = c.app.BasePath()
	cmd.Env = os.Environ()
	if port := ssrPort(config.Get(c.app.config, "bridge.ssr.url", bridge.DefaultSSRURL)); port != "" {
		cmd.Env = append(cmd.Env, "BRIDGE_SSR_PORT="+port)
	}
	w := out.Output().Writer()
	cmd.Stdout, cmd.Stderr = w, w
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil // stopped with Ctrl+C
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return console.Exit(exit.ExitCode())
		}
		return console.Fail("%s", err.Error())
	}
	return nil
}

// ssrPort is the port of the server's URL, which the bundle listens on.
func ssrPort(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Port()
}

// bridgeStopSSRCommand asks the running server to stop.
type bridgeStopSSRCommand struct{ app *App }

func (*bridgeStopSSRCommand) Signature() string { return "bridge:stop-ssr" }

func (*bridgeStopSSRCommand) Description() string {
	return "Stop the Bridge server-side rendering server"
}

func (c *bridgeStopSSRCommand) Handle(ctx context.Context, out *console.IO) error {
	u := strings.TrimRight(config.Get(c.app.config, "bridge.ssr.url", bridge.DefaultSSRURL), "/") + "/shutdown"
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := stdhttp.NewRequestWithContext(ctx, stdhttp.MethodGet, u, nil)
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	resp, err := stdhttp.DefaultClient.Do(req)
	if err != nil {
		// The server exits while it answers: a closed connection means it stopped.
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "EOF") {
			out.Components().Info("Bridge server-side rendering server stopped.")
			return nil
		}
		out.Components().Error("Unable to connect to the Bridge server-side rendering server at " + u + ".")
		return console.Exit(1)
	}
	_ = resp.Body.Close()
	out.Components().Info(fmt.Sprintf("Bridge server-side rendering server stopped (%d).", resp.StatusCode))
	return nil
}
