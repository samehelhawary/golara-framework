package compiler

// viewInfo describes a view of the package being generated, so other
// templates can call it directly (@extends, @include, @each).
type viewInfo struct {
	View, Func string
	Props      []prop
	Defaults   bool
	known      bool // from the package index (props and defaults are real)
}

func (v *viewInfo) data() string { return v.Func + "Data" }

// prop returns the prop named name (its template name), or nil.
func (v *viewInfo) prop(name string) *prop {
	for i := range v.Props {
		if v.Props[i].Name == name {
			return &v.Props[i]
		}
	}
	return nil
}

// newData returns the expression for the view's default data.
func (v *viewInfo) newData() string {
	if v.Defaults {
		return "New" + v.data() + "()"
	}
	return v.data() + "{}"
}

// infoOf returns the view description of a parsed template.
func infoOf(t *Template, view, fn string) *viewInfo {
	info := &viewInfo{View: view, Func: fn, known: true}
	for _, n := range t.Nodes {
		if d, ok := n.(*Directive); ok && d.Name == "props" {
			if props, ok := d.data.([]prop); ok {
				info.Props = props
			}
		}
	}
	for _, p := range info.Props {
		info.Defaults = info.Defaults || p.Default != ""
	}
	return info
}
