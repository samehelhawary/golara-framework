package foundation

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/foundation/maintenance"
)

// consoleApp boots an application in t.TempDir() with no process env.
func consoleApp(t *testing.T, configure ...func(b *Builder)) *App {
	t.Helper()
	b := Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).inConsole()
	for _, fn := range configure {
		fn(b)
	}
	return mustCreate(t, b)
}

func call(t *testing.T, a *App, line string) (string, int) {
	t.Helper()
	out, code, _ := a.Console().Call(context.Background(), line)
	return out, code
}

func wantContains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("output missing %q:\n%s", w, out)
		}
	}
}

func TestEnvOption(t *testing.T) {
	// Source: the --env handling of Foundation\Application::detectEnvironment.
	tests := []struct {
		args []string
		want string
		ok   bool
	}{
		{[]string{"env", "--env=staging"}, "staging", true},
		{[]string{"--env", "local", "env"}, "local", true},
		{[]string{"env"}, "", false},
		{[]string{"env", "--", "--env=x"}, "", false},
		{[]string{"env", "--env"}, "", false},
	}
	for _, tt := range tests {
		got, ok := envOption(tt.args)
		if got != tt.want || ok != tt.ok {
			t.Errorf("envOption(%q) = %q, %v; want %q, %v", tt.args, got, ok, tt.want, tt.ok)
		}
	}
}

func TestRunConsole(t *testing.T) {
	base := t.TempDir()
	run := func(args ...string) (string, string, int) {
		var out, errOut bytes.Buffer
		code := Configure(UseBasePath(base)).WithEnvLookup(noEnv).
			runConsole(context.Background(), args, strings.NewReader(""), &out, &errOut)
		return out.String(), errOut.String(), code
	}

	// Source: EnvironmentCommand.
	out, _, code := run("env", "--env=staging")
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	wantContains(t, out, "The application environment is [staging].")

	out, _, _ = run("--env", "local", "env")
	wantContains(t, out, "[local]")

	out, _, _ = run("env")
	wantContains(t, out, "[production]")

	// A boot error is printed and returns 1.
	var errOut bytes.Buffer
	code = Configure(UseBasePath(base)).WithEnvLookup(noEnv).
		WithConfig(func(*config.Repository) error { return stderrors.New("bad config") }).
		runConsole(context.Background(), []string{"env"}, strings.NewReader(""), &bytes.Buffer{}, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "bad config") {
		t.Errorf("boot failure: code %d, stderr %q", code, errOut.String())
	}
}

func TestRunConsoleReportsShutdownError(t *testing.T) {
	var errOut bytes.Buffer
	code := Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		Booted(func(a *App) error {
			a.Terminating(func(context.Context) error { return stderrors.New("cleanup failed") })
			return nil
		}).
		runConsole(context.Background(), []string{"env"}, strings.NewReader(""), &bytes.Buffer{}, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "cleanup failed") {
		t.Errorf("code %d, stderr %q", code, errOut.String())
	}
}

func TestUserCommands(t *testing.T) {
	greet := console.NewClosure("greet {name}", func(_ context.Context, io *console.IO) error {
		io.Line("Hello " + io.Argument("name"))
		return nil
	})
	a := consoleApp(t, func(b *Builder) { b.WithCommands(greet) })

	var out bytes.Buffer
	if code := a.RunWith(context.Background(), []string{"greet", "Taylor"}, strings.NewReader(""), &out, &out); code != 0 {
		t.Fatalf("code = %d: %s", code, out.String())
	}
	wantContains(t, out.String(), "Hello Taylor")

	if first := a.Console(); first != a.Console() {
		t.Error("Console is not built once")
	}
	if !a.Console().Has("about") || !a.Console().Has("key:generate") {
		t.Error("framework commands missing")
	}

	// A command with an invalid signature makes Run fail.
	bad := consoleApp(t, func(b *Builder) { b.WithCommands(console.NewClosure("ok", nil), badSignature{}) })
	var errOut bytes.Buffer
	if code := bad.RunWith(context.Background(), []string{"env"}, strings.NewReader(""), &bytes.Buffer{}, &errOut); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
}

type badSignature struct{}

func (badSignature) Signature() string                           { return "" }
func (badSignature) Handle(context.Context, *console.IO) error   { return nil }
func (isolated) Signature() string                               { return "isolated:run" }
func (isolated) Isolation() console.Isolation                    { return console.Isolation{Always: true} }
func (i isolated) Handle(_ context.Context, _ *console.IO) error { return i.fn() }

type isolated struct{ fn func() error }

