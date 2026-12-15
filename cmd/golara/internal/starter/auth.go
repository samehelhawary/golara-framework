package starter

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// ErrAuthAPI is returned by InstallAuth for an application without
// views, which the authentication pages need.
var ErrAuthAPI = errors.New("starter: the authentication scaffolding needs the web stack (sessions and views), " +
	"and this application has no resources/views: it looks API-only")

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
	// Unchanged are the files that already had the right contents.
	Unchanged []File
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
	if st, err := os.Stat(filepath.Join(dir, "resources", "views")); err != nil || !st.IsDir() {
		return r, ErrAuthAPI
	}

	if o.Stack == "" {
		o.Stack = DefaultStack
	}
	stack, err := LookupStack(o.Stack)
	if err != nil {
		return r, err
	}
	r.Stack = stack
	d := data{Module: string(m[1]), Framework: FrameworkModule, Web: true, Auth: true, Stack: stack.Name, Dark: o.Dark && stack.Dark}
	auth, err := renderStack(stack, d)
	if err != nil {
		return r, err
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
		path := filepath.Join(dir, ".gitignore")
		have, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return r, err
		}
		if want := addLines(have, nodeIgnores); !bytes.Equal(want, have) {
			if err := os.WriteFile(path, want, 0o644); err != nil { //nolint:gosec // a project file
				return r, err
			}
			r.Written = append(r.Written, ".gitignore")
		}
	}
	if r.Generated, err = Generate(dir); err != nil {
		return r, err
	}
	return r, nil
}

// sameText compares file contents, ignoring CRLF line endings (a Git
// checkout on Windows may have them).
func sameText(a, b []byte) bool {
	crlf := []byte("\r\n")
	return bytes.Equal(bytes.ReplaceAll(a, crlf, []byte("\n")), bytes.ReplaceAll(b, crlf, []byte("\n")))
}

// starterFiles renders what the starter can have written, by path: the
// web layer, and every stack with and without dark mode.
func starterFiles(d data) (map[string][][]byte, error) {
	out := map[string][][]byte{}
	web := map[string][]byte{}
	if err := render("web", d, web); err != nil {
		return nil, err
	}
	for name, b := range web {
		out[name] = append(out[name], b)
	}
	for _, s := range Stacks {
		for _, dark := range []bool{false, true} {
			sd := d
			sd.Stack, sd.Dark = s.Name, dark
			files, err := renderStack(s, sd)
			if err != nil {
				return nil, err
			}
			for name, b := range files {
				out[name] = append(out[name], b)
			}
		}
	}
	return out, nil
}
