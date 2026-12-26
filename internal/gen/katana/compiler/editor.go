package compiler

import (
	"sort"
	"strings"
)

// Prop is a prop a template declares with @props, for tools such as
// editors: its template name, Go type and default expression ("" when
// it has none).
type Prop struct {
	Name, Type, Default string
}

// TemplateProps parses a template and returns the props its @props
// declares, in order; none when it has no @props.
func TemplateProps(file string, src []byte) ([]Prop, error) {
	t, err := Parse(file, src)
	if err != nil {
		return nil, err
	}
	for _, n := range t.Nodes {
		if d, ok := n.(*Directive); ok && d.Name == "props" {
			props, _ := d.data.([]prop)
			out := make([]Prop, len(props))
			for i, p := range props {
				out[i] = Prop{Name: p.Name, Type: p.Type, Default: p.Default}
			}
			return out, nil
		}
	}
	return nil, nil
}

// ComponentTag returns the tag name a template under the views root is
// used by, without its x- prefix: components/idea/card.katana.html is
// idea.card, components/alert/index.katana.html and
// components/alert/alert.katana.html are alert. ok is false for a
// template outside components/.
func ComponentTag(rel string) (name string, ok bool) {
	view := ViewName(rel)
	if !isComponentView(view) {
		return "", false
	}
	name = strings.TrimPrefix(view, "components.")
	if i := strings.LastIndex(name, "."); i >= 0 {
		dir, last := name[:i], name[i+1:]
		if last == "index" || dir[strings.LastIndex(dir, ".")+1:] == last {
			name = dir
		}
	}
	return name, true
}

// ComponentTemplates returns, in the order the compiler tries them, the
// template paths relative to the views root that <x-name> may render.
func ComponentTemplates(name string) []string {
	base := "components/" + strings.NewReplacer(":", "/", ".", "/").Replace(name)
	last := base[strings.LastIndex(base, "/")+1:]
	return []string{base + Suffix, base + "/index" + Suffix, base + "/" + last + Suffix}
}

// AttributeName returns the attribute that sets a prop on a component
// tag: userId is set by user-id (the compiler also takes userId).
func AttributeName(prop string) string { return kebab(prop) }

// GeneratedFile returns the name of the Go file golara gen views writes
// for a view, in the views root: ideas.show → zz_ideas_show.katana.go.
func GeneratedFile(view string) string { return fileName(view) }

// CompileViews compiles like Generate for tools such as editors: it does not
// stop at a broken template, returning the views that compiled (a view
// whose Go did not compile has no Source) and the errors, as Check does.
func CompileViews(opts Options) ([]File, []error) {
	var errs []error
	files, err := generate(opts, func(err error) { errs = append(errs, err) })
	if err != nil {
		errs = append(errs, err)
	}
	return files, errs
}

// Helper is a view helper a template calls by name, such as route, and
// the runtime function it calls, such as katana.Route.
type Helper struct {
	Name, Func string
}

// Helpers returns the view helpers, sorted by name.
func Helpers() []Helper {
	out := make([]Helper, 0, len(helpers))
	for name, h := range helpers {
		base := "katana"
		if h.pkg == translationImport {
			base = "translation"
		}
		out = append(out, Helper{Name: name, Func: base + "." + h.name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
