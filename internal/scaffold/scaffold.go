package scaffold

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/str"
)

//go:embed stubs/*.stub
var stubFS embed.FS

// Target is the application the generators write into.
type Target struct {
	// Base is the application root: go.mod, app/, stubs/ and tests/ are
	// under it.
	Base string
	// Database is the database directory; "" is Base/database.
	Database string
	// Resources is the resources directory; "" is Base/resources.
	Resources string
	// Now dates new migrations; nil is the current time in UTC.
	Now func() time.Time
}

// Path returns a path under the base directory.
func (t Target) Path(parts ...string) string {
	return filepath.Join(append([]string{t.Base}, parts...)...)
}

// DatabasePath returns a path under the database directory.
func (t Target) DatabasePath(parts ...string) string {
	dir := t.Database
	if dir == "" {
		dir = t.Path("database")
	}
	return filepath.Join(append([]string{dir}, parts...)...)
}

// ResourcePath returns a path under the resources directory.
func (t Target) ResourcePath(parts ...string) string {
	dir := t.Resources
	if dir == "" {
		dir = t.Path("resources")
	}
	return filepath.Join(append([]string{dir}, parts...)...)
}

// ModulePath returns the module path in the application's go.mod, or
// "app" when there is none.
func (t Target) ModulePath() string {
	b, err := os.ReadFile(t.Path("go.mod"))
	if err != nil {
		return "app"
	}
	for line := range strings.Lines(string(b)) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return "app"
}

// importPath returns the import path of a directory under the base path.
func (t Target) importPath(dir string) string {
	rel, err := filepath.Rel(t.Base, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return t.ModulePath()
	}
	return path.Join(t.ModulePath(), filepath.ToSlash(rel))
}

// Commands returns every make:* generator and stub:publish. target is
// called on each run, so the application paths may be set after the
// commands are registered.
func Commands(target func() Target) []console.Command {
	b := base{target: target}
	var cmds []console.Command
	for _, g := range simpleCommands(b) {
		cmds = append(cmds, g)
	}
	return append(cmds,
		componentCommand(b), configCommand(b), controllerCommand(b), factoryCommand(b),
		mailCommand(b), migrationCommand(b), modelCommand(b), notificationCommand(b),
		observerCommand(b), policyCommand(b), resourceCommand(b), seederCommand(b),
		testCommand(b), viewCommand(b), stubPublishCommand(b),
	)
}

// base is embedded by every command.
type base struct{ target func() Target }

// --- names ------------------------------------------------------------------

var goIdentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// goKeywords are the names the generators refuse, the source framework's
// reserved PHP names.
var goKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true, "default": true,
	"defer": true, "else": true, "fallthrough": true, "for": true, "func": true, "go": true, "goto": true,
	"if": true, "import": true, "interface": true, "map": true, "package": true, "range": true,
	"return": true, "select": true, "struct": true, "switch": true, "type": true, "var": true,
}

// name is a parsed type name: Admin/UserController is the class
// UserController in the sub-directory admin.
type name struct {
	Class string
	Dirs  []string // package directories, lower case
}

// trimName removes surrounding space and a .go or .php extension.
func trimName(raw string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(raw), ".go"), ".php")
}

