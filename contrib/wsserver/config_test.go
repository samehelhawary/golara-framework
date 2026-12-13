package wsserver

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/foundation"
)

func TestConfigFromMap(t *testing.T) {
	t.Parallel()
	cfg, err := ConfigFromMap(map[string]any{
		"host": "127.0.0.1", "port": "9000",
		"apps": []any{map[string]any{
			"id": 1, "key": "k", "secret": "s", "allowed_origins": "a.test, *.b.test",
			"max_connections": 10, "enable_client_messages": "true", "ping_interval": 5,
			"activity_timeout": 2.0, "max_message_size": int64(500),
		}},
		"scaling": map[string]any{"enabled": true, "connection": "ws", "channel": "c"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Apps[0]
	if cfg.Addr() != "127.0.0.1:9000" || a.ID != "1" || a.MaxConnections != 10 || !a.EnableClientMessages ||
		a.PingInterval != 5*time.Second || a.ActivityTimeout != 2*time.Second || a.MaxMessageSize != 500 ||
		strings.Join(a.AllowedOrigins, "|") != "a.test|*.b.test" || cfg.Scaling != (Scaling{true, "ws", "c"}) {
		t.Errorf("config %+v", cfg)
	}
	typed, _ := ConfigFromMap(map[string]any{"apps": []map[string]any{{"id": "1", "allowed_origins": []string{"x"}}}})
	if len(typed.Apps) != 1 || typed.Apps[0].AllowedOrigins[0] != "x" || typed.Addr() != "0.0.0.0:8080" {
		t.Errorf("typed %+v", typed)
	}
	listed, _ := ConfigFromMap(map[string]any{"apps": []any{map[string]any{"allowed_origins": []any{"y", 1}}}})
	if strings.Join(listed.Apps[0].AllowedOrigins, ",") != "y,1" {
		t.Errorf("listed %+v", listed.Apps[0])
	}
	if _, err := ConfigFromMap(map[string]any{"apps": []any{"x"}}); err == nil {
		t.Error("an app that is not a map")
	}
	if boolean(1) != true || boolean(nil) || str(nil) != "" || str(int64(3)) != "3" {
		t.Error("helpers")
	}
}

func TestNewValidates(t *testing.T) {
	t.Parallel()
	for _, cfg := range []Config{
		{},
		{Apps: []App{{ID: "1", Key: "k"}}},
		{Apps: []App{{ID: "1", Key: "k", Secret: "s"}, {ID: "1", Key: "k2", Secret: "s"}}},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("New(%+v) succeeded", cfg)
		}
	}
	if _, err := New(Config{}); !errors.Is(err, ErrNoApps) {
		t.Errorf("err %v", err)
	}
}

func newApp(t *testing.T, env map[string]string, cfg func(r *config.Repository) error) *foundation.App {
	t.Helper()
	b := foundation.Configure(foundation.UseBasePath(t.TempDir())).
		WithEnvLookup(func(k string) (string, bool) { v, ok := env[k]; return v, ok }).
		WithConsoleMode()
	if cfg != nil {
		b = b.WithConfig(cfg)
	}
	app, err := b.CreateContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestConfigFromApp(t *testing.T) {
	// Neutral variables first.
	app := newApp(t, map[string]string{"WS_APP_ID": "9", "WS_APP_KEY": "k", "WS_APP_SECRET": "s",
		"WS_SERVER_PORT": "9001", "WS_ENABLE_CLIENT_MESSAGES": "true", "WS_SCALING_ENABLED": "true"}, nil)
	cfg, err := ConfigFromApp(app)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 9001 || cfg.Apps[0].ID != "9" || !cfg.Apps[0].EnableClientMessages || !cfg.Scaling.Enabled {
		t.Errorf("config %+v", cfg)
	}

	// Without them, the keys of the pusher broadcasting connection.
	app = newApp(t, map[string]string{"BROADCAST_CONNECTION": "pusher", "PUSHER_APP_ID": "3", "PUSHER_APP_KEY": "pk", "PUSHER_APP_SECRET": "ps"}, nil)
	cfg, _ = ConfigFromApp(app)
	if a := cfg.Apps[0]; a.ID != "3" || a.Key != "pk" || a.Secret != "ps" {
		t.Errorf("app %+v", a)
	}

	// A "websockets" section wins.
	app = newApp(t, nil, func(r *config.Repository) error {
		return r.Set("websockets", map[string]any{"port": 7000, "apps": []any{map[string]any{"id": "a", "key": "b", "secret": "c"}}})
	})
	cfg, _ = ConfigFromApp(app)
	if cfg.Port != 7000 || cfg.Apps[0].Key != "b" {
		t.Errorf("section %+v", cfg)
	}
	app = newApp(t, nil, func(r *config.Repository) error {
		return r.Set("websockets", map[string]any{"apps": []any{1}})
	})
	if _, err := ConfigFromApp(app); err == nil {
		t.Error("a bad section")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestStartCommand(t *testing.T) {
	port := freePort(t)
	app := newApp(t, map[string]string{"WS_APP_ID": "1", "WS_APP_KEY": testKey, "WS_APP_SECRET": testSecret}, nil)
	if err := app.Console().Register(Command(WithShutdownTimeout(time.Second))); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(1)
	code := -1
	go func() {
		defer wg.Done()
		code = app.RunWith(ctx, []string{"ws:start", "--host=127.0.0.1", "--port=" + strconv.Itoa(port), "--debug"}, strings.NewReader(""), &out, &out)
	}()
	var err error
	for range 100 {
		var res *http.Response
		if res, err = http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/up"); err == nil {
			_ = res.Body.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	c := dialRaw(t, "ws://127.0.0.1:"+strconv.Itoa(port)+"/app/"+testKey, nil)
	c.expect("pusher:connection_established")
	cancel()
	if code := c.closeCode(); code != CodeReconnect {
		t.Errorf("close %d", code)
	}
	wg.Wait()
	if code != 0 || !strings.Contains(out.String(), "127.0.0.1:"+strconv.Itoa(port)) || !strings.Contains(out.String(), "pusher:connection_established") {
		t.Errorf("code %d, output:\n%s", code, out.String())
	}
}

func TestStartCommandFailures(t *testing.T) {
	app := newApp(t, nil, nil)
	_ = app.Console().Register(Command())
	var out bytes.Buffer
	if code := app.RunWith(context.Background(), []string{"ws:start"}, strings.NewReader(""), &out, &out); code != 1 {
		t.Errorf("without apps: %d", code)
	}
	app = newApp(t, map[string]string{"WS_APP_ID": "1", "WS_APP_KEY": "k", "WS_APP_SECRET": "s"}, nil)
	_ = app.Console().Register(Command())
	if code := app.RunWith(context.Background(), []string{"ws:start", "--port=x"}, strings.NewReader(""), &out, &out); code != 1 {
		t.Errorf("bad port: %d", code)
	}
	app = newApp(t, map[string]string{"WS_APP_ID": "1", "WS_APP_KEY": "k", "WS_APP_SECRET": "s", "WS_SCALING_ENABLED": "true",
		"WS_REDIS_CONNECTION": "missing"}, nil)
	_ = app.Console().Register(Command())
	if code := app.RunWith(context.Background(), []string{"ws:start"}, strings.NewReader(""), &out, &out); code != 1 {
		t.Errorf("missing redis connection: %d", code)
	}
}
