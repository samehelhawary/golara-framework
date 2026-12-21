package foundation

import (
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bridge"
)

func bridgeEnv(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
}

func TestBridgeSSRConfiguration(t *testing.T) {
	old := bridge.Default()
	t.Cleanup(func() { bridge.SetDefault(old) })

	mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv))
	if got := bridge.Default().Config().SSR.URL; got != "" {
		t.Errorf("off by default, got URL %q", got)
	}

	mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithEnvLookup(bridgeEnv(map[string]string{"BRIDGE_SSR_ENABLED": "true", "BRIDGE_SSR_URL": "http://ssr:13714"})))
	ssr := bridge.Default().Config().SSR
	if ssr.URL != "http://ssr:13714" || ssr.Report == nil || ssr.Timeout != bridge.DefaultSSRTimeout {
		t.Errorf("BRIDGE_SSR_ENABLED=true: %+v", ssr)
	}

	// BRIDGE_SSR_TIMEOUT bounds the wait for a render.
	for value, want := range map[string]time.Duration{"500ms": 500 * time.Millisecond, "2": 2 * time.Second} {
		bridge.SetDefault(old)
		mustCreate(t, Configure(UseBasePath(t.TempDir())).
			WithEnvLookup(bridgeEnv(map[string]string{"BRIDGE_SSR_ENABLED": "true", "BRIDGE_SSR_TIMEOUT": value})))
		if got := bridge.Default().Config().SSR.Timeout; got != want {
			t.Errorf("BRIDGE_SSR_TIMEOUT=%s: timeout %v, want %v", value, got, want)
		}
	}
	bridge.SetDefault(old)

	// A Bridge the application configured itself keeps its own server.
	bridge.SetDefault(bridge.New(bridge.Config{RootView: "spa", SSR: bridge.SSR{URL: "http://mine:1"}}))
	mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(bridgeEnv(map[string]string{"BRIDGE_SSR_ENABLED": "true"})))
	if cfg := bridge.Default().Config(); cfg.SSR.URL != "http://mine:1" || cfg.RootView != "spa" {
		t.Errorf("the application's Bridge was replaced: %+v", cfg)
	}
}

func TestBridgeStartSSR(t *testing.T) {
	old := bridge.Default()
	t.Cleanup(func() { bridge.SetDefault(old) })
	base := t.TempDir()
	app := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(bridgeEnv(map[string]string{"BRIDGE_SSR_URL": "http://127.0.0.1:14000"})))

	out, code := call(t, app, "bridge:start-ssr")
	if code != 1 || !strings.Contains(out, "npm run build") {
		t.Errorf("without a bundle: %d %s", code, out)
	}

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	bundle := filepath.Join(base, "bootstrap", "ssr", "ssr.js")
	if err := os.MkdirAll(filepath.Dir(bundle), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundle, []byte("console.log('listening on ' + process.env.BRIDGE_SSR_PORT)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = call(t, app, "bridge:start-ssr")
	if code != 0 || !strings.Contains(out, "listening on 14000") || !strings.Contains(out, "BRIDGE_SSR_ENABLED=true") {
		t.Errorf("with a bundle: %d %s", code, out)
	}
}

func TestBridgeStopSSR(t *testing.T) {
	old := bridge.Default()
	t.Cleanup(func() { bridge.SetDefault(old) })
	var stopped bool
	s := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		stopped = r.URL.Path == "/shutdown"
		w.WriteHeader(200)
	}))
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(bridgeEnv(map[string]string{"BRIDGE_SSR_URL": s.URL})))
	if out, code := call(t, app, "bridge:stop-ssr"); code != 0 || !stopped || !strings.Contains(out, "stopped") {
		t.Errorf("stop: %d %v %s", code, stopped, out)
	}
	s.Close()
	if out, code := call(t, app, "bridge:stop-ssr"); code != 1 || !strings.Contains(out, "Unable to connect") {
		t.Errorf("no server: %d %s", code, out)
	}
}