// parseName checks a type name the way the source framework's generators
// do. With nested, "/" or "\" separate sub-directories.
func parseName(raw string, nested bool) (name, error) {
	n := trimName(raw)
	if goKeywords[n] {
		return name{}, console.Fail(`The name "%s" is reserved by Go.`, n)
	}
	segs := []string{n}
	if nested {
		segs = strings.FieldsFunc(strings.ReplaceAll(n, `\`, "/"), func(r rune) bool { return r == '/' })
	}
	if len(segs) == 0 {
		return name{}, console.Fail(`The name "%s" is not a valid Go type name.`, n)
	}
	for _, s := range segs {
		if !goIdentRe.MatchString(s) {
			return name{}, console.Fail(`The name "%s" is not a valid Go type name.`, n)
		}
	}
	class := segs[len(segs)-1]
	if goKeywords[class] {
		return name{}, console.Fail(`The name "%s" is reserved by Go.`, class)
	}
	out := name{Class: class}
	for _, s := range segs[:len(segs)-1] {
		out.Dirs = append(out.Dirs, packageDir(s))
	}
	return out, nil
}

// packageDir turns a name segment into a package directory name.
func packageDir(seg string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(seg) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "pkg"
	}
	return b.String()
}

// fileName is the Go file a type is written to.
func fileName(class string) string { return str.Snake(class) + ".go" }

// variable is the variable name of a model, avoiding Go keywords.
func variable(model string) string {
	v := str.Camel(model)
	if goKeywords[v] || v == "" {
		return "m"
	}
	return v
}

// packageName returns the package of the Go files in dir, or one made from
// the directory's name.
func packageName(dir string) string {
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			n := e.Name()
			if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || strings.HasPrefix(n, "zz_") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, n), nil, parser.PackageClauseOnly)
			if err == nil {
				return f.Name.Name
			}
		}
	}
	p := packageDir(filepath.Base(dir))
	if goKeywords[p] || (p[0] >= '0' && p[0] <= '9') {
		return "pkg" + p
	}
	return p
}

// typeExists reports whether a Go file in dir declares the type.
func typeExists(dir, typ string) bool {
	re := regexp.MustCompile(`(?m)^type\s+` + regexp.QuoteMeta(typ) + `\b`)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && re.Match(b) {
			return true
		}
	}
	return false
}

// --- stubs ------------------------------------------------------------------

// stub returns the stub file: stubs/<file> in the application when it
// exists, else the built-in one.
func (t Target) stub(file string) string {
	if b, err := os.ReadFile(t.Path("stubs", file)); err == nil {
		return string(b)
	}
	b, err := stubFS.ReadFile("stubs/" + file)
	if err != nil {
		panic(fmt.Sprintf("scaffold: no stub %s", file)) // a programming error
	}
	return string(b)
}

// populate replaces the {{ key }} (and {{key}}) placeholders.
func populate(stub string, repl map[string]string) string {
	keys := make([]string, 0, len(repl))
	for k := range repl {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	pairs := make([]string, 0, 4*len(keys))
	for _, k := range keys {
		pairs = append(pairs, "{{ "+k+" }}", repl[k], "{{"+k+"}}", repl[k])
	}
	return strings.NewReplacer(pairs...).Replace(stub)
}

// tidyGo removes the blank lines empty import placeholders leave in import
// blocks, drops an empty import block and formats the source. Source that
// does not parse (a broken custom stub) is returned as it is.
func tidyGo(src string) string {
	var out strings.Builder
	rest := src
	for {
		i := strings.Index(rest, "import (")
		if i < 0 {
			out.WriteString(rest)
			break
		}
		j := strings.Index(rest[i:], "\n)")
		if j < 0 {
			out.WriteString(rest)
			break
		}
		block := rest[i+len("import (") : i+j+1]
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		var kept []string
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				if len(kept) > 0 && kept[len(kept)-1] != "" {
					kept = append(kept, "")
				}
				continue
			}
			kept = append(kept, l)
		}
		for len(kept) > 0 && kept[len(kept)-1] == "" {
			kept = kept[:len(kept)-1]
		}
		out.WriteString(rest[:i])
		if len(kept) > 0 {
			out.WriteString("import (\n" + strings.Join(kept, "\n") + "\n)")
			rest = rest[i+j+2:]
		} else {
			rest = strings.TrimLeft(rest[i+j+2:], "\n")
			// Leave one blank line after the package clause.
			s := strings.TrimRight(out.String(), "\n")
			out.Reset()
			out.WriteString(s + "\n\n")
		}
	}
	b, err := format.Source([]byte(out.String()))
	if err != nil {
		return src
	}
	return string(b)
}

// --- writing ----------------------------------------------------------------

// run is one generator run.
type run struct {
	ctx context.Context
	t   Target
	io  *console.IO
}

func (b base) run(ctx context.Context, io *console.IO) *run {
	return &run{ctx: ctx, t: b.target(), io: io}
}

// exists reports whether path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// put writes a generated file. Go files are tidied and formatted. Without
// force an existing file is kept: put prints "<typ> already exists." and
// returns errExists.
func (r *run) put(typ, file, content string, force bool) error {
	if !force && exists(file) {
		r.io.Components().Error(typ + " already exists.")
		return errExists
	}
	if strings.HasSuffix(file, ".go") {
		content = tidyGo(content)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil { //nolint:gosec // generated source is meant to be readable
		return err
	}
	r.io.Components().Info(fmt.Sprintf("%s [%s] created successfully.", typ, file))
	return nil
}

// errExists is returned when a file exists. The command has printed the
// error and, as in the source framework (whose generators return false),
// exits with code 0.
var errExists = errors.New("scaffold: the file already exists")

// call runs another generator.
func (r *run) call(name string, args ...string) error {
	// As in the source framework, a generator called by another one that
	// fails (its type already exists) is reported by its own output and
	// does not stop the caller.
	_, err := r.io.Call(r.ctx, name, args...)
	return err
}

// makeTest creates the feature test of a generated file (the source
// framework's CreatesMatchingTest), when --test is given. file is under
// root; the test is named after its path below root.
func (r *run) makeTest(root, file string, force bool) error {
	if !r.io.OptionBool("test") && !r.io.OptionBool("pest") && !r.io.OptionBool("phpunit") {
		return nil
	}
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(strings.TrimSuffix(rel, ".go"))
	dir, base := path.Split(rel)
	n := dir + str.Studly(base) + "Test"
	args := []string{n}
	if force {
		args = append(args, "--force")
	}
	return r.call("make:test", args...)
}

// testOptions are the options of the generators that create a matching
// test.
const testOptions = `
		{--test : Generate an accompanying Go test for the file}
		{--pest : Generate an accompanying Go test for the file (Go has one test runner)}
		{--phpunit : Generate an accompanying Go test for the file (Go has one test runner)}`

// question is the missing-name question of a generator.
func question(typ string) map[string]string {
	return map[string]string{"name": "What should the " + strings.ToLower(typ) + " be named?"}
}

// firstExisting returns the first of the app directories that exists, or
// def.
func (t Target) firstExisting(def string, dirs ...string) string {
	for _, d := range dirs {
		if info, err := os.Stat(t.Path(d)); err == nil && info.IsDir() {
			return d
		}
	}
	return def
}
