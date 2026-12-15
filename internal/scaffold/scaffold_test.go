package scaffold_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/internal/scaffold"
)

// env is an application directory with the generators registered.
type env struct {
	t    *testing.T
	base string
	app  *console.Application
	fake *console.FakePrompter
}

var fixedNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, base: t.TempDir()}
	e.write("go.mod", "module example.com/shop\n\ngo 1.27\n")
	e.app = console.New("golara", "test")
	now := fixedNow
	target := func() scaffold.Target {
		return scaffold.Target{Base: e.base, Now: func() time.Time { return now }}
	}
	if err := e.app.Register(scaffold.Commands(target)...); err != nil {
		t.Fatal(err)
	}
	return e
}

// prompts makes the commands interactive, answering with f.
func (e *env) prompts(f *console.FakePrompter) *env {
	e.fake = f
	e.app.SetPrompter(f)
	return e
}

func (e *env) run(name string, args ...string) (string, int) {
	e.t.Helper()
	out, code, err := e.app.Call(context.Background(), name, args...)
	if err != nil && code == 0 {
		code = 1
	}
	if e.fake != nil {
		if err := e.fake.Verify(); err != nil {
			e.t.Fatal(err)
		}
	}
	return out, code
}

// ok runs a generator that must succeed.
func (e *env) ok(name string, args ...string) string {
	e.t.Helper()
	out, code := e.run(name, args...)
	if code != 0 {
		e.t.Fatalf("%s %v exited %d:\n%s", name, args, code, out)
	}
	return out
}

func (e *env) path(rel string) string { return filepath.Join(e.base, filepath.FromSlash(rel)) }

func (e *env) write(rel, content string) {
	e.t.Helper()
	p := e.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) mkdir(rel string) {
	e.t.Helper()
	if err := os.MkdirAll(e.path(rel), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

// has asserts the file exists and contains every want.
func (e *env) has(rel string, wants ...string) string {
	e.t.Helper()
	b, err := os.ReadFile(e.path(rel))
	if err != nil {
		e.t.Fatalf("missing %s: %v", rel, err)
	}
	s := string(b)
	for _, w := range wants {
		if !strings.Contains(s, w) {
			e.t.Errorf("%s does not contain %q:\n%s", rel, w, s)
		}
	}
	return s
}

// lacks asserts the file does not contain any of the strings.
func (e *env) lacks(rel string, nots ...string) {
	e.t.Helper()
	s := e.has(rel)
	for _, n := range nots {
		if strings.Contains(s, n) {
			e.t.Errorf("%s contains %q:\n%s", rel, n, s)
		}
	}
}

func (e *env) missing(rel string) {
	e.t.Helper()
	if _, err := os.Stat(e.path(rel)); err == nil {
		e.t.Errorf("%s exists", rel)
	}
}

// glob returns the files matching pattern, relative to the base.
func (e *env) glob(pattern string) []string {
	e.t.Helper()
	m, err := filepath.Glob(e.path(pattern))
	if err != nil {
		e.t.Fatal(err)
	}
	for i := range m {
		m[i], _ = filepath.Rel(e.base, m[i])
		m[i] = filepath.ToSlash(m[i])
	}
	return m
}

// --- CastMakeCommandTest ---------------------------------------------------------

func TestCastMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:cast", "Foo")
	e.has("app/casts/foo.go", "package casts", "type Foo struct", "func (c *Foo) Scan(src any) error", "func (c Foo) Value() (driver.Value, error)")
}

func TestCastMakeInbound(t *testing.T) {
	e := newEnv(t)
	e.ok("make:cast", "Foo", "--inbound")
	e.has("app/casts/foo.go", "type Foo struct", "Scan(src any) error")
}

// --- ChannelMakeCommandTest ------------------------------------------------------

func TestChannelMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:channel", "FooChannel")
	e.has("app/broadcasting/foo_channel.go", "package broadcasting", "type FooChannel struct{}",
		"func (FooChannel) Join(ctx context.Context, user any, params broadcast.Params) (any, error)")
}

// --- ClassMakeCommandTest --------------------------------------------------------

func TestClassMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:class", "Reverse")
	e.lacks("app/reverse.go", "Invoke")
	e.has("app/reverse.go", "package app", "type Reverse struct{}", "func NewReverse() *Reverse")
}

func TestClassMakeInvokable(t *testing.T) {
	e := newEnv(t)
	e.ok("make:class", "Reverse", "--invokable")
	e.has("app/reverse.go", "type Reverse struct{}", "func (x *Reverse) Invoke()")
}

// --- ComponentMakeCommandTest ----------------------------------------------------

func TestComponentMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:component", "Foo")
	e.has("resources/views/component_foo.go", "package views", "type Foo struct", "katana.Component", "func NewFoo() Foo")
	e.has("resources/views/components/foo.katana.html", "@data(Foo)")
	e.missing("tests/feature/view/components/foo_test.go")
}

func TestComponentMakeInline(t *testing.T) {
	e := newEnv(t)
	e.ok("make:component", "Foo", "--inline")
	e.has("resources/views/components/foo.katana.html", "@props()")
	e.missing("resources/views/component_foo.go")
}

func TestComponentMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:component", "Foo", "--test")
	e.has("resources/views/component_foo.go", "type Foo struct")
	e.has("tests/feature/view/components/foo_test.go", "func TestFoo(t *testing.T)")
}

func TestComponentMakeCustomPath(t *testing.T) {
	e := newEnv(t)
	e.ok("make:component", "Foo", "--path=custom/path")
	e.has("resources/views/component_foo.go", "type Foo struct")
	e.has("resources/views/custom/path/foo.katana.html", "@data(Foo)")
}

func TestComponentMakeNested(t *testing.T) {
	e := newEnv(t)
	e.ok("make:component", "Foo/Bar")
	e.has("resources/views/component_foo_bar.go", "type FooBar struct", "func NewFooBar() FooBar")
	e.has("resources/views/components/foo/bar.katana.html", "@data(FooBar)")
}

func TestComponentMakeNestedCustomPath(t *testing.T) {
	e := newEnv(t)
	e.ok("make:component", "Foo/Bar", "--path=custom/path")
	e.has("resources/views/component_foo_bar.go", "type FooBar struct")
	e.has("resources/views/custom/path/bar.katana.html", "@data(FooBar)")
}

// --- ConsoleMakeCommandTest ------------------------------------------------------

func TestConsoleMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:command", "FooCommand")
	e.has("app/console/commands/foo_command.go", "package commands", "type FooCommand struct{}",
		`func (FooCommand) Signature() string { return "app:foo-command" }`,
		"func (FooCommand) Handle(ctx context.Context, io *console.IO) error")
}

func TestConsoleMakeWithCommandOption(t *testing.T) {
	e := newEnv(t)
	e.ok("make:command", "FooCommand", "--command=foo:bar")
	e.has("app/console/commands/foo_command.go", `return "foo:bar"`)
}

// --- ControllerMakeCommandTest ---------------------------------------------------

var resourceMethods = []string{"Index", "Create", "Store", "Show", "Edit", "Update", "Destroy"}

func methods(names ...string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = ") " + n + "(c *http.Ctx) error"
	}
	return out
}

func TestControllerMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController")
	e.has("app/http/controllers/foo_controller.go", "package controllers", "type FooController struct")
	e.lacks("app/http/controllers/foo_controller.go", methods(resourceMethods...)...)
	e.missing("tests/feature/http/controllers/foo_controller_test.go")
}

func TestControllerMakeWhenBaseControllerExists(t *testing.T) {
	e := newEnv(t)
	e.write("app/http/controllers/controller.go", "package controllers\n\ntype Controller struct{}\n")
	e.ok("make:controller", "FooController")
	e.has("app/http/controllers/foo_controller.go", "type FooController struct{ Controller }")
	e.ok("make:controller", "Admin/BarController")
	e.has("app/http/controllers/admin/bar_controller.go", "package admin",
		`"example.com/shop/app/http/controllers"`, "type BarController struct{ controllers.Controller }")
}

func TestControllerMakeInvokableType(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--type=invokable")
	e.has("app/http/controllers/foo_controller.go", ") Handle(c *http.Ctx) error")
}

func TestControllerMakeInvokable(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--invokable")
	e.has("app/http/controllers/foo_controller.go", ") Handle(c *http.Ctx) error")
	e.lacks("app/http/controllers/foo_controller.go", methods("Index")...)
}

func TestControllerMakeModel(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--model=Foo")
	// The model did not exist: it was generated (yes is the default).
	e.has("app/models/foo.go", "type Foo struct")
	e.has("app/http/controllers/foo_controller.go", append(methods(resourceMethods...),
		`models "example.com/shop/app/models"`, `routebind.Get[*models.Foo](c, "foo")`)...)
}

func TestControllerMakeModelAndParent(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--model=Foo", "--parent=Bar")
	e.has("app/models/bar.go", "type Bar struct")
	e.has("app/http/controllers/foo_controller.go", append(methods(resourceMethods...),
		`routebind.Get[*models.Bar](c, "bar")`, `routebind.Get[*models.Foo](c, "foo")`)...)
}

func TestControllerMakeAPI(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--api")
	e.has("app/http/controllers/foo_controller.go", methods("Index", "Store", "Show", "Update", "Destroy")...)
	e.lacks("app/http/controllers/foo_controller.go", methods("Create", "Edit")...)
}

func TestControllerMakeInvokableIgnoresAPI(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--api", "--invokable")
	e.has("app/http/controllers/foo_controller.go", ") Handle(c *http.Ctx) error")
	e.lacks("app/http/controllers/foo_controller.go", methods("Index", "Store")...)
}

func TestControllerMakeAPIAndModel(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--model=Foo", "--api")
	e.has("app/http/controllers/foo_controller.go", append(methods("Index", "Store", "Show", "Update", "Destroy"),
		`routebind.Get[*models.Foo](c, "foo")`)...)
	e.lacks("app/http/controllers/foo_controller.go", methods("Create", "Edit")...)
}

func TestControllerMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--test")
	e.has("app/http/controllers/foo_controller.go", "type FooController struct")
	e.has("tests/feature/http/controllers/foo_controller_test.go", "package controllers", "func TestFooController(t *testing.T)")
}

// Beyond the source's tests: the other stub variants, form requests and the
// prompts.

func TestControllerMakeSingleton(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "ProfileController", "--singleton")
	s := e.has("app/http/controllers/profile_controller.go", append(methods("Create", "Store", "Show", "Edit", "Update", "Destroy"), "errors.Abort(404)")...)
	if strings.Contains(s, ") Index(") {
		t.Error("a singleton controller has no Index")
	}
	e.ok("make:controller", "Profile2Controller", "--singleton", "--creatable", "--api")
	e.lacks("app/http/controllers/profile2_controller.go", "errors.Abort(404)", ") Create(", ") Edit(")
}

func TestControllerMakeRequests(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController", "--model=Foo", "--requests")
	e.has("app/http/requests/store_foo_request.go", "type StoreFooRequest struct{}")
	e.has("app/http/requests/update_foo_request.go", "type UpdateFooRequest struct{}")
	e.has("app/http/controllers/foo_controller.go",
		"validation.Validated[requests.StoreFooRequest](c)", "validation.Validated[requests.UpdateFooRequest](c)")
}

func TestControllerMakeAlreadyExists(t *testing.T) {
	e := newEnv(t)
	e.ok("make:controller", "FooController")
	out, code := e.run("make:controller", "FooController")
	if code != 0 || !strings.Contains(out, "Controller already exists.") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	e.ok("make:controller", "FooController", "--force", "--resource")
	e.has("app/http/controllers/foo_controller.go", methods("Index")...)
}

func TestControllerMakeDeclinesMissingModel(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectConfirmation("A models.Foo model does not exist. Do you want to generate it?", false))
	e.ok("make:controller", "FooController", "--model=Foo")
	e.missing("app/models/foo.go")
	e.has("app/http/controllers/foo_controller.go", "models.Foo")
}

func TestControllerMakeAsksForType(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectQuestion("What should the controller be named?", "FooController").
		ExpectChoice("Which type of controller would you like?", "api").
		ExpectQuestion("What model is this api controller for? (Optional)", ""))
	e.ok("make:controller")
	e.has("app/http/controllers/foo_controller.go", methods("Index", "Store")...)
	e.lacks("app/http/controllers/foo_controller.go", methods("Create")...)
}

func TestControllerMakeUnknownType(t *testing.T) {
	e := newEnv(t)
	out, code := e.run("make:controller", "FooController", "--type=nope")
	if code == 0 || !strings.Contains(out, "controller.nope.go.stub") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

// --- EnumMakeCommandTest ---------------------------------------------------------

func TestEnumMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:enum", "StatusEnum")
	e.has("app/status_enum.go", "package app", "type StatusEnum int")
}

