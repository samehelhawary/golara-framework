package scaffold

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/str"
)

// fw is the framework's module path, for imports in generated code.
const fw = "github.com/samehelhawary/golara-framework"

// class describes a generator that writes one type from a stub.
type class struct {
	signature   string
	description string
	typ         string
	aliases     []string
	// dir is the default directory, relative to the base path, with "/".
	dir func(t Target) string
	// stub picks the stub file.
	stub func(r *run) string
	// extra adds placeholders.
	extra func(r *run, n name, dir string) (map[string]string, error)
	// test is set for generators that create a matching test.
	test bool
	// after runs once the file is written.
	after func(r *run, n name, dir string) error
}

func fixed(dir string) func(Target) string { return func(Target) string { return dir } }

func stubFile(file string) func(*run) string { return func(*run) string { return file } }

// newClass returns the command for a class generator.
func newClass(b base, c class) *gen {
	g := &gen{base: b, signature: c.signature, description: c.description, typ: c.typ, aliases: c.aliases}
	g.handle = func(r *run) error {
		_, err := c.write(r)
		return err
	}
	return g
}

// write generates the type and, with --test, its test. It returns the
// file written.
func (c class) write(r *run) (string, error) {
	n, err := parseName(r.io.Argument("name"), true)
	if err != nil {
		return "", err
	}
	dir := r.t.Path(append(strings.Split(c.dir(r.t), "/"), n.Dirs...)...)
	file := filepath.Join(dir, fileName(n.Class))
	repl := map[string]string{
		"package":   packageName(dir),
		"class":     n.Class,
		"module":    r.t.ModulePath(),
		"namespace": r.t.importPath(dir),
	}
	if c.extra != nil {
		more, err := c.extra(r, n, dir)
		if err != nil {
			return "", err
		}
		for k, v := range more {
			repl[k] = v
		}
	}
	force := r.io.OptionBool("force")
	if err := r.put(c.typ, file, populate(r.t.stub(c.stub(r)), repl), force); err != nil {
		return "", err
	}
	if c.after != nil {
		if err := c.after(r, n, dir); err != nil {
			return file, err
		}
	}
	if c.test {
		return file, r.makeTest(r.t.Path("app"), file, force)
	}
	return file, nil
}

