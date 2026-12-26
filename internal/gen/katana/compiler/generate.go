package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// Options configures Generate.
type Options struct {
	// Dir is the views root (resources/views); templates in its
	// subdirectories are included, hidden directories skipped.
	Dir string
	// Package is the generated package's name. It defaults to the
	// package of a hand-written Go file in Dir, else Dir's base name.
	Package string
	// LineDirectives adds /*line*/ comments mapping generated code back
	// to the templates.
	LineDirectives bool
	// Namespace registers the views as namespace::name (the source
	// framework's package view namespaces, such as pagination::tailwind).
	Namespace string
	// Overlay replaces the contents of templates, by path relative to
	// Dir with / separators: an editor's unsaved buffers. A path that is
	// not on disk adds a template.
	Overlay map[string][]byte
}

// File is one generated view.
type File struct {
	Template string // path relative to the views root, with / separators
	View     string // posts.show
	Func     string // PostsShow
	Name     string // the generated file's name in the views root
	Source   []byte
}

// Generate compiles every *.katana.html under opts.Dir; it reports
// clashing view names and the first template error.
func Generate(opts Options) ([]File, error) {
	return generate(opts, nil)
}

// Check compiles like Generate but does not stop at the first broken
// template: it returns the error of every template that fails (most are
// *Error, with the position), and any error that stops it altogether.
// A template that does not parse still counts as a view, with no props,
// so the templates that use it are checked too.
func Check(opts Options) []error {
	var errs []error
	if _, err := generate(opts, func(err error) { errs = append(errs, err) }); err != nil {
		errs = append(errs, err)
	}
	return errs
}

// generate is Generate; with report, an error of one template is
// reported and that template skipped instead of ending the run.
func generate(opts Options, report func(error)) ([]File, error) {
	if opts.Dir == "" {
		opts.Dir = "."
	}
	pkg := opts.Package
	if pkg == "" {
		var err error
		if pkg, err = packageName(opts.Dir); err != nil {
			return nil, err
		}
	}
	var rels []string
	err := filepath.WalkDir(opts.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != opts.Dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), Suffix) {
			rel, err := filepath.Rel(opts.Dir, path)
			if err != nil {
				return err
			}
			rels = append(rels, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for rel := range opts.Overlay {
		if !strings.HasSuffix(rel, Suffix) {
			continue
		}
		if _, err := os.Stat(filepath.Join(opts.Dir, filepath.FromSlash(rel))); errors.Is(err, fs.ErrNotExist) {
			rels = append(rels, rel)
		}
	}
	sort.Strings(rels)
	decls := declaredNames(opts.Dir)
	types, dirs, err := readGoTypes(opts.Dir)
	if err != nil {
		return nil, err
	}
	custom := customSpecs(dirs)
	files := make([]File, 0, len(rels))
	owner := map[string]string{} // generated identifier or file → template
	parsed := make([]*Template, 0, len(rels))
	views := make(map[string]*viewInfo, len(rels))
	for _, rel := range rels {
		view := ViewName(rel)
		fn, err := FuncName(view)
		if err != nil {
			return nil, err
		}
		f := File{Template: rel, View: view, Func: fn, Name: fileName(view)}
		for _, id := range []string{fn, fn + "Data", "New" + fn + "Data", fn + "DataFromMap", "file " + f.Name} {
			if other, dup := owner[id]; dup {
				return nil, fmt.Errorf("katana: %s and %s both generate %s", other, rel, strings.TrimPrefix(id, "file "))
			}
			owner[id] = rel
		}
		src, ok := opts.Overlay[rel]
		if !ok {
			if src, err = os.ReadFile(filepath.Join(opts.Dir, filepath.FromSlash(rel))); err != nil {
				return nil, err
			}
		}
		t, err := parse(rel, src, custom)
		if err == nil {
			views[view], err = infoOf(t, view, fn, types)
		}
		if err != nil {
			if report == nil {
				return nil, err
			}
			report(err)
			if views[view], err = infoOf(&Template{File: rel}, view, fn, types); err != nil {
				return nil, err
			}
			continue
		}
		parsed = append(parsed, t)
		files = append(files, f)
	}
	aware := false
	for _, v := range views {
		aware = aware || v.aware
	}
	// Compile once every view is known, so templates can call each other.
	for i := range files {
		f := &files[i]
		var err error
		f.Source, err = Compile(parsed[i], CompileOptions{View: f.View, Func: f.Func, Package: pkg, LineDirectives: opts.LineDirectives,
			Namespace: opts.Namespace, views: views, types: types, aware: aware, decls: decls})
		if err != nil {
			if report == nil {
				return nil, err
			}
			report(err)
		}
	}
	return files, nil
}

// packageName returns the package of the first hand-written Go file in
// dir, or a name made from dir's base.
func packageName(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || isGenerated(filepath.Join(dir, name)) {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.PackageClauseOnly)
		if err == nil {
			return f.Name.Name, nil
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range strings.ToLower(filepath.Base(abs)) {
		if r == '_' || unicode.IsLetter(r) || (unicode.IsDigit(r) && b.Len() > 0) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 || !isIdent(b.String()) {
		return "views", nil
	}
	return b.String(), nil
}

// isGenerated reports whether path is a file golara gen views wrote.
func isGenerated(path string) bool {
	if !strings.HasPrefix(filepath.Base(path), "zz_") || !strings.HasSuffix(path, ".katana.go") {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, len(Header))
	n, _ := f.Read(head)
	return string(head[:n]) == Header
}

// generatedIn lists the generated view files in dir.
func generatedIn(dir string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "zz_*.katana.go"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range matches {
		if isGenerated(m) {
			out = append(out, filepath.Base(m))
		}
	}
	return out, nil
}

// WriteFiles writes the generated files into dir (only those whose
// content changed) and removes generated files no template produces any
// more. It returns the names written and removed.
func WriteFiles(dir string, files []File) (written, removed []string, err error) {
	keep := map[string]bool{}
	for _, f := range files {
		keep[f.Name] = true
		path := filepath.Join(dir, f.Name)
		if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, f.Source) {
			continue
		}
		if err := os.WriteFile(path, f.Source, 0o644); err != nil { //nolint:gosec // generated source, readable like any Go file
			return written, removed, err
		}
		written = append(written, f.Name)
	}
	old, err := generatedIn(dir)
	if err != nil {
		return written, removed, err
	}
	for _, name := range old {
		if !keep[name] {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return written, removed, err
			}
			removed = append(removed, name)
		}
	}
	return written, removed, nil
}

// ErrStale reports generated files that do not match their templates.
var ErrStale = errors.New("katana: generated views are out of date")

// Stale lists the files WriteFiles would write or remove in dir; it
// returns an error wrapping ErrStale when there are any.
func Stale(dir string, files []File) ([]string, error) {
	var stale []string
	keep := map[string]bool{}
	for _, f := range files {
		keep[f.Name] = true
		have, err := os.ReadFile(filepath.Join(dir, f.Name))
		if err != nil || !bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), f.Source) {
			stale = append(stale, f.Name)
		}
	}
	old, err := generatedIn(dir)
	if err != nil {
		return nil, err
	}
	for _, name := range old {
		if !keep[name] {
			stale = append(stale, name)
		}
	}
	if len(stale) > 0 {
		return stale, fmt.Errorf("%w: %s", ErrStale, strings.Join(stale, ", "))
	}
	return nil, nil
}