func TestEnumMakeString(t *testing.T) {
	e := newEnv(t)
	e.ok("make:enum", "StatusEnum", "--string")
	e.has("app/status_enum.go", "type StatusEnum string")
}

func TestEnumMakeInt(t *testing.T) {
	e := newEnv(t)
	e.ok("make:enum", "StatusEnum", "--int")
	e.has("app/status_enum.go", "type StatusEnum int")
}

func TestEnumMakeInEnumsFolder(t *testing.T) {
	e := newEnv(t)
	e.mkdir("app/enums")
	e.ok("make:enum", "StatusEnum")
	e.has("app/enums/status_enum.go", "package enums", "type StatusEnum int")
}

func TestEnumMakeInEnumerationsFolder(t *testing.T) {
	e := newEnv(t)
	e.mkdir("app/enumerations")
	e.ok("make:enum", "StatusEnum")
	e.has("app/enumerations/status_enum.go", "package enumerations")
}

// --- EventMakeCommandTest --------------------------------------------------------

func TestEventMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:event", "FooCreated")
	e.has("app/events/foo_created.go", "package events", "type FooCreated struct{}")
	// A method named BroadcastOn makes an event broadcast, so a plain
	// event has none.
	e.lacks("app/events/foo_created.go", "BroadcastOn", "broadcast")
}

func TestEventMakeBroadcast(t *testing.T) {
	e := newEnv(t)
	e.ok("make:event", "FooCreated", "--broadcast")
	e.has("app/events/foo_created.go", "package events", "type FooCreated struct{}",
		`"github.com/samehelhawary/golara-framework/broadcast"`,
		"func (FooCreated) BroadcastOn() []broadcast.Channel")
}

// --- ExceptionMakeCommandTest ----------------------------------------------------

func TestExceptionMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:exception", "ThrowUp")
	e.has("app/exceptions/throw_up.go", "package exceptions", "type ThrowUp struct", "func (e *ThrowUp) Error() string")
	e.lacks("app/exceptions/throw_up.go", "Render(", "Report(")
}

func TestExceptionMakeReport(t *testing.T) {
	e := newEnv(t)
	e.ok("make:exception", "ThrowUp", "--report")
	e.has("app/exceptions/throw_up.go", "func (e *ThrowUp) Report(ctx context.Context) bool")
	e.lacks("app/exceptions/throw_up.go", "Render(")
}

func TestExceptionMakeRender(t *testing.T) {
	e := newEnv(t)
	e.ok("make:exception", "ThrowUp", "--render")
	e.has("app/exceptions/throw_up.go", "func (e *ThrowUp) Render(c *http.Ctx) error")
	e.lacks("app/exceptions/throw_up.go", "Report(")
}

func TestExceptionMakeReportAndRender(t *testing.T) {
	e := newEnv(t)
	e.ok("make:exception", "ThrowUp", "--report", "--render")
	e.has("app/exceptions/throw_up.go", "Render(c *http.Ctx) error", "Report(ctx context.Context) bool")
}

// --- FactoryMakeCommandTest ------------------------------------------------------

func TestFactoryMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:factory", "FooFactory")
	e.has("database/factories/foo_factory.go", "package factories", `models "example.com/shop/app/models"`,
		"factory.New(func(f *factory.F) *models.Foo")
}

// --- InterfaceMakeCommandTest ----------------------------------------------------

func TestInterfaceMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:interface", "Gettable")
	e.has("app/gettable.go", "package app", "type Gettable interface")
}

func TestInterfaceMakeInContracts(t *testing.T) {
	e := newEnv(t)
	e.mkdir("app/contracts")
	e.ok("make:interface", "Gettable")
	e.has("app/contracts/gettable.go", "package contracts")
}

func TestInterfaceMakeInInterfaces(t *testing.T) {
	e := newEnv(t)
	e.mkdir("app/interfaces")
	e.ok("make:interface", "Gettable")
	e.has("app/interfaces/gettable.go", "package interfaces")
}

// --- JobMakeCommandTest ----------------------------------------------------------

func TestJobMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:job", "FooCreated")
	e.has("app/jobs/foo_created.go", "package jobs", `queue.Register[FooCreated]("jobs.FooCreated")`,
		"func (FooCreated) Handle(ctx context.Context) error")
	e.missing("tests/feature/jobs/foo_created_test.go")
}

func TestJobMakeSync(t *testing.T) {
	e := newEnv(t)
	e.ok("make:job", "FooCreated", "--sync")
	e.has("app/jobs/foo_created.go", "func (FooCreated) Handle(ctx context.Context) error")
	e.lacks("app/jobs/foo_created.go", "queue.Register")
}

func TestJobMakeBatched(t *testing.T) {
	e := newEnv(t)
	e.ok("make:job", "FooCreated", "--batched")
	e.has("app/jobs/foo_created.go", "queue.Register[FooCreated]", "bus.BatchFrom(ctx)")
}

func TestWorkflowMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:workflow", "OnboardUser")
	e.has("app/workflows/onboard_user.go", "package workflows", `workflow.Register[OnboardUser]("workflows.OnboardUser")`,
		"func (w OnboardUser) Handle(run *workflow.Run) error")
	e.missing("tests/feature/workflows/onboard_user_test.go")
	if out := e.ok("make:workflow", "OnboardUser"); !strings.Contains(out, "Workflow already exists.") {
		t.Errorf("a second make:workflow: %s", out)
	}
	e.ok("make:workflow", "OnboardUser", "--force", "--test")
	e.has("tests/feature/workflows/onboard_user_test.go", "func TestOnboardUser(t *testing.T)")
}

func TestJobMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:job", "FooCreated", "--test")
	e.has("app/jobs/foo_created.go", "type FooCreated struct{}")
	e.has("tests/feature/jobs/foo_created_test.go", "func TestFooCreated(t *testing.T)")
}

// --- JobMiddlewareMakeCommandTest ------------------------------------------------

func TestJobMiddlewareMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:job-middleware", "Foo")
	e.has("app/jobs/middleware/foo.go", "package middleware",
		"func (Foo) Handle(ctx context.Context, job *queue.Job, next func(ctx context.Context) error) error")
	e.missing("tests/feature/jobs/middleware/foo_test.go")
}

func TestJobMiddlewareMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:job-middleware", "Foo", "--test")
	e.has("tests/feature/jobs/middleware/foo_test.go", "func TestFoo(t *testing.T)")
}

