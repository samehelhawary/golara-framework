package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMakeCommandsRunWithoutAnApp(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "app", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// The base path is the module root above the working directory.
	t.Chdir(sub)

	out, err := runCLI(t, "make:controller", "PostController", "--resource")
	if err != nil || !strings.Contains(out, "created successfully") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "app", "http", "controllers", "post_controller.go"))
	if err != nil || !strings.Contains(string(b), "Index(c *http.Ctx) error") {
		t.Fatalf("controller: %v\n%s", err, b)
	}

	// Generators call each other.
	if out, err = runCLI(t, "make:model", "Post", "-fs"); err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	for _, f := range []string{"app/models/post.go", "database/factories/post_factory.go", "database/seeders/post_seeder.go"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}

	// An existing file is reported with exit code 0, as in the source
	// framework.
	out, err = runCLI(t, "make:controller", "PostController")
	if err != nil || !strings.Contains(out, "already exists") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	// A failure is an error; the output says why.
	out, err = runCLI(t, "make:controller", "func")
	if !errors.Is(err, errGenerator) || !strings.Contains(out, "reserved") {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// Aliases and stub:publish.
	if out, err = runCLI(t, "make:embed", "HasUUID"); err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if out, err = runCLI(t, "stub:publish"); err != nil || !strings.Contains(out, "Stubs published successfully.") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "stubs", "model.go.stub")); err != nil {
		t.Error(err)
	}
}

func TestMakeBasePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"make:rule", "Upper", "--base-path=" + dir}, {"make:rule", "--base-path", dir, "Lower"}} {
		if out, err := runCLI(t, args...); err != nil {
			t.Fatalf("out=%q err=%v", out, err)
		}
	}
	for _, f := range []string{"upper.go", "lower.go"} {
		if _, err := os.Stat(filepath.Join(dir, "app", "rules", f)); err != nil {
			t.Error(err)
		}
	}
}

// The make:*-table commands of the application binary run from golara
// too, in the application root, without booting the application.
func TestMakeTableCommands(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	created := func(table string) {
		t.Helper()
		m, _ := filepath.Glob(filepath.Join(dir, "database", "migrations", "*_create_"+table+"_table.go"))
		if len(m) != 1 {
			t.Fatalf("migrations of %s = %v", table, m)
		}
		if b, err := os.ReadFile(m[0]); err != nil || !strings.Contains(string(b), `s.Create(ctx, "`+table+`"`) {
			t.Errorf("%s: %v\n%s", m[0], err, b)
		}
	}
	for _, tc := range [][]string{
		{"notifications", "make:notifications-table"},
		{"sessions", "session:table"}, // an alias
		{"work", "make:queue-table", "--table=work"},
	} {
		out, err := runCLI(t, tc[1:]...)
		if err != nil || !strings.Contains(out, "Migration created successfully.") {
			t.Fatalf("%v: out=%q err=%v", tc[1:], out, err)
		}
		created(tc[0])
	}
	out, err := runCLI(t, "make:notifications-table")
	if !errors.Is(err, errGenerator) || !strings.Contains(out, "Migration already exists.") {
		t.Errorf("second run: out=%q err=%v", out, err)
	}
}

func TestMakeCommandsListed(t *testing.T) {
	out, err := runCLI(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{
		"make:model", "make:controller", "make:migration", "stub:publish",
		"make:cache-table", "make:notifications-table", "make:queue-table", "make:queue-batches-table",
		"make:queue-failed-table", "make:session-table",
	} {
		if !strings.Contains(out, c) {
			t.Errorf("help misses %s:\n%s", c, out)
		}
	}
}

func TestModuleRootFallsBackToDir(t *testing.T) {
	dir := t.TempDir()
	if got := moduleRoot(dir); got != dir && !strings.HasPrefix(dir, got) {
		t.Errorf("moduleRoot(%s) = %s", dir, got)
	}
}

// golara make:migration names migrations in the application's timezone,
// as the application's own make:migration does: APP_TIMEZONE of the
// environment or of .env, else UTC; never the machine's local time.
func TestGeneratorsUseTheAppTimezone(t *testing.T) {
	t.Setenv("APP_TIMEZONE", "")
	dir := t.TempDir()
	if got := appLocation(dir); got != time.UTC {
		t.Errorf("no .env: %v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("APP_NAME=Shop\nAPP_TIMEZONE=\"Pacific/Kiritimati\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := targetAt(dir).Now().Location().String(); got != "Pacific/Kiritimati" {
		t.Errorf(".env: %v", got)
	}
	t.Setenv("APP_TIMEZONE", "Europe/Paris")
	if got := appLocation(dir).String(); got != "Europe/Paris" {
		t.Errorf("environment: %v", got)
	}
}
