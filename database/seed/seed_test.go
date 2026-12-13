package seed

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
)

type recordSeeder struct {
	name string
	log  *[]string
	next []any
	err  error
}

func (s recordSeeder) Run(ctx context.Context) error {
	*s.log = append(*s.log, s.name)
	if len(s.next) > 0 {
		if err := Call(ctx, s.next...); err != nil {
			return err
		}
	}
	return s.err
}

func register(t *testing.T, name string, s Seeder) {
	t.Helper()
	Register(name, s)
	t.Cleanup(func() { Forget(name) })
}

// withIO runs fn inside a console command and returns its output.
func withIO(t *testing.T, fn func(ctx context.Context, io *console.IO) error) (string, error) {
	t.Helper()
	app := console.New("test", "1")
	var runErr error
	if err := app.Register(console.NewClosure("run", func(ctx context.Context, io *console.IO) error {
		runErr = fn(ctx, io)
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	out, _, err := app.Call(context.Background(), "run")
	if err != nil {
		t.Fatal(err)
	}
	return out, runErr
}

var spaces = regexp.MustCompile(`\s*\.+\s*`)

// Source: DatabaseSeederTest::testCallResolveTheClassAndCallsRun
func TestCallResolvesTheSeederAndRunsIt(t *testing.T) {
	var log []string
	register(t, "ClassName", recordSeeder{name: "ClassName", log: &log})
	out, err := withIO(t, func(ctx context.Context, io *console.IO) error {
		return NewRunner(WithOutput(io)).Call(ctx, "ClassName")
	})
	if err != nil || len(log) != 1 {
		t.Fatalf("err = %v, log = %v", err, log)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || spaces.ReplaceAllString(strings.TrimSpace(lines[0]), " ") != "ClassName RUNNING" ||
		!regexp.MustCompile(`^ClassName \d+ ms DONE$`).MatchString(spaces.ReplaceAllString(strings.TrimSpace(lines[1]), " ")) {
		t.Errorf("output = %q", out)
	}
	if !strings.HasSuffix(out, "\n\n") {
		t.Errorf("no blank line after DONE: %q", out)
	}
}

// Source: DatabaseSeederTest::testInjectDependenciesOnRunMethod (the
// container and database travel in the context instead).
func TestSeedersReachTheContainerAndDatabase(t *testing.T) {
	c := container.New()
	m := database.NewManager(database.Config{})
	var gotC *container.Container
	var gotM *database.Manager
	err := NewRunner(WithContainer(c), WithDatabase(m)).Call(context.Background(), Func(func(ctx context.Context) error {
		gotC, gotM = Container(ctx), DB(ctx)
		return nil
	}))
	if err != nil || gotC != c || gotM != m {
		t.Fatalf("container %v, db %v, err %v", gotC, gotM, err)
	}
	if Container(context.Background()) != nil {
		t.Error("Container without a runner")
	}
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev) })
	if DB(context.Background()) != m {
		t.Error("DB does not fall back to database.Default")
	}
}

func TestNestedCallsShareTheRunner(t *testing.T) {
	var log []string
	register(t, "DatabaseSeeder", recordSeeder{name: "DatabaseSeeder", log: &log, next: []any{"UserSeeder", []string{"PostSeeder"}}})
	register(t, "UserSeeder", recordSeeder{name: "UserSeeder", log: &log, next: []any{"PostSeeder"}})
	register(t, "PostSeeder", recordSeeder{name: "PostSeeder", log: &log})
	r := NewRunner()
	if err := r.Call(context.Background(), `Database\Seeders\DatabaseSeeder`); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(log, ","); got != "DatabaseSeeder,UserSeeder,PostSeeder,PostSeeder" {
		t.Errorf("log = %s", got)
	}
	if got := strings.Join(r.Called(), ","); got != "PostSeeder,UserSeeder,PostSeeder,DatabaseSeeder" {
		t.Errorf("called = %s", got)
	}
}

// Source: Seeder::callOnce
func TestCallOnceSkipsSeedersAlreadyRun(t *testing.T) {
	var log []string
	register(t, "UserSeeder", recordSeeder{name: "UserSeeder", log: &log})
	ctx := WithRunner(context.Background(), NewRunner())
	for range 3 {
		if err := CallOnce(ctx, "UserSeeder"); err != nil {
			t.Fatal(err)
		}
	}
	if err := Call(ctx, "UserSeeder"); err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 {
		t.Errorf("ran %d times, want 2", len(log))
	}
}

func TestCallSilentPrintsNothing(t *testing.T) {
	var log []string
	register(t, "UserSeeder", recordSeeder{name: "UserSeeder", log: &log})
	out, err := withIO(t, func(ctx context.Context, io *console.IO) error {
		return CallSilent(WithRunner(ctx, NewRunner(WithOutput(io))), "UserSeeder")
	})
	if err != nil || out != "" || len(log) != 1 {
		t.Fatalf("out %q, err %v, log %v", out, err, log)
	}
}

func TestCallErrors(t *testing.T) {
	ctx := context.Background()
	err := Call(ctx, "Missing")
	var nf *NotFoundError
	if !errors.Is(err, ErrNotFound) || !errors.As(err, &nf) || nf.Name != "Missing" ||
		err.Error() != "seed: seeder [Missing] does not exist" {
		t.Errorf("missing = %v", err)
	}
	if err := Call(ctx, []string{"Missing"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing in list = %v", err)
	}
	if err := Call(ctx, 42); err == nil || !strings.Contains(err.Error(), "cannot call int") {
		t.Errorf("bad type = %v", err)
	}
	boom := errors.New("boom")
	var log []string
	register(t, "Bad", recordSeeder{name: "Bad", log: &log, err: boom})
	r := NewRunner()
	if err := r.Call(ctx, "Bad"); !errors.Is(err, boom) {
		t.Errorf("seeder error = %v", err)
	}
	if len(r.Called()) != 0 {
		t.Error("a failed seeder was recorded as called")
	}
}

type namedSeeder struct{}

func (namedSeeder) Run(context.Context) error { return nil }
func (namedSeeder) SeederName() string        { return "Custom" }
func (namedSeeder) WithoutModelEvents()       {}

func TestRegistryAndNames(t *testing.T) {
	register(t, `\Database\Seeders\Fqn`, namedSeeder{})
	if name, _, ok := Lookup("Fqn"); !ok || name != `Database\Seeders\Fqn` {
		t.Errorf("lookup short = %q %v", name, ok)
	}
	register(t, "Short", namedSeeder{})
	if name, _, ok := Lookup(`\Database\Seeders\Short`); !ok || name != "Short" {
		t.Errorf("lookup fqn = %q %v", name, ok)
	}
	if _, _, ok := Lookup("Nope"); ok {
		t.Error("found an unregistered seeder")
	}
	names := Names()
	if !strings.Contains(strings.Join(names, ","), `Database\Seeders\Fqn,Short`) {
		t.Errorf("names = %v", names)
	}
	if nameOf(As("Alias", namedSeeder{})) != "Alias" {
		t.Error("As did not rename")
	}
	if nameOf(namedSeeder{}) != "Custom" || nameOf(&recordSeeder{}) != "seed.recordSeeder" {
		t.Errorf("NameOf = %q, %q", nameOf(namedSeeder{}), nameOf(&recordSeeder{}))
	}
	var _ WithoutModelEvents = namedSeeder{}
	for _, bad := range []func(){func() { Register("", namedSeeder{}) }, func() { Register("x", nil) }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("Register did not panic")
				}
			}()
			bad()
		}()
	}
}