// --- ListenerMakeCommandTest -----------------------------------------------------

func TestListenerMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:listener", "FooListener")
	e.has("app/listeners/foo_listener.go", "package listeners", "func (FooListener) Handle(ctx context.Context, event any) error")
	e.lacks("app/listeners/foo_listener.go", "ShouldQueue")
}

func TestListenerMakeForEvent(t *testing.T) {
	e := newEnv(t)
	e.ok("make:listener", "FooListener", "--event=FooListenerCreated")
	e.has("app/listeners/foo_listener.go", `"example.com/shop/app/events"`,
		"Handle(ctx context.Context, event events.FooListenerCreated) error")
}

func TestListenerMakeForFrameworkEvent(t *testing.T) {
	e := newEnv(t)
	e.ok("make:listener", "FooListener", `--event=Illuminate\Auth\Events\Login`)
	e.has("app/listeners/foo_listener.go", `"github.com/samehelhawary/golara-framework/auth"`,
		"Handle(ctx context.Context, event auth.Login) error")
}

func TestListenerMakeQueued(t *testing.T) {
	e := newEnv(t)
	e.ok("make:listener", "FooListener", "--queued")
	e.has("app/listeners/foo_listener.go", "func (FooListener) ShouldQueue()", "event any")
}

func TestListenerMakeQueuedForEvent(t *testing.T) {
	e := newEnv(t)
	e.ok("make:listener", "FooListener", "--queued", "--event=FooListenerCreated")
	e.has("app/listeners/foo_listener.go", "ShouldQueue()", "event events.FooListenerCreated")
}

func TestListenerMakeQueuedForFrameworkEvent(t *testing.T) {
	e := newEnv(t)
	e.ok("make:listener", "FooListener", "--queued", `--event=Illuminate\Auth\Events\Login`)
	e.has("app/listeners/foo_listener.go", "ShouldQueue()", "event auth.Login")
}

func TestListenerMakeQueuedWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:listener", "FooListener", "--queued", "--test")
	e.has("tests/feature/listeners/foo_listener_test.go", "func TestFooListener(t *testing.T)")
}

func TestListenerMakeForGoType(t *testing.T) {
	e := newEnv(t)
	e.ok("make:listener", "FooListener", "--event=example.com/other/pkg.Thing")
	e.has("app/listeners/foo_listener.go", `"example.com/other/pkg"`, "event pkg.Thing")
}

// --- MailMakeCommandTest ---------------------------------------------------------

func TestMailMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:mail", "FooMail")
	e.has("app/mail/foo_mail.go", "package mail", "type FooMail struct{}", `Subject: "Foo Mail"`,
		`mail.Content{View: mail.View("view.name")}`)
	e.missing("tests/feature/mail/foo_mail_test.go")
}

// A queued mailable must be registered (mail.Register), as make:job
// registers its job: every mail stub writes the registration.
func TestMailMakeRegistersForQueueing(t *testing.T) {
	for _, args := range [][]string{{"FooMail"}, {"FooMail", "--markdown=foo-mail"}, {"FooMail", "--view=foo-mail"}} {
		e := newEnv(t)
		e.ok("make:mail", args...)
		e.has("app/mail/foo_mail.go", `func init() { mail.Register[FooMail]("mail.FooMail") }`)
	}
	e := newEnv(t)
	e.ok("make:mail", "Orders/Shipped")
	e.has("app/mail/orders/shipped.go", `func init() { mail.Register[Shipped]("orders.Shipped") }`)
}

func TestMailMakeMarkdown(t *testing.T) {
	e := newEnv(t)
	e.ok("make:mail", "FooMail", "--markdown=foo-mail")
	e.has("app/mail/foo_mail.go", `mail.Content{Markdown: mail.View("foo-mail")}`)
	e.has("resources/views/foo-mail.katana.html", "<x-mail::message>")
}

func TestMailMakeMarkdownAlreadyExists(t *testing.T) {
	e := newEnv(t)
	e.write("resources/views/existing-markdown.katana.html", "<x-mail::message>My existing markdown</x-mail::message>")
	out := e.ok("make:mail", "FooMail", "--markdown=existing-markdown")
	if !strings.Contains(out, "Markdown view") || !strings.Contains(out, "already exists.") {
		t.Errorf("output:\n%s", out)
	}
	e.has("resources/views/existing-markdown.katana.html", "My existing markdown")
}

func TestMailMakeView(t *testing.T) {
	e := newEnv(t)
	e.ok("make:mail", "FooMail", "--view=foo-mail")
	e.has("app/mail/foo_mail.go", `mail.Content{View: mail.View("foo-mail")}`)
	e.has("resources/views/foo-mail.katana.html")
}

func TestMailMakeViewAlreadyExists(t *testing.T) {
	e := newEnv(t)
	e.write("resources/views/existing-template.katana.html", "<div>My existing template</div>")
	out := e.ok("make:mail", "FooMail", "--view=existing-template")
	if !strings.Contains(out, "View") || !strings.Contains(out, "already exists.") {
		t.Errorf("output:\n%s", out)
	}
	e.has("resources/views/existing-template.katana.html", "My existing template")
}

func TestMailMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:mail", "FooMail", "--test")
	e.has("tests/feature/mail/foo_mail_test.go", "func TestFooMail(t *testing.T)")
}

func TestMailMakeNoInitialInput(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectQuestion("What should the mailable be named?", "FooMail").
		ExpectChoice("Would you like to create a view?", "none"))
	e.ok("make:mail")
	e.has("app/mail/foo_mail.go")
	e.missing("resources/views/mail/foo-mail.katana.html")
}

func TestMailMakeViewNoInitialInput(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectQuestion("What should the mailable be named?", "FooMail").
		ExpectChoice("Would you like to create a view?", "view"))
	e.ok("make:mail")
	e.has("app/mail/foo_mail.go", `mail.View("mail.foo-mail")`)
	e.has("resources/views/mail/foo-mail.katana.html")
}

func TestMailMakeMarkdownNoInitialInput(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectQuestion("What should the mailable be named?", "FooMail").
		ExpectChoice("Would you like to create a view?", "markdown"))
	e.ok("make:mail")
	e.has("app/mail/foo_mail.go", `Markdown: mail.View("mail.foo-mail")`)
	e.has("resources/views/mail/foo-mail.katana.html", "<x-mail::message>")
}

// --- MiddlewareMakeCommandTest ---------------------------------------------------

func TestMiddlewareMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:middleware", "Foo")
	e.has("app/http/middleware/foo.go", "package middleware", "func Foo(next http.Handler) http.Handler")
	e.missing("tests/feature/http/middleware/foo_test.go")
}

func TestMiddlewareMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:middleware", "Foo", "--test")
	e.has("tests/feature/http/middleware/foo_test.go", "func TestFoo(t *testing.T)")
}

// --- MigrateMakeCommandTest ------------------------------------------------------

func TestMigrationMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:migration", "AddBarToFoosTable")
	if got := e.glob("database/migrations/*_add_bar_to_foos_table.go"); len(got) != 1 {
		t.Fatalf("migrations: %v", got)
	}
}

func TestMigrationMakeTable(t *testing.T) {
	e := newEnv(t)
	e.ok("make:migration", "AddBarToFoosTable", "--table=foobar")
	got := e.glob("database/migrations/*_add_bar_to_foos_table.go")
	if len(got) != 1 {
		t.Fatalf("migrations: %v", got)
	}
	e.has(got[0], `"foobar"`)
}

func TestMigrationMakeCreateKeyword(t *testing.T) {
	e := newEnv(t)
	e.ok("make:migration", "create_foos_table")
	got := e.glob("database/migrations/*_create_foos_table.go")
	if len(got) != 1 {
		t.Fatalf("migrations: %v", got)
	}
	e.has(got[0], `"foos"`, "Create(")
}

func TestMigrationMakeCreateOption(t *testing.T) {
	e := newEnv(t)
	e.ok("make:migration", "foos_table", "--create=foobar")
	got := e.glob("database/migrations/*_foos_table.go")
	if len(got) != 1 {
		t.Fatalf("migrations: %v", got)
	}
	e.has(got[0], `"foobar"`, "Create(")
}

// --- ModelMakeCommandTest --------------------------------------------------------

func TestModelMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo")
	e.has("app/models/foo.go", "package models", "//golara:model", "type Foo struct", "strata.IDModel")
	e.lacks("app/models/foo.go", "Factory")
	e.missing("app/http/controllers/foo_controller.go")
	e.missing("database/factories/foo_factory.go")
	e.missing("database/seeders/foo_seeder.go")
	if got := e.glob("database/migrations/*"); len(got) != 0 {
		t.Errorf("migrations: %v", got)
	}
}

func TestModelMakePivot(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--pivot")
	e.has("app/models/foo.go", "//golara:model noincrement notimestamps unguarded", "strata.Model")
}

func TestModelMakeMorphPivot(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--morph-pivot")
	e.has("app/models/foo.go", "//golara:model noincrement notimestamps unguarded", "strata.Model")
}

func TestModelMakeController(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--controller")
	e.has("app/models/foo.go", "type Foo struct")
	e.has("app/http/controllers/foo_controller.go", "type FooController struct")
	e.lacks("app/http/controllers/foo_controller.go", "models.Foo")
}

func TestModelMakeFactory(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--factory")
	e.has("app/models/foo.go", "FooFactory")
	e.has("database/factories/foo_factory.go", "models.Foo")
	e.missing("app/http/controllers/foo_controller.go")
}

func TestModelMakeFactoryDeepFolder(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo/Bar", "--factory")
	e.has("app/models/foo/bar.go", "package foo", "type Bar struct")
	e.has("database/factories/foo/bar_factory.go", "package foo", `models "example.com/shop/app/models/foo"`, "models.Bar")
}

func TestModelMakeAll(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--all")
	e.has("app/models/foo.go", "FooFactory")
	e.has("database/factories/foo_factory.go")
	e.has("database/seeders/foo_seeder.go")
	e.has("app/policies/foo_policy.go", "models.Foo")
	e.has("app/http/controllers/foo_controller.go", "routebind.Get[*models.Foo]", "requests.StoreFooRequest")
	e.has("app/http/requests/store_foo_request.go")
	e.has("app/http/requests/update_foo_request.go")
	if got := e.glob("database/migrations/*_create_foos_table.go"); len(got) != 1 {
		t.Errorf("migrations: %v", got)
	}
}

func TestModelMakeMigration(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--migration")
	got := e.glob("database/migrations/*_create_foos_table.go")
	if len(got) != 1 {
		t.Fatalf("migrations: %v", got)
	}
	e.has(got[0], `"foos"`)
}

func TestModelMakeMigrationOrderWithinSecond(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--migration")
	e.ok("make:model", "Bar", "--migration")
	got := e.glob("database/migrations/*.go")
	if len(got) != 2 || !strings.HasSuffix(got[0], "create_foos_table.go") || !strings.HasSuffix(got[1], "create_bars_table.go") {
		t.Fatalf("migrations out of order: %v", got)
	}
}

func TestModelMakeSeeder(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--seed")
	e.has("database/seeders/foo_seeder.go", "type FooSeeder struct{}")
}

func TestModelMakeNestedController(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo/Bar", "--controller")
	e.has("app/models/foo/bar.go", "type Bar struct")
	e.has("app/http/controllers/bar_controller.go", "type BarController struct")
}

func TestModelMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo", "--test")
	e.has("tests/feature/models/foo_test.go", "func TestFoo(t *testing.T)")
}

func TestModelMakeAsksForExistingModel(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo")
	e.prompts(console.NewFakePrompter().
		ExpectConfirmation("Do you want to generate additional components for the model?", true).
		ExpectMultiChoice("Would you like any of the following?", []string{}))
	e.ok("make:model", "Foo")
}

func TestModelMakeAsksForComponents(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectQuestion("What should the model be named?", "Foo").
		ExpectMultiChoice("Would you like any of the following?", []string{"seed", "policy"}))
	e.ok("make:model")
	e.has("database/seeders/foo_seeder.go")
	e.has("app/policies/foo_policy.go")
	e.missing("database/factories/foo_factory.go")
}

func TestModelMakeExistsWithoutInteraction(t *testing.T) {
	e := newEnv(t)
	e.ok("make:model", "Foo")
	out, code := e.run("make:model", "Foo")
	if code != 0 || !strings.Contains(out, "Model already exists.") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

// --- NotificationMakeCommandTest -------------------------------------------------

func TestNotificationMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:notification", "FooNotification")
	e.has("app/notifications/foo_notification.go", "package notifications", "type FooNotification struct{}",
		"Via(ctx context.Context, notifiable any) []string", "ToMail(ctx context.Context, notifiable any) (notify.MailContent, error)")
	e.missing("tests/feature/notifications/foo_notification_test.go")
}

