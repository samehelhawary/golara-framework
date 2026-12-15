package starter

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// ErrAuthAPI is returned by InstallAuth for a stack of pages in an
// application without views.
var ErrAuthAPI = errors.New("starter: this stack needs the web stack (sessions and views), " +
	"and this application has no resources/views: it looks API-only; install the api stack")

// ErrAuthWeb is returned by InstallAuth for the api stack in an
// application with views.
var ErrAuthWeb = errors.New("starter: the api stack is for API-only applications (golara new --api), " +
	"and this application has views: install a stack with pages")

// ErrAuthConflict is returned by InstallAuth when files it would write
// exist with other contents; nothing is written.
var ErrAuthConflict = errors.New("starter: files of the authentication scaffolding exist with other contents")

// AuthOptions configure InstallAuth.
type AuthOptions struct {
	// Dir is the application: the directory holding go.mod.
	Dir string
	// Stack is the stack to install (see Stacks); DefaultStack when empty.
	Stack string
	// Dark keeps the dark mode classes of a stack that has them.
	Dark bool
	// Force overwrites files that exist with other contents.
	Force bool
	// NoAgents leaves the files for coding agents alone. Otherwise they
	// are updated for the stack when the application has AGENTS.md.
	NoAgents bool
	// Social adds sign-in with other services, as Options.Social does.
	Social bool
}

// AuthResult is what InstallAuth did, with paths relative to the
// application.
type AuthResult struct {
	// Stack is the stack installed.
	Stack Stack
	// Written are the files InstallAuth created or overwrote.
	Written []File
	// Replaced are the written files that existed: the starter's own
	// routes/web.go, which the scaffolding extends, or with Force any
	// file that had other contents.
	Replaced []File
	// Updated are the written files that InstallAuth added lines to:
	// .gitignore, go.mod, .env.
	Updated []File
	// Unchanged are the files that already had the right contents.
	Unchanged []File
	// Removed are the agent skills of the previous stack, which the
	// new one has no use for (a Katana view skill in a Bridge
	// application), when they still had the starter's contents.
	Removed []File
	// Conflicts are the files that exist with other contents. Without
	// Force, InstallAuth writes nothing when there are any.
	Conflicts []File
	// Generated are the files the view and model generators wrote.
	Generated []File
}

var moduleRe = regexp.MustCompile(`(?m)^module\s+(\S+)`)

// InstallAuth adds the authentication scaffolding of "golara new --auth"
// to an existing web application: the controllers, form requests, views,
// routes and tests of registration, login, password reset, email
// verification, password confirmation and the profile pages. The User
// model, migrations and configuration of every application already
// support them.
//
// A file that exists with the contents InstallAuth would write is left
// alone. routes/web.go is replaced when it is still the starter's own;
// any other existing file with other contents is a conflict, and
// InstallAuth writes nothing unless Force is set. Then it runs the
// generators, so the application compiles.
func InstallAuth(o AuthOptions) (AuthResult, error) {
	var r AuthResult
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return r, err
	}
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return r, fmt.Errorf("starter: %s has no go.mod; run auth:install in the application", dir)
	}
	m := moduleRe.FindSubmatch(mod)
	if m == nil {
		return r, fmt.Errorf("starter: %s: no module line in go.mod", dir)
	}
	api := IsAPIApp(dir)
	if o.Stack == "" {
		o.Stack = DefaultStack
		if api {
			o.Stack = APIStack
		}
	}
	stack, err := LookupStack(o.Stack)
	if err != nil {
		return r, err
	}
	switch {
	case api && !stack.API:
		return r, ErrAuthAPI
	case !api && stack.API:
		return r, ErrAuthWeb
	case o.Social && stack.API:
		return r, ErrSocialStack
	}
	r.Stack = stack
	d := data{Module: string(m[1]), Framework: FrameworkModule, API: api, Web: !api, Auth: true, Stack: stack.Name, Dark: o.Dark && stack.Dark, Social: o.Social}
	auth, err := renderStack(stack, d)
	if err != nil {
		return r, err
	}
	agents := false
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err == nil && !o.NoAgents {
		agents = true
		ad := d
		ad.Node, ad.Bridge = stack.Node, stack.Bridge
		agents, err := agentFiles(ad)
		if err != nil {
			return r, err
		}
		maps.Copy(auth, agents)
	}
	// Files the starter wrote, which the stack may replace: the plain
	// application's own, and those of every stack, light and dark.
	pristine, err := starterFiles(d)
	if err != nil {
		return r, err
	}

	names := sortedKeys(auth)
	var write []string
	for _, name := range names {
		have, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			write = append(write, name)
		case err != nil:
			return r, err
		case sameText(have, auth[name]):
			r.Unchanged = append(r.Unchanged, name)
		case slices.ContainsFunc(pristine[name], func(p []byte) bool { return sameText(have, p) }):
			// The starter's own file, which the scaffolding extends or
			// another stack wrote.
			write = append(write, name)
			r.Replaced = append(r.Replaced, name)
		default:
			r.Conflicts = append(r.Conflicts, name)
		}
	}
	if len(r.Conflicts) > 0 {
		if !o.Force {
			return r, fmt.Errorf("%w: %s; merge them by hand, or use --force to overwrite them",
				ErrAuthConflict, strings.Join(r.Conflicts, ", "))
		}
		write = append(write, r.Conflicts...)
		r.Replaced = append(r.Replaced, r.Conflicts...)
		sort.Strings(write)
		sort.Strings(r.Replaced)
	}

	if agents {
		// The skills of the stack the application had, which this one
		// does not have, go away when nobody changed them.
		for _, name := range slices.Sorted(maps.Keys(pristine)) {
			if _, ok := auth[name]; ok || !strings.HasPrefix(name, ".agents/") {
				continue
			}
			path := filepath.Join(dir, filepath.FromSlash(name))
			have, err := os.ReadFile(path)
			if err != nil || !slices.ContainsFunc(pristine[name], func(p []byte) bool { return sameText(have, p) }) {
				continue
			}
			if err := os.Remove(path); err != nil {
				return r, err
			}
			_ = os.Remove(filepath.Dir(path)) // the skill's directory, when empty
			r.Removed = append(r.Removed, name)
		}
	}

	for _, name := range write {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return r, err
		}
		if err := os.WriteFile(target, auth[name], 0o644); err != nil { //nolint:gosec // application sources are meant to be readable
			return r, err
		}
		r.Written = append(r.Written, name)
	}
	if stack.Node {
		if err := r.edit(dir, ".gitignore", func(b []byte) []byte { return addLines(b, nodeIgnores) }); err != nil {
			return r, err
		}
	}
	if stack.Bridge {
		if err := r.edit(dir, ".gitignore", func(b []byte) []byte { return addLines(b, bridgeIgnores) }); err != nil {
			return r, err
		}
		for _, name := range []string{".env", ".env.example"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				continue // a deployed .env may live elsewhere
			}
			if err := r.edit(dir, name, func(b []byte) []byte { return addEnvLines(b, bridgeEnv) }); err != nil {
				return r, err
			}
		}
	}
	if d.Social {
		if err := r.edit(dir, "go.mod", addSocialModule); err != nil {
			return r, err
		}
		for _, name := range []string{".env", ".env.example"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				continue // a deployed .env may live elsewhere
			}
			if err := r.edit(dir, name, func(b []byte) []byte { return addEnvLines(b, socialEnv) }); err != nil {
				return r, err
			}
		}
	}
	if stack.API {
		if err := r.edit(dir, "go.mod", addTokensModule); err != nil {
			return r, err
		}
		for _, name := range []string{".env", ".env.example"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				continue // a deployed .env may live elsewhere
			}
			if err := r.edit(dir, name, func(b []byte) []byte { return addEnv(b, frontendEnv) }); err != nil {
				return r, err
			}
		}
	}
	if r.Generated, err = Generate(dir); err != nil {
		return r, err
	}
	return r, nil
}