func TestIsolationLockDir(t *testing.T) {
	var a *App
	cmd := isolated{fn: func() error {
		entries, err := os.ReadDir(a.StoragePath("framework", "locks"))
		if err != nil || len(entries) != 1 {
			return stderrors.New("lock file not in storage/framework/locks")
		}
		return nil
	}}
	a = consoleApp(t, func(b *Builder) { b.WithCommands(cmd) })
	if out, code := call(t, a, "isolated:run"); code != 0 {
		t.Fatalf("code = %d: %s", code, out)
	}
}

func TestMaintenanceCommands(t *testing.T) {
	// Source: DownCommand / UpCommand behaviour, FoundationArrayMaintenanceModeTest.
	a := consoleApp(t)
	if a.IsDownForMaintenance() {
		t.Fatal("down at start")
	}
	if m, err := container.Make[maintenance.Mode](a.Container()); err != nil || m != a.MaintenanceMode() {
		t.Fatalf("maintenance.Mode not bound: %v", err)
	}

	out, code := call(t, a, "down --secret=abc --retry=60 --refresh=15 --redirect=foo/ --status=599 --except=/health")
	if code != 0 {
		t.Fatalf("down: code %d: %s", code, out)
	}
	wantContains(t, out, "Application is now in maintenance mode.", "You may bypass maintenance mode via [http://localhost/abc].")
	if !a.IsDownForMaintenance() {
		t.Fatal("not down after down")
	}
	data, err := os.ReadFile(a.StoragePath("framework", "down"))
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["secret"] != "abc" || payload["retry"] != 60.0 || payload["redirect"] != "/foo" || payload["status"] != 599.0 {
		t.Errorf("payload = %v", payload)
	}
	if ex, _ := payload["except"].([]any); len(ex) != 1 || ex[0] != "/health" {
		t.Errorf("except = %v", payload["except"])
	}

	out, _ = call(t, a, "down --with-secret")
	wantContains(t, out, "Maintenance mode options updated.", "You may bypass maintenance mode via [http://localhost/")
	p, err := a.MaintenanceMode().Data(context.Background())
	if err != nil || p.Secret == nil || len(*p.Secret) != maintenance.SecretLength {
		t.Errorf("generated secret: %+v, %v", p, err)
	}

	out, _ = call(t, a, "up")
	wantContains(t, out, "Application is now live.")
	if a.IsDownForMaintenance() {
		t.Error("still down after up")
	}
	out, _ = call(t, a, "up")
	wantContains(t, out, "Application is already up.")

	for _, line := range []string{"down --retry=soon-ish", "down --refresh=x", "down --status=abc"} {
		out, code = call(t, a, line)
		if code != 1 || !strings.Contains(out, "Failed to enter maintenance mode") {
			t.Errorf("%s: code %d: %s", line, code, out)
		}
	}
	if a.IsDownForMaintenance() {
		t.Error("a failed down left the app down")
	}

	// --render renders the view when the application goes down; the page
	// is stored, not the view's name.
	out, _ = call(t, a, "down --redirect=/ --status=418 --render=errors::418")
	wantContains(t, out, "Application is now in maintenance mode.")
	p, _ = a.MaintenanceMode().Data(context.Background())
	if p.Redirect == nil || *p.Redirect != "/" || p.Template == nil || *p.Template != "<h1>Teapot 418</h1>" {
		t.Errorf("payload = %+v", p)
	}
	call(t, a, "up")
	out, code = call(t, a, "down --render=errors.missing")
	if code != 1 || !strings.Contains(out, "errors.missing") || a.IsDownForMaintenance() {
		t.Errorf("down with a missing view: code %d: %s", code, out)
	}
}

func TestMaintenanceEvents(t *testing.T) {
	// Source: MaintenanceModeTest::testDispatchEventWhenMaintenanceModeIsEnabled,
	// testDispatchEventWhenMaintenanceModeIsDisabled.
	a := consoleApp(t)
	f := events.Fake(t, a.Events())
	events.AssertNotDispatched[maintenance.Enabled](t, f)
	if out, code := call(t, a, "down"); code != 0 {
		t.Fatalf("down: %s", out)
	}
	events.AssertDispatchedOnce[maintenance.Enabled](t, f)
	events.AssertNotDispatched[maintenance.Disabled](t, f)
	if out, code := call(t, a, "up"); code != 0 {
		t.Fatalf("up: %s", out)
	}
	events.AssertDispatchedOnce[maintenance.Disabled](t, f)
	// Already up: nothing changes, nothing is dispatched.
	call(t, a, "up")
	events.AssertDispatchedOnce[maintenance.Disabled](t, f)
}