func TestNotificationMakeMarkdown(t *testing.T) {
	e := newEnv(t)
	e.ok("make:notification", "FooNotification", "--markdown=foo-notification")
	e.has("app/notifications/foo_notification.go", `.Template("foo-notification")`)
	e.has("resources/views/foo-notification.katana.html", "<x-mail::message>")
}

func TestNotificationMakeMarkdownWithoutValue(t *testing.T) {
	e := newEnv(t)
	e.ok("make:notification", "FooNotification", "--markdown")
	e.has("app/notifications/foo_notification.go", `.Template("mail.foo-notification")`)
	e.has("resources/views/mail/foo-notification.katana.html")
}

func TestNotificationMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:notification", "FooNotification", "--test")
	e.has("tests/feature/notifications/foo_notification_test.go", "func TestFooNotification(t *testing.T)")
}

func TestNotificationMakeNoInitialInput(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectQuestion("What should the notification be named?", "FooNotification").
		ExpectConfirmation("Would you like to create a markdown view?", false))
	e.ok("make:notification")
	e.has("app/notifications/foo_notification.go")
	e.missing("resources/views/foo-notification.katana.html")
}

func TestNotificationMakeMarkdownNoInitialInput(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectQuestion("What should the notification be named?", "FooNotification").
		ExpectConfirmation("Would you like to create a markdown view?", true).
		ExpectQuestion("What should the markdown view be named?", "foo-notification"))
	e.ok("make:notification")
	e.has("app/notifications/foo_notification.go", `.Template("foo-notification")`)
	e.has("resources/views/foo-notification.katana.html")
}

// --- ObserverMakeCommandTest -----------------------------------------------------

func TestObserverMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:observer", "FooObserver")
	e.has("app/models/foo_observer.go", "package models", "type FooObserver struct{}")
}

func TestObserverMakeModel(t *testing.T) {
	e := newEnv(t)
	e.ok("make:observer", "FooObserver", "--model=Foo")
	e.has("app/models/foo_observer.go", "func (FooObserver) Created(ctx context.Context, foo *Foo) error",
		"ForceDeleted(ctx context.Context, foo *Foo) error")
}

// --- PolicyMakeCommandTest -------------------------------------------------------

func TestPolicyMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:policy", "FooPolicy")
	e.has("app/policies/foo_policy.go", "package policies", "type FooPolicy struct{}")
	e.lacks("app/policies/foo_policy.go", "ViewAny")
}

func TestPolicyMakeModel(t *testing.T) {
	e := newEnv(t)
	e.write("app/models/user.go", "package models\n\ntype User struct{}\n")
	e.ok("make:policy", "FooPolicy", "--model=Post")
	e.has("app/policies/foo_policy.go", `models "example.com/shop/app/models"`,
		"ViewAny(ctx context.Context, user *models.User) bool",
		"View(ctx context.Context, user *models.User, post *models.Post) bool",
		"ForceDelete(ctx context.Context, user *models.User, post *models.Post) bool")
}

// Source: PolicyMakeCommand::userProviderModel: --guard picks the user
// model of the guard's provider in the "auth" configuration.
func TestPolicyMakeGuard(t *testing.T) {
	const authConfig = `package config

import "github.com/samehelhawary/golara-framework/config"

func Configure(r *config.Repository) error {
	return r.Set("auth", map[string]any{
		"defaults": map[string]any{"guard": "web", "passwords": "users"},
		"guards": map[string]any{
			"web":   map[string]any{"driver": "session", "provider": "users"},
			"admin": map[string]any{"driver": "session", "provider": "admins"},
			"ghost": map[string]any{"driver": "session", "provider": "ghosts"},
		},
		"providers": map[string]any{
			"users":  map[string]any{"driver": "strata", "model": "User"},
			"admins": map[string]any{"driver": "strata", "model": "Admin"},
			"ghosts": map[string]any{"driver": "strata", "model": "Ghost"},
		},
	})
}
`
	e := newEnv(t)
	e.write("app/models/user.go", "package models\n\ntype User struct{}\n")
	e.write("app/models/admin.go", "package models\n\ntype Admin struct{}\n")
	e.write("config/config.go", authConfig)

	e.ok("make:policy", "AdminPostPolicy", "--model=Post", "--guard=admin")
	e.has("app/policies/admin_post_policy.go",
		"ViewAny(ctx context.Context, user *models.Admin) bool",
		"Update(ctx context.Context, user *models.Admin, post *models.Post) bool")

	// The default guard and one given by name resolve the same way.
	e.ok("make:policy", "WebPostPolicy", "--model=Post", "--guard=web")
	e.has("app/policies/web_post_policy.go", "ViewAny(ctx context.Context, user *models.User) bool")
	e.ok("make:policy", "PostPolicy", "--model=Post")
	e.has("app/policies/post_policy.go", "ViewAny(ctx context.Context, user *models.User) bool")

	// A guard that is not in the configuration is refused, with the
	// source framework's message.
	out, code := e.run("make:policy", "NopePolicy", "--model=Post", "--guard=nope")
	if code == 0 || !strings.Contains(out, `The [nope] guard is not defined in your "auth" configuration file.`) {
		t.Errorf("unknown guard: code %d\n%s", code, out)
	}
	e.missing("app/policies/nope_policy.go")

	// A guard whose model is not a type of the models package cannot be
	// named in the policy: it takes any user, with a warning.
	out = e.ok("make:policy", "GhostPolicy", "--model=Post", "--guard=ghost")
	if !strings.Contains(out, "The user model [Ghost] of the [ghost] guard") {
		t.Errorf("guard without a model type:\n%s", out)
	}
	e.has("app/policies/ghost_policy.go", "ViewAny(ctx context.Context, user any) bool")

	// A guard set with a dotted key is read too.
	e.write("config/extra.go", `package config

import "github.com/samehelhawary/golara-framework/config"

func more(r *config.Repository) error {
	if err := r.Set("auth.guards.staff", map[string]any{"driver": "token", "provider": "staff"}); err != nil {
		return err
	}
	return r.Set("auth.providers.staff.model", "Admin")
}
`)
	e.ok("make:policy", "StaffPolicy", "--model=Post", "--guard=staff")
	e.has("app/policies/staff_policy.go", "ViewAny(ctx context.Context, user *models.Admin) bool")
}