func simpleCommands(b base) []*gen {
	return []*gen{
		newClass(b, class{
			signature: `make:cast
				{name : The name of the cast}
				{--f|force : Create the class even if the cast already exists}
				{--inbound : Generate an inbound cast class}`,
			description: "Create a new custom Strata cast class",
			typ:         "Cast",
			dir:         fixed("app/casts"),
			stub: func(r *run) string {
				if r.io.OptionBool("inbound") {
					return "cast.inbound.go.stub"
				}
				return "cast.go.stub"
			},
		}),
		newClass(b, class{
			signature: `make:channel
				{name : The name of the channel}
				{--f|force : Create the class even if the channel already exists}`,
			description: "Create a new channel class",
			typ:         "Channel",
			dir:         fixed("app/broadcasting"),
			stub:        stubFile("channel.go.stub"),
		}),
		newClass(b, class{
			signature: `make:class
				{name : The name of the class}
				{--i|invokable : Generate a single method, invokable class}
				{--f|force : Create the class even if the class already exists}`,
			description: "Create a new class",
			typ:         "Class",
			dir:         fixed("app"),
			stub: func(r *run) string {
				if r.io.OptionBool("invokable") {
					return "class.invokable.go.stub"
				}
				return "class.go.stub"
			},
		}),
		newClass(b, class{
			signature: `make:command
				{name : The name of the command}
				{--f|force : Create the class even if the console command already exists}
				{--command= : The terminal command that will be used to invoke the class}`,
			description: "Create a new Golara command",
			typ:         "Console command",
			dir:         fixed("app/console/commands"),
			stub:        stubFile("console.go.stub"),
			extra: func(r *run, n name, _ string) (map[string]string, error) {
				cmd := r.io.Option("command")
				if cmd == "" {
					cmd = "app:" + str.Kebab(n.Class)
				}
				return map[string]string{"command": cmd}, nil
			},
		}),
		newClass(b, class{
			signature: `make:enum
				{name : The name of the enum}
				{--s|string : Generate a string backed enum.}
				{--i|int : Generate an integer backed enum.}
				{--f|force : Create the enum even if the enum already exists}`,
			description: "Create a new enum",
			typ:         "Enum",
			dir:         func(t Target) string { return t.firstExisting("app", "app/enums", "app/enumerations") },
			stub: func(r *run) string {
				if r.io.OptionBool("string") || r.io.OptionBool("int") {
					return "enum.backed.go.stub"
				}
				return "enum.go.stub"
			},
			extra: func(r *run, _ name, _ string) (map[string]string, error) {
				typ := "string"
				if r.io.OptionBool("int") {
					typ = "int"
				}
				return map[string]string{"type": typ}, nil
			},
		}),
		newClass(b, class{
			signature: `make:event
				{name : The name of the event}
				{--f|force : Create the class even if the event already exists}
				{--broadcast : Generate an event that is broadcast (with a BroadcastOn method)}`,
			description: "Create a new event class",
			typ:         "Event",
			dir:         fixed("app/events"),
			// A BroadcastOn method is what makes an event broadcast, so
			// only --broadcast writes one (the source framework's stub
			// always has it, where it does nothing without the
			// ShouldBroadcast interface).
			stub: func(r *run) string {
				if r.io.OptionBool("broadcast") {
					return "event.broadcast.go.stub"
				}
				return "event.go.stub"
			},
		}),
		newClass(b, class{
			signature: `make:exception
				{name : The name of the exception}
				{--f|force : Create the class even if the exception already exists}
				{--render : Create the exception with an empty render method}
				{--report : Create the exception with an empty report method}`,
			description: "Create a new custom exception class",
			typ:         "Exception",
			dir:         fixed("app/exceptions"),
			stub: func(r *run) string {
				render, report := r.io.OptionBool("render"), r.io.OptionBool("report")
				switch {
				case render && report:
					return "exception-render-report.go.stub"
				case render:
					return "exception-render.go.stub"
				case report:
					return "exception-report.go.stub"
				}
				return "exception.go.stub"
			},
		}),
		newClass(b, class{
			signature: `make:interface
				{name : The name of the interface}
				{--f|force : Create the interface even if the interface already exists}`,
			description: "Create a new interface",
			typ:         "Interface",
			dir:         func(t Target) string { return t.firstExisting("app", "app/contracts", "app/interfaces") },
			stub:        stubFile("interface.go.stub"),
		}),
		newClass(b, class{
			signature: `make:job
				{name : The name of the job}
				{--f|force : Create the class even if the job already exists}
				{--sync : Indicates that the job should be synchronous}
				{--batched : Indicates that the job should be batchable}` + testOptions,
			description: "Create a new job class",
			typ:         "Job",
			dir:         fixed("app/jobs"),
			test:        true,
			stub: func(r *run) string {
				switch {
				case r.io.OptionBool("sync"):
					return "job.go.stub"
				case r.io.OptionBool("batched"):
					return "job.batched.queued.go.stub"
				}
				return "job.queued.go.stub"
			},
			extra: func(_ *run, n name, dir string) (map[string]string, error) {
				return map[string]string{"jobName": packageName(dir) + "." + n.Class}, nil
			},
		}),
		newClass(b, class{
			signature: `make:workflow
				{name : The name of the workflow}
				{--f|force : Create the class even if the workflow already exists}` + testOptions,
			description: "Create a new durable workflow class",
			typ:         "Workflow",
			dir:         fixed("app/workflows"),
			test:        true,
			stub:        stubFile("workflow.go.stub"),
			extra: func(_ *run, n name, dir string) (map[string]string, error) {
				return map[string]string{"workflowName": packageName(dir) + "." + n.Class}, nil
			},
		}),
		newClass(b, class{
			signature: `make:job-middleware
				{name : The name of the job middleware}
				{--f|force : Create the class even if the job middleware already exists}` + testOptions,
			description: "Create a new job middleware class",
			typ:         "Middleware",
			dir:         fixed("app/jobs/middleware"),
			test:        true,
			stub:        stubFile("job.middleware.go.stub"),
		}),
		newClass(b, class{
			signature: `make:listener
				{name : The name of the listener}
				{--e|event= : The event class being listened for}
				{--f|force : Create the class even if the listener already exists}
				{--queued : Indicates the event listener should be queued}` + testOptions,
			description: "Create a new event listener class",
			typ:         "Listener",
			dir:         fixed("app/listeners"),
			test:        true,
			stub: func(r *run) string {
				file := "listener"
				if r.io.Option("event") != "" {
					file += ".typed"
				}
				if r.io.OptionBool("queued") {
					file += ".queued"
				}
				return file + ".go.stub"
			},
			extra: func(r *run, _ name, _ string) (map[string]string, error) {
				ev := r.io.Option("event")
				if ev == "" {
					return nil, nil
				}
				imp, typ, err := r.eventType(ev)
				if err != nil {
					return nil, err
				}
				return map[string]string{"eventImport": imp, "eventType": typ}, nil
			},
		}),
		newClass(b, class{
			signature: `make:middleware
				{name : The name of the middleware}
				{--f|force : Create the class even if the middleware already exists}` + testOptions,
			description: "Create a new HTTP middleware",
			typ:         "Middleware",
			dir:         fixed("app/http/middleware"),
			test:        true,
			stub:        stubFile("middleware.go.stub"),
		}),
		newClass(b, class{
			signature: `make:provider
				{name : The name of the provider}
				{--f|force : Create the class even if the provider already exists}`,
			description: "Create a new service provider class",
			typ:         "Provider",
			dir:         fixed("app/providers"),
			stub:        stubFile("provider.go.stub"),
			// As the source framework adds the provider to
			// bootstrap/providers.php.
			after: func(r *run, n name, dir string) error {
				_, err := AddProviderToBootstrapFile(r.t.Path(filepath.FromSlash(ProvidersFile)), r.t.importPath(dir), n.Class)
				return err
			},
		}),
		newClass(b, class{
			signature: `make:request
				{name : The name of the request}
				{--f|force : Create the class even if the request already exists}`,
			description: "Create a new form request class",
			typ:         "Request",
			dir:         fixed("app/http/requests"),
			stub:        stubFile("request.go.stub"),
		}),
		newClass(b, class{
			signature: `make:rule
				{name : The name of the rule}
				{--i|implicit : Generate an implicit rule}
				{--f|force : Create the class even if the rule already exists}`,
			description: "Create a new validation rule",
			typ:         "Rule",
			dir:         fixed("app/rules"),
			stub: func(r *run) string {
				if r.io.OptionBool("implicit") {
					return "rule.implicit.go.stub"
				}
				return "rule.go.stub"
			},
		}),
		newClass(b, class{
			signature: `make:scope
				{name : The name of the scope}
				{--f|force : Create the class even if the scope already exists}`,
			description: "Create a new Strata global scope",
			typ:         "Scope",
			dir:         fixed("app/models/scopes"),
			stub:        stubFile("scope.go.stub"),
			extra: func(_ *run, n name, _ string) (map[string]string, error) {
				return map[string]string{"name": str.Snake(n.Class)}, nil
			},
		}),
		newClass(b, class{
			signature: `make:trait
				{name : The name of the trait}
				{--f|force : Create the trait even if the trait already exists}`,
			description: "Create a new struct to embed (the source framework's traits)",
			typ:         "Trait",
			aliases:     []string{"make:embed"},
			dir:         func(t Target) string { return t.firstExisting("app", "app/concerns", "app/traits") },
			stub:        stubFile("trait.go.stub"),
		}),
	}
}