func TestCallOnceByValueUsesTheName(t *testing.T) {
	n := 0
	s := Func(func(context.Context) error { n++; return nil })
	r := NewRunner()
	_ = r.CallOnce(context.Background(), s)
	_ = r.CallOnce(context.Background(), s)
	if n != 1 {
		t.Errorf("ran %d times", n)
	}
}

func TestFormatMillis(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0", 12 * time.Millisecond: "12", 1234 * time.Millisecond: "1,234", 1234567 * time.Millisecond: "1,234,567", 1500 * time.Microsecond: "2",
	} {
		if got := formatMillis(d); got != want {
			t.Errorf("FormatMillis(%v) = %q, want %q", d, got, want)
		}
	}
}

type mutedSeeder struct{ muted, nested *bool }

func (s mutedSeeder) Run(ctx context.Context) error {
	*s.muted = strata.EventsDisabled(ctx)
	return Call(ctx, Func(func(ctx context.Context) error {
		*s.nested = strata.EventsDisabled(ctx)
		return nil
	}))
}
func (mutedSeeder) WithoutModelEvents() {}

func TestWithoutModelEvents(t *testing.T) {
	var muted, nested, plain bool
	r := NewRunner()
	if err := r.Call(context.Background(), As("Muted", mutedSeeder{&muted, &nested})); err != nil {
		t.Fatal(err)
	}
	if !muted || !nested {
		t.Errorf("muted = %v, nested = %v; a WithoutModelEvents seeder and the seeders it calls run without model events", muted, nested)
	}
	plain = true
	if err := r.Call(context.Background(), Func(func(ctx context.Context) error {
		plain = strata.EventsDisabled(ctx)
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	if plain {
		t.Error("an unmarked seeder should keep model events")
	}
}
