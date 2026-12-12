package gen

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const module = "github.com/samehelhawary/golara-framework"

func write(t *testing.T, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}

const listenersSrc = `package listeners

import (
	"context"
	"fmt"

	ord "%[1]s/orders"
)

type SendMail struct{}

func (SendMail) Handle(ctx context.Context, e ord.Shipped) error {
	fmt.Println("mail", e.ID)
	return nil
}

type Audit struct{ prefix string }

func NewAudit() *Audit { return &Audit{prefix: "audit"} }

func (a *Audit) Handle(_ context.Context, e *ord.Shipped) error {
	fmt.Println(a.prefix, e.ID)
	return nil
}

type Local struct{ N int }

type Counter struct{}

func (c *Counter) Handle(_, e Local) error { return nil }

type Fn func()

func (Fn) Handle(ctx context.Context, e Local) error {
	fmt.Println("fn", e.N)
	return nil
}

type Ptr struct{}

func (*Ptr) Handle(context.Context, Local) error {
	fmt.Println("ptr")
	return nil
}

type Queued struct{}

func (Queued) ShouldQueue() {}

func (*Queued) Handle(_ context.Context, e Local) error {
	fmt.Println("queued", e.N)
	return nil
}

type hidden struct{}

func (hidden) Handle(context.Context, Local) error { return nil }

type Wrong struct{}

func (Wrong) Handle(e int) error { return nil }

func (Wrong) Other(context.Context, Local) error { return nil }

type Generic[T any] struct{}

func (Generic[T]) Handle(context.Context, Local) error { return nil }
`

const mainSrc = `package main

import (
	"context"

	"%[1]s/listeners"
	"%[1]s/orders"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

func main() {
	d := events.New()
	m := queue.NewManager(queue.Config{Default: "sync", Connections: map[string]map[string]any{"sync": {"driver": "sync"}}})
	d.UseQueue(m.QueueListener)
	listeners.RegisterListeners(d)
	ctx := context.Background()
	_ = events.DispatchTo(ctx, d, orders.Shipped{ID: 1})
	_ = events.DispatchTo(ctx, d, &orders.Shipped{ID: 2})
	_ = events.DispatchTo(ctx, d, listeners.Local{N: 3})
}
`

// The generated registration compiles and registers every listener.
func TestGenerateBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	tmp, err := os.MkdirTemp(".", "buildcheck-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	pkg := module + "/internal/gen/events/" + filepath.Base(tmp)
	write(t, filepath.Join(tmp, "orders", "orders.go"), "package orders\n\ntype Shipped struct{ ID int }\n")
	write(t, filepath.Join(tmp, "listeners", "listeners.go"), strings.ReplaceAll(listenersSrc, "%[1]s", pkg))
	write(t, filepath.Join(tmp, "listeners", "listeners_test.go"), "package listeners\n")
	write(t, filepath.Join(tmp, "main.go"), strings.ReplaceAll(mainSrc, "%[1]s", pkg))
	dir := filepath.Join(tmp, "listeners")

	res, err := Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range res.Listeners {
		s := l.Type + " " + l.Event + " " + l.Make
		if l.Queued {
			s += " " + l.Name + " " + l.ListenerType
		}
		got = append(got, s)
	}
	want := []string{"Audit *ord.Shipped NewAudit()", "Fn Local *new(Fn)", "Ptr Local &Ptr{}", "Queued Local &Queued{} listeners.Queued *Queued", "SendMail ord.Shipped SendMail{}"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("listeners\n got %q\nwant %q", got, want)
	}
	if err := Check(res); !errors.Is(err, ErrStale) {
		t.Fatalf("Check before writing = %v", err)
	}
	if changed, err := Write(res); err != nil || !changed {
		t.Fatalf("Write = %v %v", changed, err)
	}
	if changed, err := Write(res); err != nil || changed {
		t.Fatalf("second Write = %v %v", changed, err)
	}
	if err := Check(res); err != nil {
		t.Fatal(err)
	}
	// The generated file is skipped when scanning again.
	again, err := Generate(Options{Dir: dir})
	if err != nil || string(again.Source) != string(res.Source) {
		t.Fatalf("regenerate: %v", err)
	}
	cmd := exec.Command("go", "run", "./"+filepath.ToSlash(tmp))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s\n%s", err, out, res.Source)
	}
	if got := strings.TrimSpace(string(out)); got != "mail 1\naudit 2\nfn 3\nptr\nqueued 3" {
		t.Errorf("output:\n%s", got)
	}
}