// The console dispatches ArtisanStarting once when it is built, and its
// command events through the application's dispatcher.
func TestConsoleEvents(t *testing.T) {
	a := consoleApp(t)
	f := events.Fake(t, a.Events())
	events.AssertNotDispatched[console.ArtisanStarting](t, f)
	if _, code := call(t, a, "env"); code != 0 {
		t.Fatal("env failed")
	}
	call(t, a, "env")
	events.AssertDispatchedOnce[console.ArtisanStarting](t, f)
	events.AssertDispatched(t, f, func(e console.ArtisanStarting) bool { return e.Artisan == a.Console() })
	events.AssertDispatchedTimes(t, f, 2, func(e console.CommandFinished) bool { return e.Command == "env" && e.ExitCode == 0 })
}

// A listener error fails the command, as an exception does in the source.
func TestMaintenanceEventListenerError(t *testing.T) {
	a := consoleApp(t)
	events.Listen(a.Events(), func(context.Context, maintenance.Enabled) error { return stderrors.New("boom") })
	out, code := call(t, a, "down")
	if code == 0 || !strings.Contains(out, "Failed to enter maintenance mode: boom.") {
		t.Errorf("code %d: %s", code, out)
	}
}

func TestMaintenanceArrayDriver(t *testing.T) {
	a := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error { return r.Set("app.maintenance.driver", "array") })
	})
	call(t, a, "down")
	if !a.IsDownForMaintenance() {
		t.Error("array driver not down")
	}
	if _, err := os.Stat(a.StoragePath("framework", "down")); err == nil {
		t.Error("array driver wrote a file")
	}

	bad := Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithConfig(func(r *config.Repository) error { return r.Set("app.maintenance.driver", "nope") })
	if _, err := bad.Create(); err == nil {
		t.Error("unknown maintenance driver did not fail Create")
	}
}

func TestMaintenanceFailures(t *testing.T) {
	a := consoleApp(t)
	// Make the storage/framework path a file so the down file cannot be written.
	if err := os.MkdirAll(a.StoragePath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.StoragePath("framework"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := call(t, a, "down")
	if code != 1 || !strings.Contains(out, "Failed to enter maintenance mode") {
		t.Errorf("down: code %d: %s", code, out)
	}
	if a.IsDownForMaintenance() {
		t.Error("reported down")
	}
	var nilApp App
	if nilApp.IsDownForMaintenance() {
		t.Error("zero App reported down")
	}
}

func TestKeyGenerate(t *testing.T) {
	// Source: KeyGenerateCommand.
	t.Run("show", func(t *testing.T) {
		a := consoleApp(t)
		out, code := call(t, a, "key:generate --show")
		key := strings.TrimSpace(out)
		if code != 0 || !strings.HasPrefix(key, "base64:") || len(key) != len("base64:")+44 {
			t.Errorf("key = %q, code %d", key, code)
		}
	})

	t.Run("writes the env file", func(t *testing.T) {
		base := t.TempDir()
		writeFile(t, filepath.Join(base, ".env"), "APP_NAME=Demo\nAPP_KEY=\nAPP_DEBUG=true\n")
		a := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv))
		out, code := call(t, a, "key:generate")
		if code != 0 {
			t.Fatalf("code %d: %s", code, out)
		}
		wantContains(t, out, "Application key set successfully.")
		data, _ := os.ReadFile(filepath.Join(base, ".env"))
		if !strings.Contains(string(data), "APP_KEY=base64:") || !strings.Contains(string(data), "APP_DEBUG=true") {
			t.Errorf(".env = %q", data)
		}
	})

	// Git on Windows can check .env.example out with CRLF line endings.
	t.Run("keeps CRLF line endings", func(t *testing.T) {
		base := t.TempDir()
		writeFile(t, filepath.Join(base, ".env"), "APP_NAME=Demo\r\nAPP_KEY=\r\nAPP_DEBUG=true\r\n")
		a := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv))
		out, code := call(t, a, "key:generate")
		if code != 0 {
			t.Fatalf("code %d: %s", code, out)
		}
		data, _ := os.ReadFile(filepath.Join(base, ".env"))
		if !regexp.MustCompile(`^APP_NAME=Demo\r\nAPP_KEY=base64:[A-Za-z0-9+/=]{44}\r\nAPP_DEBUG=true\r\n$`).Match(data) {
			t.Errorf(".env = %q", data)
		}
	})

	t.Run("no APP_KEY line", func(t *testing.T) {
		base := t.TempDir()
		writeFile(t, filepath.Join(base, ".env"), "APP_NAME=Demo\n")
		a := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv))
		out, code := call(t, a, "key:generate")
		if code != 1 {
			t.Errorf("code = %d", code)
		}
		wantContains(t, out, "No APP_KEY variable was found in the .env file.")
	})

	t.Run("production needs force", func(t *testing.T) {
		base := t.TempDir()
		writeFile(t, filepath.Join(base, ".env"), "APP_ENV=production\nAPP_KEY=base64:old\n")
		a := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv))

		out, code := call(t, a, "key:generate")
		if code != 0 {
			t.Fatalf("code %d", code)
		}
		wantContains(t, out, "APPLICATION IN PRODUCTION", "Command cancelled.")
		data, _ := os.ReadFile(filepath.Join(base, ".env"))
		if !strings.Contains(string(data), "APP_KEY=base64:old\n") {
			t.Errorf("key changed without --force: %q", data)
		}

		// An interactive "yes" proceeds.
		a.Console().SetPrompter(console.NewFakePrompter().
			ExpectConfirmation("Are you sure you want to run this command?", true))
		out, _ = call(t, a, "key:generate")
		wantContains(t, out, "Application key set successfully.")
		a.Console().SetPrompter(nil)

		// The key in the file no longer matches app.key, so a second run
		// cannot find the line to replace, as in the source.
		out, code = call(t, a, "key:generate --force")
		if code != 1 || !strings.Contains(out, "No APP_KEY variable") {
			t.Errorf("stale key: code %d: %s", code, out)
		}
	})

	t.Run("missing env file", func(t *testing.T) {
		a := consoleApp(t)
		out, code := call(t, a, "key:generate")
		if code != 1 || !strings.Contains(out, "No APP_KEY variable") {
			t.Errorf("code %d: %s", code, out)
		}
	})
}

