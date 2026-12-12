package gen

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

const modelsSrc = `package models

type User struct {
	ID      int
	IsAdmin bool
}

type Post struct {
	ID       int
	AuthorID int
}

type Comment struct{ ID int }

type Tag struct{}
`

const policiesSrc = `package policies

import (
	"context"
	"errors"

	"github.com/samehelhawary/golara-framework/auth/gate"
	m "%[1]s/models"
)

type PostPolicy struct{}

// Before lets admins do anything.
func (PostPolicy) Before(_ context.Context, u *m.User, ability string) gate.Response {
	if u.IsAdmin && ability != "forceDelete" {
		return gate.Allow()
	}
	return gate.Response{}
}

func (PostPolicy) View(_ context.Context, u *m.User, p *m.Post) bool { return p.AuthorID == u.ID }

// View lists are open to guests.
//
//golara:guests
func (PostPolicy) ViewAny(_ context.Context, u *m.User) bool { return true }

func (PostPolicy) Create(_ context.Context, u *m.User) gate.Response {
	return gate.Deny("no posting")
}

func (PostPolicy) Update(_ context.Context, u *m.User, p *m.Post) (bool, error) {
	if p.ID == 99 {
		return false, errors.New("db down")
	}
	return p.AuthorID == u.ID, nil
}

func (PostPolicy) ForceDelete(_ context.Context, u *m.User, p *m.Post) (gate.Response, error) {
	return gate.DenyAsNotFound(), nil
}

func (PostPolicy) Helper() int { return 1 }

func (PostPolicy) Variadic(_ context.Context, u *m.User, xs ...int) bool { return true }

// CommentPolicy is built by its constructor and registered for the type
// its directive names.
//
//golara:policy *m.Comment
type CommentPolicy struct{ open bool }

func NewCommentPolicy() *CommentPolicy { return &CommentPolicy{open: true} }

//golara:guests
func (p *CommentPolicy) Before(_ context.Context, u *m.User, ability string) gate.Response {
	if !p.open {
		return gate.Deny()
	}
	return gate.Response{}
}

func (p *CommentPolicy) Reply(_ context.Context, u *m.User, c *m.Comment, text string) bool {
	return p.open && text != ""
}

// ReportPolicy takes no model.
type ReportPolicy struct{}

func (ReportPolicy) Export(_ context.Context, u *m.User) bool { return u.IsAdmin }

type EmptyPolicy struct{}

type notExportedPolicy struct{}

func (notExportedPolicy) View(context.Context, *m.User) bool { return true }

type Helper struct{}

func (Helper) View(context.Context, *m.User) bool { return true }
`

const mainSrc = `package main

import (
	"context"
	"fmt"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"%[1]s/models"
	"%[1]s/policies"
)

func main() {
	ctx := context.Background()
	g := gate.New()
	policies.RegisterPolicies(g)
	g.Resource("reports", policies.ReportPolicy{}, map[string]string{"export": "export"})
	author := g.ForUser(&models.User{ID: 1})
	admin := g.ForUser(&models.User{ID: 2, IsAdmin: true})
	guest := g.ForUser(nil)
	mine, theirs := &models.Post{ID: 1, AuthorID: 1}, &models.Post{ID: 2, AuthorID: 3}
	r, _ := author.Inspect(ctx, "create", gate.Type[*models.Post]())
	_, err := author.Inspect(ctx, "update", &models.Post{ID: 99})
	fd, _ := admin.Inspect(ctx, "forceDelete", mine)
	fmt.Println(
		author.Allows(ctx, "view", mine), author.Allows(ctx, "view", theirs), admin.Allows(ctx, "view", theirs),
		guest.Allows(ctx, "view", mine), guest.Allows(ctx, "viewAny", gate.Type[*models.Post]()),
		guest.Allows(ctx, "view-any", gate.Type[*models.Post]()),
		r.Message(), author.Allows(ctx, "update", mine), err, fd.Status(),
		author.Allows(ctx, "reply", &models.Comment{}, "hi"), author.Allows(ctx, "reply", &models.Comment{}),
		guest.Allows(ctx, "reply", &models.Comment{}, "hi"), author.Allows(ctx, "helper", mine),
		admin.Allows(ctx, "reports.export"), author.Allows(ctx, "reports.export"),
		g.Policies(),
	)
}
`

// The generated dispatch compiles and answers like the methods.
func TestGenerateBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	tmp, err := os.MkdirTemp(".", "buildcheck-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	pkg := module + "/internal/gen/gate/" + filepath.Base(tmp)
	write(t, filepath.Join(tmp, "models", "models.go"), modelsSrc)
	write(t, filepath.Join(tmp, "policies", "policies.go"), strings.ReplaceAll(policiesSrc, "%[1]s", pkg))
	write(t, filepath.Join(tmp, "policies", "policies_test.go"), "package policies\n")
	write(t, filepath.Join(tmp, "main.go"), strings.ReplaceAll(mainSrc, "%[1]s", pkg))
	dir := filepath.Join(tmp, "policies")

	res, err := Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range res.Policies {
		var ms []string
		for _, m := range p.Methods {
			ms = append(ms, strings.Join(m.Abilities, "/"))
		}
		got = append(got, p.Type+" "+p.Model+" "+p.Make+" "+strings.Join(ms, ","))
	}
	want := []string{
		"CommentPolicy *m.Comment NewCommentPolicy() reply",
		"PostPolicy *m.Post PostPolicy{} create,forceDelete/force-delete,update,view,viewAny/view-any",
		"ReportPolicy  ReportPolicy{} export",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("policies\n got %q\nwant %q", got, want)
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
	again, err := Generate(Options{Dir: dir})
	if err != nil || string(again.Source) != string(res.Source) {
		t.Fatalf("regenerate: %v", err)
	}
	out, err := exec.Command("go", "run", "./"+filepath.ToSlash(tmp)).CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s\n%s", err, out, res.Source)
	}
	wantOut := "true false true false true true no posting true db down 404 true false false false true false [models.Comment models.Post]"
	if got := strings.TrimSpace(string(out)); got != wantOut {
		t.Errorf("output:\n got %s\nwant %s", got, wantOut)
	}
}