func TestGenerateNoListenersAndErrors(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.go"), "package a\n\nfunc New() int { return 1 }\n")
	res, err := Generate(Options{Dir: dir})
	if err != nil || res.Source != nil || len(res.Listeners) != 0 {
		t.Fatalf("empty: %+v %v", res, err)
	}
	if err := Check(res); err != nil {
		t.Fatal(err)
	}
	// A stale generated file is removed, and flagged by Check.
	write(t, res.Path, "package a\n")
	if err := Check(res); !errors.Is(err, ErrStale) {
		t.Fatalf("Check stale = %v", err)
	}
	if changed, err := Write(res); err != nil || !changed {
		t.Fatalf("Write removes: %v %v", changed, err)
	}
	if _, err := os.Stat(res.Path); !os.IsNotExist(err) {
		t.Fatal("stale file kept")
	}
	if changed, _ := Write(res); changed {
		t.Fatal("nothing to remove")
	}

	if _, err := Generate(Options{Dir: filepath.Join(dir, "missing")}); err == nil {
		t.Error("missing dir accepted")
	}
	write(t, filepath.Join(dir, "bad.go"), "package a\nfunc (")
	if _, err := Generate(Options{Dir: dir}); err == nil {
		t.Error("parse error accepted")
	}
	_ = os.Remove(filepath.Join(dir, "bad.go"))

	// An import name used for two paths is an error.
	write(t, filepath.Join(dir, "x.go"), "package a\n\nimport (\n\t\"context\"\n\tm \"x/one\"\n)\n\ntype X struct{}\n\nfunc (X) Handle(context.Context, m.E) error { return nil }\n")
	write(t, filepath.Join(dir, "y.go"), "package a\n\nimport (\n\t\"context\"\n\tm \"x/two\"\n)\n\ntype Y struct{}\n\nfunc (Y) Handle(context.Context, m.E) error { return nil }\n")
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "both") {
		t.Errorf("conflict: %v", err)
	}
	_ = os.Remove(filepath.Join(dir, "y.go"))

	// A queued listener built by its constructor, in a package that
	// imports another "queue".
	write(t, filepath.Join(dir, "x.go"), "package a\n\nimport (\n\t\"context\"\n\tqueue \"x/queue\"\n)\n\ntype X struct{}\n\nfunc NewX() *X { return nil }\n\nfunc (X) ShouldQueue() {}\n\nfunc (X) Handle(context.Context, queue.E) error { return nil }\n")
	res, err = Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if src := string(res.Source); !strings.Contains(src, `golaraqueue "github.com/samehelhawary/golara-framework/queue"`) ||
		!strings.Contains(src, `golaraqueue.RegisterListener[*X, queue.E]("a.X", func() *X { return NewX() })`) {
		t.Errorf("queued listener:\n%s", src)
	}
	_ = os.Remove(filepath.Join(dir, "x.go"))
	// A package named events gets the framework's events aliased.
	write(t, filepath.Join(dir, "x.go"), "package a\n\nimport (\n\t\"context\"\n\t\"example.com/app/events\"\n)\n\ntype X struct{}\n\nfunc (X) Handle(c context.Context, e events.E) error { return nil }\n")
	res, err = Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	src := string(res.Source)
	if !strings.Contains(src, `golaraevents "github.com/samehelhawary/golara-framework/events"`) ||
		!strings.Contains(src, "golaraevents.ListenHandler[events.E](d, X{})") || !strings.Contains(src, `"example.com/app/events"`) {
		t.Errorf("aliasing:\n%s", src)
	}
	// Handle must take a context.Context from the context package.
	write(t, filepath.Join(dir, "x.go"), "package a\n\nimport ctx \"other/context\"\n\ntype X struct{}\n\nfunc (X) Handle(c ctx.Context, e int) error { return nil }\n\nfunc (X) Other(c ctx.Context, e int) (int, error) { return 0, nil }\n")
	if res, err := Generate(Options{Dir: dir}); err != nil || len(res.Listeners) != 0 {
		t.Errorf("foreign context: %+v %v", res, err)
	}
}