// Without an auth section in config/, the framework's default
// configuration applies: the "web" guard and the User model.
func TestPolicyMakeGuardDefaultConfiguration(t *testing.T) {
	e := newEnv(t)
	e.write("app/models/user.go", "package models\n\ntype User struct{}\n")
	e.ok("make:policy", "PostPolicy", "--model=Post", "--guard=web")
	e.has("app/policies/post_policy.go", "ViewAny(ctx context.Context, user *models.User) bool")
	if out, code := e.run("make:policy", "ApiPolicy", "--model=Post", "--guard=api"); code == 0 {
		t.Errorf("an undefined guard was accepted:\n%s", out)
	}
}

// --- ProviderMakeCommandTest -----------------------------------------------------

func TestProviderMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:provider", "FooServiceProvider")
	e.has("app/providers/foo_service_provider.go", "package providers", "Register(ctx context.Context, app *foundation.App) error",
		"Boot(ctx context.Context, app *foundation.App) error")
	// Without bootstrap/providers.go nothing else is written.
	if _, err := os.Stat(filepath.Join(e.base, "bootstrap")); err == nil {
		t.Error("make:provider created bootstrap/")
	}
}

// Source: ServiceProvider::addProviderToBootstrapFile through
// make:provider: the provider joins the sorted list, imported once.
func TestProviderMakeAddsToBootstrapFile(t *testing.T) {
	e := newEnv(t)
	e.write("bootstrap/providers.go", `package bootstrap

import (
	"github.com/samehelhawary/golara-framework/foundation"
)

// Providers lists the application's service providers.
func Providers() []foundation.Provider {
	return []foundation.Provider{}
}
`)
	e.ok("make:provider", "RouteServiceProvider")
	e.ok("make:provider", "AppServiceProvider")
	e.ok("make:provider", "Admin/PanelProvider")
	e.ok("make:provider", "AppServiceProvider", "--force")
	got := e.has("bootstrap/providers.go",
		`"example.com/shop/app/providers"`, `"example.com/shop/app/providers/admin"`,
		"// Providers lists the application's service providers.")
	want := "\t\tadmin.PanelProvider{},\n\t\tproviders.AppServiceProvider{},\n\t\tproviders.RouteServiceProvider{},\n\t}"
	if !strings.Contains(got, want) {
		t.Errorf("providers.go:\n%s", got)
	}
	if strings.Count(got, `"example.com/shop/app/providers"`) != 1 {
		t.Errorf("imported twice:\n%s", got)
	}

	file := filepath.Join(e.base, "bootstrap", "providers.go")
	if ok, err := scaffold.RemoveProviderFromBootstrapFile(file, "example.com/shop/app/providers", "RouteServiceProvider"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := e.has("bootstrap/providers.go", "providers.AppServiceProvider{}"); strings.Contains(got, "RouteServiceProvider") {
		t.Errorf("not removed:\n%s", got)
	}
	if ok, err := scaffold.AddProviderToBootstrapFile(filepath.Join(e.base, "missing.go"), "x", "Y"); ok || err != nil {
		t.Errorf("missing file = %v, %v", ok, err)
	}
	e.write("bootstrap/bad.go", "package bootstrap\n\nfunc Other() {}\n")
	if _, err := scaffold.AddProviderToBootstrapFile(filepath.Join(e.base, "bootstrap", "bad.go"), "x", "Y"); err == nil {
		t.Error("a file without Providers should fail")
	}
}

// --- RequestMakeCommandTest ------------------------------------------------------

func TestRequestMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:request", "FooRequest")
	e.has("app/http/requests/foo_request.go", "package requests", "func (r *FooRequest) Authorize(c *http.Ctx) error",
		"func (r *FooRequest) Rules() validation.Rules")
	// As in the source framework a new form request refuses every
	// request until Authorize is written; the file says so.
	e.has("app/http/requests/foo_request.go", "return validation.ErrUnauthorized",
		"refuses every request", "return nil")
}

// --- ResourceMakeCommandTest -----------------------------------------------------

func TestResourceMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:resource", "FooResource")
	e.has("app/http/resources/foo_resource.go", "package resources", "FooResource")
}

func TestResourceMakeCollection(t *testing.T) {
	e := newEnv(t)
	e.ok("make:resource", "FooResourceCollection", "--collection")
	e.has("app/http/resources/foo_resource_collection.go", "FooResourceCollection")
}

// Source: ResourceMakeCommandTest::testItCanGenerateJsonApiResourceFile
func TestResourceMakeJSONAPI(t *testing.T) {
	e := newEnv(t)
	e.ok("make:resource", "FooResource", "--json-api")
	e.has("app/http/resources/foo_resource.go", "package resources",
		`"github.com/samehelhawary/golara-framework/http/resource"`, "var FooResource = resource.JSONAPI[any](nil)")
	e.lacks("app/http/resources/foo_resource.go", "net/http")
}

// --- RuleMakeCommandTest ---------------------------------------------------------

func TestRuleMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:rule", "Foo")
	e.has("app/rules/foo.go", "package rules", "func (Foo) Validate(v *validation.Value) error")
	e.lacks("app/rules/foo.go", "Implicit")
}

func TestRuleMakeImplicit(t *testing.T) {
	e := newEnv(t)
	e.ok("make:rule", "Foo", "--implicit")
	e.has("app/rules/foo.go", "func (Foo) Implicit() bool { return true }")
}

// --- SeederMakeCommandTest -------------------------------------------------------

func TestSeederMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:seeder", "FooSeeder")
	e.has("database/seeders/foo_seeder.go", "package seeders", `seed.Register("FooSeeder", FooSeeder{})`,
		"func (FooSeeder) Run(ctx context.Context) error")
}

// --- TestMakeCommandTest ---------------------------------------------------------

func TestTestMakeFeature(t *testing.T) {
	e := newEnv(t)
	e.ok("make:test", "FooTest")
	e.has("tests/feature/foo_test.go", "package feature", `"example.com/shop/bootstrap"`,
		"func TestFoo(t *testing.T)", "gtest.NewApp(t, bootstrap.App)")
}

func TestTestMakeUnit(t *testing.T) {
	e := newEnv(t)
	e.ok("make:test", "FooTest", "--unit")
	e.has("tests/unit/foo_test.go", "package unit", "func TestFoo(t *testing.T)")
	e.lacks("tests/unit/foo_test.go", "bootstrap")
}

// --pest asks for the same Go test: Go has one test runner.
func TestTestMakeFeaturePest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:test", "FooTest", "--pest")
	e.has("tests/feature/foo_test.go", "func TestFoo(t *testing.T)", `app.Get("/").AssertStatus(200)`)
}