func symlinkSupported(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Symlink(dir, filepath.Join(dir, "probe")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links need extra privileges on this Windows host: %v", err)
		}
		t.Fatal(err)
	}
}

func TestStorageLink(t *testing.T) {
	// Source: StorageLinkCommand.
	symlinkSupported(t)
	a := consoleApp(t)
	link, target := a.PublicPath("storage"), a.StoragePath("app", "public")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	out, code := call(t, a, "storage:link")
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	// Components show paths relative to the base path, as in the source.
	relLink, relTarget := filepath.Join("public", "storage"), filepath.Join("storage", "app", "public")
	wantContains(t, out, "The ["+relLink+"] link has been connected to ["+relTarget+"].")
	if dest, err := os.Readlink(link); err != nil || dest != target {
		t.Errorf("link = %q, %v", dest, err)
	}

	out, _ = call(t, a, "storage:link")
	wantContains(t, out, "The ["+relLink+"] link already exists.")

	out, _ = call(t, a, "storage:link --force --relative")
	wantContains(t, out, "has been connected")
	if dest, _ := os.Readlink(link); filepath.IsAbs(dest) {
		t.Errorf("relative link = %q", dest)
	}

	// A real directory is never replaced, even with --force.
	b := consoleApp(t)
	if err := os.MkdirAll(b.PublicPath("storage"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, _ = call(t, b, "storage:link --force")
	wantContains(t, out, "link already exists.")
}

func TestStorageLinkFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(dir, filepath.Join(dir, "probe")); err == nil {
		t.Skip("symbolic links work here; the failure path is covered on hosts without the privilege")
	}
	a := consoleApp(t)
	out, code := call(t, a, "storage:link")
	if code != 1 {
		t.Errorf("code = %d", code)
	}
	wantContains(t, out, "Unable to create the [", "Developer Mode")
}

func TestStorageLinkConfiguredLinks(t *testing.T) {
	symlinkSupported(t)
	base := t.TempDir()
	links := map[string]any{
		filepath.Join(base, "public", "a"): filepath.Join(base, "storage", "a"),
		filepath.Join(base, "public", "b"): filepath.Join(base, "storage", "b"),
	}
	a := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error { return r.Set("filesystems.links", links) })
	})
	out, code := call(t, a, "storage:link")
	if code != 0 || strings.Count(out, "has been connected") != 2 {
		t.Errorf("code %d: %s", code, out)
	}
	if strings.Index(out, filepath.Join("public", "a")) > strings.Index(out, filepath.Join("public", "b")) {
		t.Error("links are not processed in sorted order")
	}

	// The about command reports the link status.
	out, _ = call(t, a, "about --only=storage")
	wantContains(t, out, "Storage", "LINKED")
}

