package gen

import (
	"fmt"
	"go/ast"
	"slices"
	"strings"
	"unicode"
)

// relation is a field tagged rel:"kind,option,...".
type relation struct {
	field   string // Go field name
	path    string // selector from the receiver
	name    string // relation name: the field name, lower camel case
	kind    string // belongsTo, hasOne, hasMany, belongsToMany
	related string // related type as written in the generated file
	// options in the order the Relation struct declares them
	foreignKey, localKey, ownerKey          string
	table, foreignPivotKey, relatedPivotKey string
	parentKey, relatedKey, pivotAccessor    string
	pivotColumns                            []string
	pivotTimestamps, touch, withDefault     bool
}

// relKinds maps the tag kinds to the strata constants.
var relKinds = map[string]string{
	"belongsTo":     "strata.BelongsTo",
	"hasOne":        "strata.HasOne",
	"hasMany":       "strata.HasMany",
	"belongsToMany": "strata.BelongsToMany",
}

// relOptions lists the options each kind accepts.
var relOptions = map[string][]string{
	"belongsTo":     {"foreignKey", "ownerKey", "touch", "withDefault"},
	"hasOne":        {"foreignKey", "localKey", "withDefault"},
	"hasMany":       {"foreignKey", "localKey"},
	"belongsToMany": {"table", "foreignPivotKey", "relatedPivotKey", "parentKey", "relatedKey", "withPivot", "timestamps", "as", "touch"},
}

// relation records a relation field.
func (w *walker) relation(d *decl, f *ast.Field, prefix, tag string) error {
	if len(f.Names) == 0 {
		return w.p.errorf(f.Pos(), "a rel tag needs a named field, not an embedded %s", exprString(f.Type))
	}
	for _, n := range f.Names {
		if !n.IsExported() {
			return w.p.errorf(f.Pos(), "relation field %s must be exported", n.Name)
		}
		r, err := parseRelTag(tag)
		if err != nil {
			return w.p.errorf(f.Pos(), "%s: %v", n.Name, err)
		}
		r.field, r.path, r.name = n.Name, prefix+n.Name, lowerFirst(n.Name)
		one := r.kind == "belongsTo" || r.kind == "hasOne"
		var elem ast.Expr
		switch t := f.Type.(type) {
		case *ast.StarExpr:
			if one {
				elem = t.X
			}
		case *ast.ArrayType:
			if !one && t.Len == nil {
				elem = t.Elt
			}
		}
		if elem == nil {
			want := "[]Related"
			if one {
				want = "*Related"
			}
			return w.p.errorf(f.Pos(), "%s: a %s relation field must be %s, not %s", n.Name, r.kind, want, exprString(f.Type))
		}
		if r.related, err = w.relatedType(d, f, elem); err != nil {
			return err
		}
		if slices.ContainsFunc(w.relations, func(x relation) bool { return x.name == r.name }) {
			return w.p.errorf(f.Pos(), "relation %s is declared twice", r.name)
		}
		w.relations = append(w.relations, r)
	}
	return nil
}

// relatedType returns the related type expression for the generated
// file: a model of this package, or a type of an imported package.
func (w *walker) relatedType(d *decl, f *ast.Field, t ast.Expr) (string, error) {
	switch t := t.(type) {
	case *ast.Ident:
		dc, ok := w.p.byKey[t.Name]
		if !ok || dc.directive == "" {
			return "", w.p.errorf(f.Pos(), "related type %s is not a %s struct of this package", t.Name, directive)
		}
		return t.Name, nil
	case *ast.SelectorExpr:
		pkg, ok := t.X.(*ast.Ident)
		if !ok {
			break
		}
		path, ok := d.imports[pkg.Name]
		if !ok {
			return "", w.p.errorf(f.Pos(), "package %s of %s is not imported", pkg.Name, exprString(t))
		}
		if reserved[pkg.Name] {
			return "", w.p.errorf(f.Pos(), "import the package of %s under another name: %s is used by the generated file", exprString(t), pkg.Name)
		}
		if w.imports == nil {
			w.imports = map[string]string{}
		}
		if prev, ok := w.imports[pkg.Name]; ok && prev != path {
			return "", w.p.errorf(f.Pos(), "package name %s is used for both %s and %s", pkg.Name, prev, path)
		}
		w.imports[pkg.Name] = path
		return pkg.Name + "." + t.Sel.Name, nil
	}
	return "", w.p.errorf(f.Pos(), "related type %s must be a named struct type", exprString(t))
}

// reserved are the package names the generated file imports itself.
var reserved = map[string]bool{"sql": true, "strconv": true, "time": true, "strata": true}

// parseRelTag parses "kind,key=value,flag,...". withPivot lists columns
// separated by "|" (commas separate the options).
func parseRelTag(tag string) (relation, error) {
	parts := strings.Split(tag, ",")
	r := relation{kind: strings.TrimSpace(parts[0])}
	allowed, ok := relOptions[r.kind]
	if !ok {
		return r, fmt.Errorf("unknown relation kind %q (belongsTo, hasOne, hasMany or belongsToMany)", r.kind)
	}
	for _, opt := range parts[1:] {
		opt = strings.TrimSpace(opt)
		if opt == "" {
			continue
		}
		key, value, hasValue := strings.Cut(opt, "=")
		if !slices.Contains(allowed, key) {
			return r, fmt.Errorf("option %q is not supported by %s relations", key, r.kind)
		}
		flag := key == "timestamps" || key == "touch" || key == "withDefault"
		switch {
		case flag && hasValue:
			return r, fmt.Errorf("option %s takes no value", key)
		case !flag && (!hasValue || value == ""):
			return r, fmt.Errorf("option %s needs a value (%s=...)", key, key)
		}
		switch key {
		case "foreignKey":
			r.foreignKey = value
		case "localKey":
			r.localKey = value
		case "ownerKey":
			r.ownerKey = value
		case "table":
			r.table = value
		case "foreignPivotKey":
			r.foreignPivotKey = value
		case "relatedPivotKey":
			r.relatedPivotKey = value
		case "parentKey":
			r.parentKey = value
		case "relatedKey":
			r.relatedKey = value
		case "as":
			r.pivotAccessor = value
		case "withPivot":
			for c := range strings.SplitSeq(value, "|") {
				if c = strings.TrimSpace(c); c != "" {
					r.pivotColumns = append(r.pivotColumns, c)
				}
			}
		case "timestamps":
			r.pivotTimestamps = true
		case "touch":
			r.touch = true
		case "withDefault":
			r.withDefault = true
		}
	}
	return r, nil
}

// lowerFirst lower-cases the leading capital, or the leading initialism
// ("Posts" is posts, "URLPath" is urlPath, "ID" is id), as the source
// framework's relation method names.
func lowerFirst(s string) string {
	rs := []rune(s)
	n := 0
	for n < len(rs) && unicode.IsUpper(rs[n]) {
		n++
	}
	if n > 1 && n < len(rs) {
		n-- // the last capital starts the next word
	}
	for i := range n {
		rs[i] = unicode.ToLower(rs[i])
	}
	return string(rs)
}