// eventType resolves --event: an event of the application (FooCreated, or
// Admin/FooCreated under app/events), a Go type with its import path
// (example.com/pkg.Type), or a source framework event class under its
// vendor namespace (its Auth\Events\Login is the framework's auth.Login).
// It returns the import line and the qualified type.
func (r *run) eventType(ev string) (string, string, error) {
	ev = strings.TrimSpace(ev)
	if rest, ok := strings.CutPrefix(strings.ReplaceAll(ev, `\`, "/"), "Illuminate/"); ok {
		parts := strings.Split(rest, "/")
		if len(parts) >= 2 {
			pkg := strings.ToLower(parts[0])
			return `"` + fw + "/" + pkg + `"`, pkg + "." + parts[len(parts)-1], nil
		}
	}
	if i := strings.LastIndex(ev, "."); i > 0 {
		imp, typ := ev[:i], ev[i+1:]
		if !goIdentRe.MatchString(typ) {
			return "", "", errInvalidEvent(ev)
		}
		return `"` + imp + `"`, path.Base(imp) + "." + typ, nil
	}
	n, err := parseName(ev, true)
	if err != nil {
		return "", "", err
	}
	dir := r.t.Path(append([]string{"app", "events"}, n.Dirs...)...)
	return `"` + r.t.importPath(dir) + `"`, packageName(dir) + "." + n.Class, nil
}

func errInvalidEvent(ev string) error {
	return console.Fail(`The event "%s" is not a valid Go type.`, ev)
}