func TestAbilities(t *testing.T) {
	for name, want := range map[string][]string{
		"View":        {"view"},
		"ForceDelete": {"forceDelete", "force-delete"},
		"ViewAPI":     {"viewAPI", "view-api"},
		"Publish2Web": {"publish2Web", "publish2-web"},
	} {
		if got := abilities(name); !slices.Equal(got, want) {
			t.Errorf("abilities(%s) = %v", name, got)
		}
	}
}

func TestGenerateNoPoliciesAndErrors(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.go"), "package a\n\ntype APolicy struct{}\n\nfunc New() int { return 1 }\n")
	res, err := Generate(Options{Dir: dir})
	if err != nil || res.Source != nil || len(res.Policies) != 0 {
		t.Fatalf("empty: %+v %v", res, err)
	}
	if err := Check(res); err != nil {
		t.Fatal(err)
	}
	write(t, res.Path, "package a\n")
	if err := Check(res); !errors.Is(err, ErrStale) {
		t.Fatalf("Check stale = %v", err)
	}
	if changed, err := Write(res); err != nil || !changed {
		t.Fatalf("Write removes: %v %v", changed, err)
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
	write(t, filepath.Join(dir, "x.go"), "package a\n\nimport (\n\t\"context\"\n\tm \"x/one\"\n)\n\ntype XPolicy struct{}\n\nfunc (XPolicy) View(context.Context, m.U) bool { return true }\n")
	write(t, filepath.Join(dir, "y.go"), "package a\n\nimport (\n\t\"context\"\n\tm \"x/two\"\n)\n\ntype YPolicy struct{}\n\nfunc (YPolicy) View(context.Context, m.U) bool { return true }\n")
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "both") {
		t.Errorf("conflict: %v", err)
	}
	_ = os.Remove(filepath.Join(dir, "y.go"))

	// A type in a parameter must have an import.
	write(t, filepath.Join(dir, "x.go"), "package a\n\nimport \"context\"\n\ntype XPolicy struct{}\n\nfunc (XPolicy) View(context.Context, nope.U) bool { return true }\n")
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "no import") {
		t.Errorf("missing import: %v", err)
	}
	// A bad //golara:policy directive.
	write(t, filepath.Join(dir, "x.go"), "package a\n\nimport \"context\"\n\n//golara:policy [[\ntype XPolicy struct{}\n\nfunc (XPolicy) View(context.Context, int) bool { return true }\n")
	if _, err := Generate(Options{Dir: dir}); err == nil {
		t.Error("bad directive accepted")
	}
	write(t, filepath.Join(dir, "x.go"), "package a\n\nimport \"context\"\n\n//golara:policy nope.T\ntype XPolicy struct{}\n\nfunc (XPolicy) View(context.Context, int) bool { return true }\n")
	if _, err := Generate(Options{Dir: dir}); err == nil {
		t.Error("directive without import accepted")
	}

	// Packages importing their own "gate" and "context" get the
	// framework's aliased; a non-struct policy is built with new.
	write(t, filepath.Join(dir, "x.go"), `package a

import (
	stdctx "context"

	"example.com/app/context"
	"example.com/app/gate"
)

type XPolicy int

func (*XPolicy) View(c stdctx.Context, u gate.U, x context.T) bool { return true }

type ZPolicy func()

func (ZPolicy) View(c stdctx.Context, u gate.U) bool { return true }
`)
	res, err = Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	src := string(res.Source)
	for _, want := range []string{
		`golaragate "github.com/samehelhawary/golara-framework/auth/gate"`,
		`stdcontext "context"`,
		`"example.com/app/gate"`,
		"golaragate.Policy[context.T](g, new(XPolicy))",
		"// ZPolicy takes no model argument",
		"func (p *XPolicy) GateCall(ctx stdcontext.Context",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in\n%s", want, src)
		}
	}
	if !strings.Contains(construct("Z", false, false, nil), "*new(Z)") {
		t.Error("construct value non-struct")
	}

	// Methods that are not policy methods are skipped.
	write(t, filepath.Join(dir, "x.go"), `package a

import (
	ctx "other/context"
	"context"
)

type XPolicy struct{}

func (XPolicy) A(c ctx.Context, u int) bool { return true }
func (XPolicy) B(c context.Context) bool { return true }
func (XPolicy) C(c context.Context, u int) int { return 0 }
func (XPolicy) D(c context.Context, u int) (int, error) { return 0, nil }
func (XPolicy) E(c context.Context, u int) {}
func (XPolicy) Before(c context.Context, u int) bool { return true }
func (XPolicy) GateHas(string) bool { return true }
`)
	if res, err := Generate(Options{Dir: dir}); err != nil || len(res.Policies) != 0 {
		t.Errorf("non-policy methods: %+v %v", res, err)
	}
}
