package compiler

import (
	"strings"
)

// viewInfo describes a view of the package being generated, so other
// templates can call it directly (@extends, @include, @each, component
// tags).
type viewInfo struct {
	View, Func string
	Props      []prop
	Defaults   bool
	known      bool // from the package index (props and defaults are real)
	// component views embed katana.Component (attributes and slots):
	// those under components/, and those whose @data type embeds it.
	component bool
	// dataType is the hand-written type a template names with @data;
	// "" when the view's data is the generated <Func>Data.
	dataType string
	// newFunc is New<dataType> when the package declares it.
	newFunc string
	// shouldRender: the @data type has a ShouldRender() bool method.
	shouldRender bool
	// aware: the template uses @aware.
	aware bool
}

func (v *viewInfo) data() string {
	if v.dataType != "" {
		return v.dataType
	}
	return v.Func + "Data"
}

// prop returns the prop named name (its template name), or nil.
func (v *viewInfo) prop(name string) *prop {
	for i := range v.Props {
		if v.Props[i].Name == name {
			return &v.Props[i]
		}
	}
	return nil
}

// propIndex returns the index of the prop an attribute name sets: the
// prop named like the attribute in camel-case (user-id and userId set
// userId), else the one named so ignoring case (user-id sets userID); -1
// when none.
func (v *viewInfo) propIndex(attr string) int {
	name := camel(attr)
	for i := range v.Props {
		if v.Props[i].Name == name {
			return i
		}
	}
	for i := range v.Props {
		if strings.EqualFold(v.Props[i].Name, name) {
			return i
		}
	}
	return -1
}

// newData returns the expression for the view's default data.
func (v *viewInfo) newData() string {
	switch {
	case v.dataType != "" && v.newFunc != "":
		return v.newFunc + "()"
	case v.dataType != "":
		return v.dataType + "{}"
	case v.Defaults:
		return "New" + v.data() + "()"
	}
	return v.data() + "{}"
}

// isComponentView reports whether a view name is under components/, the
// directory component tags resolve to.
func isComponentView(view string) bool { return strings.HasPrefix(view, "components.") }

// infoOf returns the view description of a parsed template; types holds
// the package's hand-written struct types for @data.
func infoOf(t *Template, view, fn string, types map[string]*goStruct) (*viewInfo, error) {
	info := &viewInfo{View: view, Func: fn, known: true, component: isComponentView(view)}
	for _, n := range t.Nodes {
		d, ok := n.(*Directive)
		if !ok {
			continue
		}
		switch d.Name {
		case "props":
			if props, ok := d.data.([]prop); ok {
				info.Props = props
			}
		case "aware":
			info.aware = true
		case "data":
			name, _ := d.data.(string)
			st := types[name]
			if st == nil {
				return nil, &Error{Pos: d.Pos, Msg: "@data: the views package declares no struct type " + name}
			}
			info.dataType, info.Props, info.shouldRender = st.Name, st.props(), st.ShouldRender
			if info.component && !st.Component {
				return nil, &Error{Pos: d.Pos, Msg: "@data: " + name + " must embed katana.Component to be a component"}
			}
			info.component = st.Component
			if st.New {
				info.newFunc = "New" + st.Name
			}
		}
	}
	for _, p := range info.Props {
		info.Defaults = info.Defaults || p.Default != ""
	}
	return info, nil
}