func TestConfigShow(t *testing.T) {
	// Source: ConfigShowCommand.
	type mailConfig struct {
		Default string `json:"default"`
		Port    int    `json:"port"`
	}
	a := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error {
			if err := r.Set("services", map[string]any{
				"stripe": map[string]any{"key": "pk", "enabled": true, "fee": 2.5, "retries": 3, "webhook": nil, "tags": []any{}},
			}); err != nil {
				return err
			}
			return config.Register(r, "mail", mailConfig{Default: "smtp", Port: 25})
		})
	})

	out, code := call(t, a, "config:show services")
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	wantContains(t, out, "services", "stripe ⇁ key", " pk", "true", "2.5", " 3", "null", "stripe ⇁ tags")

	out, _ = call(t, a, "config:show app.name")
	wantContains(t, out, "app.name", "Golara")

	out, _ = call(t, a, "config:show mail")
	wantContains(t, out, "default", "smtp", "port", "25")

	out, code = call(t, a, "config:show nope")
	if code != 1 {
		t.Errorf("code = %d", code)
	}
	wantContains(t, out, "Configuration file or key nope does not exist.")
}

func TestFormatConfig(t *testing.T) {
	if got := formatConfigKey("a.b.c"); got != "<fg=gray>a ⇁ b ⇁</> c" {
		t.Errorf("formatConfigKey = %q", got)
	}
	if got := formatConfigKey("plain"); got != "plain" {
		t.Errorf("formatConfigKey = %q", got)
	}
	cases := map[string]any{
		"null": nil, "false": false, "7": int64(7), "1.5": float32(1.5), "[]": []any{}, "struct {}": struct{}{},
	}
	for want, v := range cases {
		if got := console.StripTags(formatConfigValue(v)); got != want {
			t.Errorf("formatConfigValue(%#v) = %q, want %q", v, got, want)
		}
	}
	if !isContainer(map[string]any{}) || isContainer("x") {
		t.Error("isContainer")
	}
}

func TestAbout(t *testing.T) {
	// Source: AboutCommand.
	a := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error {
			if err := r.Set("app.debug", true); err != nil {
				return err
			}
			if err := r.Set("cache.default", "redis"); err != nil {
				return err
			}
			return r.Set("logging", map[string]any{
				"default":  "stack",
				"channels": map[string]any{"stack": map[string]any{"driver": "stack", "channels": []any{"single", "daily"}}, "single": map[string]any{"driver": "null"}, "daily": map[string]any{"driver": "null"}},
			})
		})
	})
	a.AddAbout("Custom", func() []AboutItem {
		return []AboutItem{{Label: "Zeta", Value: "z"}, {Label: "Alpha", Value: "a"}}
	})

	out, code := call(t, a, "about")
	if code != 0 {
		t.Fatalf("code %d", code)
	}
	wantContains(t, out, "Environment", "Application Name", "Golara Version", "Go Version", "Debug Mode", "ENABLED",
		"URL", "localhost", "Maintenance Mode", "OFF", "Drivers", "Cache", "redis", "Logs", "stack / single, daily", "Custom")
	if strings.Index(out, "Alpha") > strings.Index(out, "Zeta") {
		t.Error("custom section is not sorted")
	}
	if strings.Contains(out, "http://") {
		t.Error("URL scheme not stripped")
	}

	out, _ = call(t, a, "about --only=custom,ENVIRONMENT")
	if strings.Contains(out, "Drivers") || !strings.Contains(out, "Custom") || !strings.Contains(out, "Environment") {
		t.Errorf("--only output:\n%s", out)
	}

	out, _ = call(t, a, "about --json")
	var data map[string]map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &data); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	env := data["environment"]
	if env["application_name"] != "Golara" || env["debug_mode"] != true || env["maintenance_mode"] != false {
		t.Errorf("environment = %v", env)
	}
	if logs, _ := data["drivers"]["logs"].([]any); len(logs) != 2 {
		t.Errorf("drivers.logs = %v", data["drivers"]["logs"])
	}
	if data["custom"]["alpha"] != "a" {
		t.Errorf("custom = %v", data["custom"])
	}
	if !strings.HasPrefix(strings.TrimSpace(out), `{"environment":{"application_name"`) {
		t.Errorf("sections or keys out of order: %s", out)
	}
}

func TestAboutPlainLogs(t *testing.T) {
	a := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error {
			return r.Set("logging", map[string]any{
				"default": "single", "channels": map[string]any{"single": map[string]any{"driver": "null"}},
			})
		})
	})
	out, _ := call(t, a, "about --only=drivers")
	wantContains(t, out, "Logs", "single")

	if _, ok := logsItem(config.New(nil)); ok {
		t.Error("logsItem without logging config")
	}
	if enabledStatus(false) != "OFF" || !strings.Contains(linkedStatus(false), "NOT LINKED") {
		t.Error("status formatting")
	}
}