func TestTestMakeUnitPest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:test", "FooTest", "--unit", "--pest")
	e.has("tests/unit/foo_test.go", "func TestFoo(t *testing.T)")
}

func TestTestMakeNestedWithoutSuffix(t *testing.T) {
	e := newEnv(t)
	e.ok("make:test", "Api/Orders")
	e.has("tests/feature/api/orders_test.go", "package api", "func TestOrders(t *testing.T)")
}

// --- TraitMakeCommandTest --------------------------------------------------------

func TestTraitMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:trait", "FooTrait")
	e.has("app/foo_trait.go", "package app", "type FooTrait struct{}")
}

func TestTraitMakeInTraits(t *testing.T) {
	e := newEnv(t)
	e.mkdir("app/traits")
	e.ok("make:trait", "FooTrait")
	e.has("app/traits/foo_trait.go", "package traits")
}

func TestTraitMakeInConcerns(t *testing.T) {
	e := newEnv(t)
	e.mkdir("app/concerns")
	e.ok("make:embed", "FooTrait")
	e.has("app/concerns/foo_trait.go", "package concerns")
}

// --- ViewMakeCommandTest ---------------------------------------------------------

func TestViewMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:view", "foo")
	e.has("resources/views/foo.katana.html")
	e.missing("tests/feature/view/foo_test.go")
}

func TestViewMakeWithTest(t *testing.T) {
	e := newEnv(t)
	e.ok("make:view", "foo", "--test")
	e.has("resources/views/foo.katana.html")
	e.has("tests/feature/view/foo_test.go", "package view", "func TestFoo(t *testing.T)", `"foo"`)
}

func TestViewMakeNested(t *testing.T) {
	e := newEnv(t)
	e.ok("make:view", "admin.users.index", "--test")
	e.has("resources/views/admin/users/index.katana.html")
	e.has("tests/feature/view/admin/users/index_test.go", "package users", `"admin.users.index"`)
}

// --- Beyond the source's tests ---------------------------------------------------

func TestScopeMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:scope", "Active")
	e.has("app/models/scopes/active.go", "package scopes", "func Active[T any](q *strata.Q[T])")
}

func TestConfigMake(t *testing.T) {
	e := newEnv(t)
	e.ok("make:config", "payments")
	e.has("config/payments.go", "package config", "func Payments(r *golaraconfig.Repository) error", `"payments`)
	e.ok("config:make", "mail-queues")
	e.has("config/mail_queues.go", "func MailQueues(")
}

func TestNameValidation(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ name, want string }{
		{"func", `The name "func" is reserved by Go.`},
		{"1Foo", `The name "1Foo" is not a valid Go type name.`},
		{"Foo-Bar", `The name "Foo-Bar" is not a valid Go type name.`},
	} {
		out, code := e.run("make:class", c.name)
		if code == 0 || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d:\n%s", c.name, code, out)
		}
	}
}

func TestNestedNames(t *testing.T) {
	e := newEnv(t)
	e.ok("make:event", `Admin\UserCreated`)
	e.has("app/events/admin/user_created.go", "package admin", "type UserCreated struct{}")
	e.ok("make:job", "Billing/Charge")
	e.has("app/jobs/billing/charge.go", `queue.Register[Charge]("billing.Charge")`)
}

func TestExistingPackageNameIsKept(t *testing.T) {
	e := newEnv(t)
	e.write("app/http/middleware/other.go", "package mw\n")
	e.ok("make:middleware", "Foo")
	e.has("app/http/middleware/foo.go", "package mw")
}

func TestAlreadyExistsAndForce(t *testing.T) {
	e := newEnv(t)
	e.ok("make:rule", "Foo")
	out, code := e.run("make:rule", "Foo")
	if code != 0 || !strings.Contains(out, "Rule already exists.") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	e.ok("make:rule", "Foo", "--implicit", "--force")
	e.has("app/rules/foo.go", "Implicit()")
}

func TestCustomStub(t *testing.T) {
	e := newEnv(t)
	e.write("stubs/rule.go.stub", "package {{ package }}\n\n// custom\ntype {{ class }} struct{}\n")
	e.ok("make:rule", "Foo")
	e.has("app/rules/foo.go", "// custom", "type Foo struct{}")
}

func TestStubPublish(t *testing.T) {
	e := newEnv(t)
	out := e.ok("stub:publish")
	if !strings.Contains(out, "Stubs published successfully.") {
		t.Errorf("output:\n%s", out)
	}
	e.has("stubs/controller.go.stub", "{{ class }}")
	e.has("stubs/migration.create.stub")
	if n := len(e.glob("stubs/*")); n != len(scaffold.Stubs()) {
		t.Errorf("published %d stubs, want %d", n, len(scaffold.Stubs()))
	}

	// Existing files are kept unless --force.
	e.write("stubs/rule.go.stub", "custom")
	e.ok("stub:publish")
	e.has("stubs/rule.go.stub", "custom")
	e.ok("stub:publish", "--force")
	e.lacks("stubs/rule.go.stub", "custom")
}

func TestStubPublishExisting(t *testing.T) {
	e := newEnv(t)
	e.write("stubs/rule.go.stub", "custom")
	e.ok("stub:publish", "--existing")
	e.lacks("stubs/rule.go.stub", "custom")
	if got := e.glob("stubs/*"); len(got) != 1 {
		t.Errorf("--existing published new stubs: %v", got)
	}
}

func TestMissingNameQuestions(t *testing.T) {
	e := newEnv(t).prompts(console.NewFakePrompter().
		ExpectQuestion("What should the rule be named?", "Foo"))
	e.ok("make:rule")
	e.has("app/rules/foo.go")
}

// The stubs become application code: they say "the source framework" and
// do not name it or its components.
func TestStubsDoNotNameTheSourceFramework(t *testing.T) {
	re := regexp.MustCompile(`(?i)laravel|eloquent|blade|artisan|breeze|illuminate`)
	for name, b := range scaffold.Stubs() {
		for i, line := range strings.Split(string(b), "\n") {
			if m := re.FindString(line); m != "" {
				t.Errorf("%s:%d names %q: %s", name, i+1, m, strings.TrimSpace(line))
			}
		}
	}
	for name, stub := range scaffold.TableStubs() {
		if m := re.FindString(stub); m != "" {
			t.Errorf("the %s stub names %q", name, m)
		}
	}
}