// edit rewrites a project file with fn, and lists it as written when it
// changed. A missing file is edited from empty.
func (r *AuthResult) edit(dir, name string, fn func([]byte) []byte) error {
	path := filepath.Join(dir, filepath.FromSlash(name))
	have, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	want := fn(have)
	if bytes.Equal(want, have) {
		return nil
	}
	if err := os.WriteFile(path, want, 0o644); err != nil { //nolint:gosec // a project file
		return err
	}
	r.Written = append(r.Written, name)
	if have != nil {
		r.Updated = append(r.Updated, name)
	}
	return nil
}

// IsAPIApp reports whether the application in dir is API-only: it has
// no resources/views.
func IsAPIApp(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "resources", "views"))
	return err != nil || !st.IsDir()
}

// sameText compares file contents, ignoring CRLF line endings (a Git
// checkout on Windows may have them).
func sameText(a, b []byte) bool {
	crlf := []byte("\r\n")
	return bytes.Equal(bytes.ReplaceAll(a, crlf, []byte("\n")), bytes.ReplaceAll(b, crlf, []byte("\n")))
}

// starterFiles renders what the starter can have written, by path: the
// web layer, and every stack with and without dark mode and social
// sign-in.
func starterFiles(d data) (map[string][][]byte, error) {
	out := map[string][][]byte{}
	// The application's own files, as golara new writes them.
	plain := d
	plain.Auth, plain.Stack, plain.Dark = false, "", false
	for _, layer := range []string{"common", "web", "api"} {
		files := map[string][]byte{}
		if err := render(layer, plain, files); err != nil {
			return nil, err
		}
		for name, b := range files {
			out[name] = append(out[name], b)
		}
	}
	for _, api := range []bool{false, true} {
		ad := plain
		ad.API, ad.Web = api, !api
		files, err := agentFiles(ad)
		if err != nil {
			return nil, err
		}
		for name, b := range files {
			out[name] = append(out[name], b)
		}
	}
	for _, s := range Stacks {
		for _, variant := range []struct{ dark, social bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
			if variant.social && s.API {
				continue
			}
			sd := d
			sd.Stack, sd.Dark, sd.Social = s.Name, variant.dark, variant.social
			files, err := renderStack(s, sd)
			if err != nil {
				return nil, err
			}
			sd.Node, sd.Bridge = s.Node, s.Bridge
			sd.API, sd.Web = s.API, !s.API
			agents, err := agentFiles(sd)
			if err != nil {
				return nil, err
			}
			maps.Copy(files, agents)
			for name, b := range files {
				out[name] = append(out[name], b)
			}
		}
	}
	return out, nil
}
