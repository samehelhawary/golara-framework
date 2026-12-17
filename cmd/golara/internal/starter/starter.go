// Package starter writes a new Golara application: the equivalent of the
// source framework's application skeleton, with the authentication
// scaffolding of its starter kit as an option.
//
// The skeleton is a tree of text/template files embedded from
// skeleton/. Every file is rendered with the delimiters [[ and ]] (Go and
// Katana code use {{ }}), and its name loses the .tmpl suffix. Files under
// skeleton/common go into every application, skeleton/web into
// applications with the web stack (views, sessions), skeleton/api into
// API-only applications and skeleton/auth into applications with
// authentication scaffolding. A path segment "_dot_" becomes ".", so the
// tree can hold dot files.
//
// After writing the files, New runs the generators the application
// needs to build (golara gen models and gen views) so the application
// compiles at once.
package starter

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
	gen "github.com/samehelhawary/golara-framework/internal/gen/strata"
	"github.com/samehelhawary/golara-framework/support/str"
)

//go:embed all:skeleton
var skeleton embed.FS

// FrameworkModule is the module path of the framework.
const FrameworkModule = "github.com/samehelhawary/golara-framework"

// Options configure New.
type Options struct {
	// Dir is the directory the application is written to.
	Dir string
	// Name is the application's name (APP_NAME); the directory's base
	// name when empty.
	Name string
	// Module is the module path; Name in kebab case when empty.
	Module string
	// API makes an API-only application: no views, sessions or CSRF.
	API bool
	// AuthStack adds the authentication scaffolding (login,
	// registration, password reset, email verification, password
	// confirmation and the profile pages) built with the named stack (see
	// Stacks); empty adds none.
	AuthStack string
	// Dark keeps the dark mode classes of a stack that has them.
	Dark bool
	// Framework is a local checkout of the framework that go.mod
	// replaces the module with; empty uses the published module.
	Framework string
	// Version is the framework version go.mod requires; "" or a
	// development version requires v0.0.0, which only resolves with
	// Framework.
	Version string
	// Force writes into a directory that is not empty.
	Force bool
	// Key is the APP_KEY to write; a new random key when empty.
	Key string
	// TestKey is the APP_KEY of .env.testing; a new random key when
	// empty. It is never Key: .env.testing is committed.
	TestKey string
	// Dock makes Summary show the commands of the Docker development
	// environment (golara dock), which the caller installed.
	Dock bool
	// NoAgents leaves out the files for coding agents: AGENTS.md,
	// CLAUDE.md and the skills in .agents/skills.
	NoAgents bool
	// Social adds sign-in with other services (GitHub, Google...) to the
	// authentication stack: the contrib/social module, a controller and
	// routes, the social_accounts table, and buttons on the login and
	// register pages. It needs a stack with pages.
	Social bool
}

// ErrSocialStack is returned for social sign-in without a stack of
// pages: it signs users in to a session.
var ErrSocialStack = errors.New("starter: social sign-in needs an authentication stack with pages " +
	"(katana, react, vue, svelte or plain): it signs users in to a session")

// ErrAPIAuth is returned for an API-only application with a stack of
// pages, which needs sessions and views.
var ErrAPIAuth = errors.New("starter: this stack needs the web stack (sessions and views), and an API-only application " +
	"has none: use the api stack (--auth=api), or drop --api")

var modulePathRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~/-]*$`)

// data is what the templates see.
type data struct {
	Name      string // the application name
	Module    string // the module path
	Framework string // the framework module path
	Key       string // APP_KEY
	TestKey   string // the APP_KEY of .env.testing, which is committed
	API       bool
	Auth      bool
	Stack     string // the authentication stack, if any
	Dark      bool
	Node      bool // the stack has frontend assets that Vite builds
	Bridge    bool // the stack's pages are Golara Bridge components
	Web       bool // !API
	Social    bool // sign-in with other services (Options.Social)
}

// File is one file New wrote, relative to the application directory.
type File = string

// New writes the application and runs the generators. It returns the
// files written, sorted.
func New(o Options) ([]File, error) {
	var stack Stack
	if o.AuthStack != "" {
		var err error
		if stack, err = LookupStack(o.AuthStack); err != nil {
			return nil, err
		}
		if stack.API {
			o.API = true // the api stack makes an API-only application
		} else if o.API {
			return nil, ErrAPIAuth
		}
	}
	if o.Social && (stack.Name == "" || stack.API) {
		return nil, ErrSocialStack
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return nil, err
	}
	if o.Name == "" {
		o.Name = filepath.Base(dir)
	}
	if o.Module == "" {
		o.Module = str.Kebab(o.Name)
	}
	if !modulePathRe.MatchString(o.Module) || strings.Contains(o.Module, "//") {
		return nil, fmt.Errorf("starter: %q is not a valid module path; pass --module", o.Module)
	}
	if err := checkEmpty(dir, o.Force); err != nil {
		return nil, err
	}
	if o.Key == "" {
		if o.Key, err = NewKey(); err != nil {
			return nil, err
		}
	}
	// .env.testing is committed with the application, so it gets a key
	// of its own: the key of .env must stay private.
	if o.TestKey == "" || o.TestKey == o.Key {
		if o.TestKey, err = NewKey(); err != nil {
			return nil, err
		}
	}
	d := data{
		Name: o.Name, Module: o.Module, Framework: FrameworkModule, Key: o.Key, TestKey: o.TestKey,
		API: o.API, Auth: o.AuthStack != "", Stack: stack.Name, Dark: o.Dark && stack.Dark, Web: !o.API,
		Social: o.Social,
	}
	layers := []string{"common"}
	if o.API {
		layers = append(layers, "api")
	} else {
		layers = append(layers, "web")
	}
	files := map[string][]byte{}
	for _, layer := range layers {
		if err := render(layer, d, files); err != nil {
			return nil, err
		}
	}
	if stack.Name != "" {
		auth, err := renderStack(stack, d)
		if err != nil {
			return nil, err
		}
		maps.Copy(files, auth)
		if stack.Node {
			files[".gitignore"] = addLines(files[".gitignore"], nodeIgnores)
		}
		if stack.Bridge {
			files[".gitignore"] = addLines(files[".gitignore"], bridgeIgnores)
			for _, name := range []string{".env", ".env.example"} {
				files[name] = addEnvLines(files[name], bridgeEnv)
			}
		}
	}
	if !o.NoAgents {
		ad := d
		ad.Node, ad.Bridge = stack.Node, stack.Bridge
		agents, err := agentFiles(ad)
		if err != nil {
			return nil, err
		}
		maps.Copy(files, agents)
	}
	files["go.mod"] = goMod(o)
	if stack.API {
		files["go.mod"] = addTokensModule(files["go.mod"])
		for _, name := range []string{".env", ".env.example"} {
			files[name] = addEnv(files[name], frontendEnv)
		}
	}
	if d.Social {
		files["go.mod"] = addSocialModule(files["go.mod"])
		for _, name := range []string{".env", ".env.example"} {
			files[name] = addEnvLines(files[name], socialEnv)
		}
	}

	var written []File
	for _, name := range sortedKeys(files) {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, files[name], 0o644); err != nil { //nolint:gosec // application sources are meant to be readable
			return nil, err
		}
		written = append(written, name)
	}
	gened, err := Generate(dir)
	if err != nil {
		return nil, err
	}
	written = append(written, gened...)
	sort.Strings(written)
	return written, nil
}

// Generate runs the code generators of an application in dir: gen
// models over app/models and gen views over resources/views (when it
// exists). It returns the files written, relative to dir.
func Generate(dir string) ([]File, error) {
	var out []File
	models := filepath.Join(dir, "app", "models")
	if _, err := os.Stat(models); err == nil {
		names, err := gen.Generate(models, gen.Options{})
		if err != nil {
			return nil, fmt.Errorf("starter: gen models: %w", err)
		}
		if len(names) > 0 {
			out = append(out, "app/models/"+gen.DefaultOutput)
		}
	}
	views := filepath.Join(dir, "resources", "views")
	if _, err := os.Stat(views); err == nil {
		files, err := compiler.Generate(compiler.Options{Dir: views, LineDirectives: true})
		if err != nil {
			return nil, fmt.Errorf("starter: gen views: %w", err)
		}
		written, _, err := compiler.WriteFiles(views, files)
		if err != nil {
			return nil, fmt.Errorf("starter: gen views: %w", err)
		}
		for _, w := range written {
			rel, err := filepath.Rel(dir, w)
			if err != nil || strings.HasPrefix(rel, "..") {
				rel = path.Join("resources/views", filepath.Base(w))
			}
			out = append(out, filepath.ToSlash(rel))
		}
	}
	return out, nil
}

// NewKey returns a new APP_KEY: base64: and 32 random bytes, as
// key:generate writes.
func NewKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "base64:" + base64.StdEncoding.EncodeToString(b), nil
}

// checkEmpty refuses a directory that holds files, unless force.
func checkEmpty(dir string, force bool) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) > 0 && !force {
		return fmt.Errorf("starter: %s is not empty; use --force to write into it", dir)
	}
	return nil
}

// render renders the templates of one layer into files.
func render(layer string, d data, files map[string][]byte) error {
	root := "skeleton/" + layer
	return fs.WalkDir(skeleton, root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		src, err := skeleton.ReadFile(p)
		if err != nil {
			return err
		}
		rel := strings.TrimSuffix(strings.TrimPrefix(p, root+"/"), ".tmpl")
		rel = strings.ReplaceAll(rel, "_dot_", ".")
		if !strings.HasSuffix(p, ".tmpl") {
			files[rel] = src
			return nil
		}
		t, err := template.New(rel).Delims("[[", "]]").Option("missingkey=error").Parse(string(src))
		if err != nil {
			return fmt.Errorf("starter: %s: %w", p, err)
		}
		var b bytes.Buffer
		if err := t.Execute(&b, d); err != nil {
			return fmt.Errorf("starter: %s: %w", p, err)
		}
		files[rel] = b.Bytes()
		return nil
	})
}

// goMod returns the application's go.mod.
func goMod(o Options) []byte {
	version := o.Version
	if !isRelease(version) {
		version = "v0.0.0"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "module %s\n\ngo 1.27\n\nrequire %s %s\n", o.Module, FrameworkModule, version)
	if o.Framework != "" {
		fw, err := filepath.Abs(o.Framework)
		if err != nil {
			fw = o.Framework
		}
		fmt.Fprintf(&b, "\nreplace %s => %s\n", FrameworkModule, filepath.ToSlash(fw))
	}
	return []byte(b.String())
}

var releaseRe = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

// isRelease reports whether v is a module version go.mod can require.
func isRelease(v string) bool { return releaseRe.MatchString(v) }

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Summary writes the next steps after New.
func Summary(w io.Writer, dir string, o Options) {
	fmt.Fprintf(w, "\n   INFO  Application ready in [%s].\n\n", dir)
	fmt.Fprintf(w, "  cd %s\n", filepath.Base(dir))
	if o.Dock {
		fmt.Fprintln(w, "  golara dock up -d          (the first start builds the image)")
		fmt.Fprintln(w, "  golara dock app migrate")
		fmt.Fprintln(w, "  golara dock test")
		if isNode(o.AuthStack) {
			fmt.Fprintln(w, "  golara dock npm run dev    (Vite with hot reloading; or npm run build)")
		}
		if o.AuthStack != "" {
			fmt.Fprintln(w, "\n  "+registerHint(o.AuthStack))
		}
		socialHint(w, o)
		fmt.Fprintln(w)
		return
	}
	fmt.Fprintln(w, "  go run ./cmd/app migrate")
	fmt.Fprintln(w, "  golara serve ./cmd/app      (or: go run ./cmd/app serve)")
	fmt.Fprintln(w, "  go test ./...")
	if isNode(o.AuthStack) {
		fmt.Fprintln(w, "  npm run dev                 (Vite with hot reloading; or npm run build)")
	}
	if o.AuthStack != "" {
		fmt.Fprintln(w, "\n  "+registerHint(o.AuthStack))
	}
	socialHint(w, o)
	fmt.Fprintln(w)
}

// socialHint says how to turn on the sign-in buttons after New with
// social sign-in.
func socialHint(w io.Writer, o Options) {
	if !o.Social {
		return
	}
	fmt.Fprintln(w, "  Sign-in with GitHub or Google: set GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET (or")
	fmt.Fprintln(w, "  GOOGLE_...) in .env; register http://localhost:8000/auth/github/callback with the service.")
}

// isNode reports whether the stack named has frontend assets.
func isNode(stack string) bool {
	s, err := LookupStack(stack)
	return err == nil && s.Node
}

// registerHint says where to sign up after New with a stack.
func registerHint(stack string) string {
	if stack == APIStack {
		return "POST http://localhost:8000/api/register for a token; mail links lead to FRONTEND_URL."
	}
	return "Register at http://localhost:8000/register."
}
