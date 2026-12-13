package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A page's prose names the framework's API in code spans: `routing.Bind`,
// `http.Ctx.JSON`. Snippets are compiled, prose is not, so a name that
// was renamed or never existed stays on the page. CheckNames closes that
// gap: every `pkg.Name` in a code span whose pkg is a package of
// importTable must be an exported name of that package, and a
// `pkg.Type.Member` must be a method or field of the type.
//
// A package name that stands for more than one package in the docs is
// listed in alsoPackages, and a name of the application's own code that
// collides with a framework package in appNames.
//
// A page turns the check off for one name with a comment anywhere on it:
//
//	<!-- names:ignore routing.Bind -->
//
// which is for a page that names something on purpose that does not
// exist (a removed API in a migration note, say).

var (
	codeSpanRe   = regexp.MustCompile("`([^`\n]+)`")
	qualifiedRe  = regexp.MustCompile(`(^|[^\w./\-$@"])([a-z][a-z0-9]*)\.([A-Z]\w*)((?:\.[A-Z]\w*)?)`)
	nameIgnoreRe = regexp.MustCompile(`<!--\s*names:ignore\s+([\w.]+)\s*-->`)
)

// alsoPackages lists the other packages a name of importTable stands
// for in prose; a name is good when any of them exports it.
var alsoPackages = map[string][]string{
	"middleware": {"queue/middleware"},
}

// appNames are names of a generated application's own packages that
// read like a framework package.
var appNames = map[string]bool{
	"config.Configure": true,
}

// pkgNames is the exported API of one package: each exported top-level
// name, and for a type its exported methods and fields. A type whose
// members cannot be listed from its own declaration (it embeds another
// type, or is defined from one) is open: any member is accepted.
type pkgNames struct {
	names   map[string]bool
	members map[string]map[string]bool
	open    map[string]bool
}

// loadNames parses the non-test files of the package in dir.
func loadNames(dir string) (*pkgNames, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	p := &pkgNames{names: map[string]bool{}, members: map[string]map[string]bool{}, open: map[string]bool{}}
	member := func(typ, name string) {
		if p.members[typ] == nil {
			p.members[typ] = map[string]bool{}
		}
		p.members[typ][name] = true
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					p.names[d.Name.Name] = true
				} else if r := recvName(d); r != "" {
					member(r, d.Name.Name)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.ValueSpec:
						for _, id := range s.Names {
							p.names[id.Name] = true
						}
					case *ast.TypeSpec:
						p.names[s.Name.Name] = true
						p.typeMembers(s, member)
					}
				}
			}
		}
	}
	return p, nil
}

func (p *pkgNames) typeMembers(s *ast.TypeSpec, member func(typ, name string)) {
	var fields *ast.FieldList
	switch t := s.Type.(type) {
	case *ast.StructType:
		fields = t.Fields
	case *ast.InterfaceType:
		fields = t.Methods
	default:
		// "type A B", "type A = B", a function type with methods
		// elsewhere: B's members are not visible here.
		if _, fn := t.(*ast.FuncType); !fn {
			p.open[s.Name.Name] = true
		}
		return
	}
	for _, f := range fields.List {
		if len(f.Names) == 0 {
			p.open[s.Name.Name] = true // embedded: promoted members
			continue
		}
		for _, id := range f.Names {
			member(s.Name.Name, id.Name)
		}
	}
}

// CheckNames reports the qualified names in the pages' code spans that
// the framework does not export. root is the module's directory.
func (s *Site) CheckNames(root string) []error {
	cache := map[string]*pkgNames{}
	var errs []error
	for _, p := range s.sorted() {
		ignored := map[string]bool{}
		for _, m := range nameIgnoreRe.FindAllStringSubmatch(string(p.Src), -1) {
			ignored[m[1]] = true
		}
		fence := ""
		line := 0
		for l := range strings.Lines(string(p.Src)) {
			line++
			if m := fenceRe.FindStringSubmatch(strings.TrimRight(l, "\r\n")); m != nil {
				switch {
				case fence == "":
					fence = m[2]
				case strings.HasPrefix(m[2], fence) && strings.TrimSpace(m[3]) == "":
					fence = ""
				}
				continue
			}
			if fence != "" {
				continue
			}
			for _, span := range codeSpanRe.FindAllStringSubmatch(l, -1) {
				for _, at := range qualifiedRe.FindAllStringSubmatchIndex(span[1], -1) {
					m := func(i int) string { return span[1][at[2*i]:at[2*i+1]] }
					pkg, name, mem := m(2), m(3), strings.TrimPrefix(m(4), ".")
					rel, ok := importTable[pkg]
					if !ok || appNames[pkg+"."+name] || ignored[pkg+"."+name] || (mem != "" && ignored[pkg+"."+name+"."+mem]) {
						continue
					}
					if rest := span[1][at[1]:]; strings.HasPrefix(rest, "*") {
						continue // a pattern, `gtest.Fake*`
					}
					var problem error
					for _, rel := range append([]string{rel}, alsoPackages[pkg]...) {
						names, ok := cache[rel]
						if !ok {
							var err error
							if names, err = loadNames(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
								errs = append(errs, fmt.Errorf("%s:%d: package %s: %w", p.Path, line, pkg, err))
							}
							cache[rel] = names
						}
						if names == nil {
							problem = nil
							break
						}
						switch {
						case !names.names[name]:
							if problem == nil {
								problem = fmt.Errorf("%s:%d: `%s.%s`: package %s exports no %s", p.Path, line, pkg, name, rel, name)
							}
							continue
						case mem != "" && !names.open[name] && !names.members[name][mem]:
							problem = fmt.Errorf("%s:%d: `%s.%s.%s`: %s.%s has no %s", p.Path, line, pkg, name, mem, pkg, name, mem)
						default:
							problem = nil
						}
						break
					}
					if problem != nil {
						errs = append(errs, problem)
					}
				}
			}
		}
	}
	return errs
}
