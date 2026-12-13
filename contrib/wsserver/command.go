package wsserver

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/foundation"
)

// ConfigFromApp reads an application's configuration: its "websockets"
// section when it has one (see ConfigFromMap), else the environment:
//
//	WS_SERVER_HOST, WS_SERVER_PORT    where to listen (0.0.0.0, 8080)
//	WS_APP_ID, WS_APP_KEY, WS_APP_SECRET
//	WS_ALLOWED_ORIGINS                comma-separated host patterns (*)
//	WS_ENABLE_CLIENT_MESSAGES         client- events (false)
//	WS_MAX_CONNECTIONS, WS_MAX_MESSAGE_SIZE
//	WS_PING_INTERVAL, WS_ACTIVITY_TIMEOUT (seconds)
//	WS_SCALING_ENABLED, WS_SCALING_CHANNEL, WS_REDIS_CONNECTION
//
// Without WS_APP_KEY, the single application takes the app_id, key and
// secret of the broadcasting connection the pusher driver publishes
// with: the default connection when it has a key, else the connections
// named after the source framework's server and "pusher".
func ConfigFromApp(app *foundation.App) (Config, error) {
	var cfg Config
	if m, ok := app.Config().Lookup("websockets"); ok {
		section, _ := m.(map[string]any)
		c, err := ConfigFromMap(section)
		if err != nil {
			return c, err
		}
		cfg = c
	} else {
		cfg = envConfig(app.Env())
	}
	if len(cfg.Apps) == 0 {
		cfg.Apps = []App{envApp(app)}
	}
	return cfg, nil
}

// legacy names the environment variables of the source framework's own
// server, read when the neutral ones are not set.
const legacy = "REVERB_"

func envString(e *env.Env, name, def string) string {
	if e == nil {
		return def
	}
	return e.String("WS_"+name, e.String(legacy+name, def))
}

func envConfig(e *env.Env) Config {
	c := Config{Host: envString(e, "SERVER_HOST", "0.0.0.0")}
	c.Port, _ = strconv.Atoi(envString(e, "SERVER_PORT", "8080"))
	c.Scaling = Scaling{
		Enabled:    boolean(envString(e, "SCALING_ENABLED", "false")),
		Channel:    envString(e, "SCALING_CHANNEL", ""),
		Connection: envString(e, "REDIS_CONNECTION", ""),
	}
	return c
}

func envApp(app *foundation.App) App {
	e := app.Env()
	a := appFromMap(map[string]any{
		"id":                     envString(e, "APP_ID", ""),
		"key":                    envString(e, "APP_KEY", ""),
		"secret":                 envString(e, "APP_SECRET", ""),
		"allowed_origins":        envString(e, "ALLOWED_ORIGINS", "*"),
		"enable_client_messages": envString(e, "ENABLE_CLIENT_MESSAGES", "false"),
		"max_connections":        envString(e, "MAX_CONNECTIONS", "0"),
		"max_message_size":       envString(e, "MAX_MESSAGE_SIZE", "0"),
		"ping_interval":          envString(e, "PING_INTERVAL", "0"),
		"activity_timeout":       envString(e, "ACTIVITY_TIMEOUT", "0"),
	})
	if a.Key != "" {
		return a
	}
	cfg := app.Config()
	names := []string{}
	if def, ok := cfg.Lookup("broadcasting.default"); ok {
		names = append(names, str(def))
	}
	names = append(names, "reverb", "pusher")
	for _, n := range names {
		conn, ok := cfg.Lookup("broadcasting.connections." + n)
		m, _ := conn.(map[string]any)
		if !ok || str(m["key"]) == "" {
			continue
		}
		a.ID, a.Key, a.Secret = str(m["app_id"]), str(m["key"]), str(m["secret"])
		break
	}
	return a
}

// Command returns the ws:start console command, which runs the server
// with the application's configuration (ConfigFromApp) until it is
// interrupted:
//
//	ws:start [--host=0.0.0.0] [--port=8080] [--debug]
//
// Register it with foundation.Builder.WithCommands. opts are passed to
// New after the command's own.
func Command(opts ...Option) console.Command { return &startCommand{opts: opts} }

type startCommand struct{ opts []Option }

func (*startCommand) Signature() string {
	return "ws:start {--host= : The IP address the server should bind to} " +
		"{--port= : The port the server should listen on} " +
		"{--debug : Log every frame sent and received}"
}

func (*startCommand) Description() string { return "Start the WebSocket server" }

func (c *startCommand) Handle(ctx context.Context, io *console.IO) error {
	app := foundation.FromContext(ctx)
	if app == nil {
		return console.Fail("ws:start needs a Golara application")
	}
	cfg, err := ConfigFromApp(app)
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	if h := io.Option("host"); h != "" {
		cfg.Host = h
	}
	if p := io.Option("port"); p != "" {
		if cfg.Port, err = strconv.Atoi(p); err != nil {
			return console.Fail("invalid port %q", p)
		}
	}
	logger := app.Logger()
	opts := []Option{}
	if io.OptionBool("debug") {
		logger = slog.New(slog.NewTextHandler(io.Output().Writer(), &slog.HandlerOptions{Level: slog.LevelDebug}))
		opts = append(opts, WithDebug())
	}
	if logger != nil {
		opts = append(opts, WithLogger(logger))
	}
	if cfg.Scaling.Enabled {
		var names []string
		if cfg.Scaling.Connection != "" {
			names = append(names, cfg.Scaling.Connection)
		}
		if app.Redis() == nil {
			return console.Fail("scaling needs a Redis connection")
		}
		conn, err := app.Redis().Connection(names...)
		if err != nil {
			return console.Fail("scaling: %s", err.Error())
		}
		opts = append(opts, WithPubSub(RedisPubSub(conn, cfg.Scaling.Channel)),
			WithPresenceStore(RedisPresenceStore(conn, cfg.Scaling.Channel)))
	}
	srv, err := New(cfg, append(opts, c.opts...)...)
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	io.Components().Info("Starting server on " + cfg.Addr() + ".")
	return srv.Run(ctx)
}
