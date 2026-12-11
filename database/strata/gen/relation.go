package gen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// relation is a field tagged rel:"kind,option,...".
type relation struct {
	field   string // Go field name
	path    string // selector from the receiver
	name    string // relation name: the field name, lower camel case
	kind    string // a key of relKinds
	related string // related type as written in the generated file
	// options in the order the Relation struct declares them
	foreignKey, localKey, ownerKey          string
	table, foreignPivotKey, relatedPivotKey string
	parentKey, relatedKey, pivotAccessor    string
	pivotColumns                            []string
	pivotTimestamps, touch, withDefault     bool
	// through is the intermediate model type as written in the generated
	// file (from through=Type).
	through                             string
	throughExpr                         string
	firstKey, secondKey, secondLocalKey string
	morphName, morphType, morphID       string
	ofMany, ofManyColumn                string
	chaperone                           bool
	inverse                             string
	attributes                          []attrValue
	pendingAttributes                   bool
	pivotValues                         []attrValue
}

// attrValue is one column:value pair of withAttributes or
// withPivotValue; lit is the value as a Go literal.
type attrValue struct{ column, lit string }

// parseAttrValues parses "col:value|col:value". A value that is an
// integer, a float, true, false or null is that; anything else is a
// string ("'1'" quotes a string that looks like a number).
func parseAttrValues(key, s string) ([]attrValue, error) {
	var out []attrValue
	for pair := range strings.SplitSeq(s, "|") {
		col, v, ok := strings.Cut(strings.TrimSpace(pair), ":")
		col = strings.TrimSpace(col)
		if !ok || col == "" {
			return nil, fmt.Errorf("option %s needs column:value pairs separated by |, not %q", key, pair)
		}
		out = append(out, attrValue{column: col, lit: attrLiteral(strings.TrimSpace(v))})
	}
	return out, nil
}

// attrLiteral returns the Go literal of an option value.
func attrLiteral(v string) string {
	switch v {
	case "true", "false":
		return v
	case "null":
		return "nil"
	}
	if _, err := strconv.ParseInt(v, 10, 64); err == nil {
		return "int64(" + v + ")"
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return "float64(" + v + ")"
	}
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		v = v[1 : len(v)-1]
	}
	return strconv.Quote(v)
}

// relKinds maps the tag kinds to the strata constants.
var relKinds = map[string]string{
	"belongsTo":      "strata.BelongsTo",
	"hasOne":         "strata.HasOne",
	"hasMany":        "strata.HasMany",
	"belongsToMany":  "strata.BelongsToMany",
	"hasOneThrough":  "strata.HasOneThrough",
	"hasManyThrough": "strata.HasManyThrough",
	"morphOne":       "strata.MorphOne",
	"morphMany":      "strata.MorphMany",
	"morphTo":        "strata.MorphTo",
	"morphToMany":    "strata.MorphToMany",
	"morphedByMany":  "strata.MorphedByMany",
}

// oneKinds are the kinds whose field is a pointer: *Related, or
// *strata.Morph for morphTo.
var oneKinds = []string{"belongsTo", "hasOne", "hasOneThrough", "morphOne", "morphTo"}

// ofManyOptions are the one-of-many options; a relation takes one.
var ofManyOptions = []string{"latestOfMany", "oldestOfMany", "ofMany"}

// valueOptional are the options that may have a value or not.
var valueOptional = []string{"latestOfMany", "oldestOfMany"}

// relOptions lists the options each kind accepts.
var relOptions = map[string][]string{
	"belongsTo":      {"foreignKey", "ownerKey", "touch", "withDefault"},
	"hasOne":         {"foreignKey", "localKey", "withDefault", "latestOfMany", "oldestOfMany", "ofMany", "chaperone", "inverse", "withAttributes", "pendingAttributes"},
	"hasMany":        {"foreignKey", "localKey", "chaperone", "inverse", "withAttributes", "pendingAttributes"},
	"belongsToMany":  {"table", "foreignPivotKey", "relatedPivotKey", "parentKey", "relatedKey", "withPivot", "timestamps", "as", "touch", "withAttributes", "pendingAttributes", "withPivotValue"},
	"hasOneThrough":  {"through", "firstKey", "secondKey", "localKey", "secondLocalKey", "withDefault", "latestOfMany", "oldestOfMany", "ofMany", "withAttributes"},
	"hasManyThrough": {"through", "firstKey", "secondKey", "localKey", "secondLocalKey"},
	"morphOne":       {"name", "type", "id", "localKey", "withDefault", "latestOfMany", "oldestOfMany", "ofMany", "chaperone", "inverse", "withAttributes", "pendingAttributes"},
	"morphMany":      {"name", "type", "id", "localKey", "chaperone", "inverse", "withAttributes", "pendingAttributes"},
	"morphTo":        {"name", "type", "id", "ownerKey"},
	"morphToMany":    {"name", "table", "foreignPivotKey", "relatedPivotKey", "parentKey", "relatedKey", "withPivot", "timestamps", "as", "touch", "withAttributes", "pendingAttributes", "withPivotValue"},
	"morphedByMany":  {"name", "table", "foreignPivotKey", "relatedPivotKey", "parentKey", "relatedKey", "withPivot", "timestamps", "as", "touch", "withAttributes", "pendingAttributes", "withPivotValue"},
}

// needsName are the kinds that need the name= option (the source's
// morphMany(Comment::class, 'commentable')); morphTo defaults it to the
// field name.
var needsName = []string{"morphOne", "morphMany", "morphToMany", "morphedByMany"}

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
		if r.kind == "morphTo" && r.morphName == "" {
			r.morphName = columnName(n.Name)
		}
		one := slices.Contains(oneKinds, r.kind)
		var elem ast.Expr
		switch t := f.Type.(type) {
		case *ast.StarExpr:
			if one {
				elem = t.X
			}
		case *ast.ArrayType:
			if s, ok := t.Elt.(*ast.StarExpr); ok && !one && t.Len == nil {
				elem = s.X
			}
		}
		if elem != nil && r.kind == "morphTo" && !w.isStrataMorph(d, elem) {
			elem = nil
		}
		if elem == nil {
			want := "[]*Related"
			switch {
			case r.kind == "morphTo":
				want = "*strata.Morph"
			case one:
				want = "*Related"
			}
			return w.p.errorf(f.Pos(), "%s: a %s relation field must be %s, not %s", n.Name, r.kind, want, exprString(f.Type))
		}
		if r.kind == "morphTo" {
			r.related = "strata.Morph"
		} else if r.related, err = w.relatedType(d, f, elem); err != nil {
			return err
		}
		if r.throughExpr != "" {
			te, perr := parser.ParseExpr(r.throughExpr)
			if perr != nil {
				return w.p.errorf(f.Pos(), "%s: through=%s is not a type name", n.Name, r.throughExpr)
			}
			if r.through, err = w.relatedType(d, f, te); err != nil {
				return err
			}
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

// isStrataMorph reports whether t is strata.Morph (under whatever name
// the file imports the strata package).
func (w *walker) isStrataMorph(d *decl, t ast.Expr) bool {
	sel, ok := t.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Morph" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && d.imports[pkg.Name] == strataPath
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
		return r, fmt.Errorf("unknown relation kind %q (belongsTo, hasOne, hasMany, belongsToMany, hasOneThrough, hasManyThrough, morphOne, morphMany, morphTo, morphToMany or morphedByMany)", r.kind)
	}
	ofMany := ""
	for _, opt := range parts[1:] {
		opt = strings.TrimSpace(opt)
		if opt == "" {
			continue
		}
		key, value, hasValue := strings.Cut(opt, "=")
		if !slices.Contains(allowed, key) {
			return r, fmt.Errorf("option %q is not supported by %s relations", key, r.kind)
		}
		flag := key == "timestamps" || key == "touch" || key == "withDefault" || key == "chaperone" || key == "pendingAttributes"
		optional := slices.Contains(valueOptional, key)
		switch {
		case flag && hasValue:
			return r, fmt.Errorf("option %s takes no value", key)
		case optional && hasValue && value == "":
			return r, fmt.Errorf("option %s needs a column after =", key)
		case !flag && !optional && (!hasValue || value == ""):
			return r, fmt.Errorf("option %s needs a value (%s=...)", key, key)
		}
		if slices.Contains(ofManyOptions, key) {
			if ofMany != "" {
				return r, fmt.Errorf("options %s and %s cannot be combined", ofMany, key)
			}
			ofMany = key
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
		case "chaperone":
			r.chaperone = true
		case "inverse":
			r.inverse = value
		case "pendingAttributes":
			r.pendingAttributes = true
		case "withAttributes", "withPivotValue":
			vals, err := parseAttrValues(key, value)
			if err != nil {
				return r, err
			}
			if key == "withAttributes" {
				r.attributes = append(r.attributes, vals...)
			} else {
				r.pivotValues = append(r.pivotValues, vals...)
			}
		case "through":
			r.throughExpr = value
		case "firstKey":
			r.firstKey = value
		case "secondKey":
			r.secondKey = value
		case "secondLocalKey":
			r.secondLocalKey = value
		case "name":
			r.morphName = value
		case "type":
			r.morphType = value
		case "id":
			r.morphID = value
		case "latestOfMany":
			r.ofMany, r.ofManyColumn = "max", value
		case "oldestOfMany":
			r.ofMany, r.ofManyColumn = "min", value
		case "ofMany":
			col, agg, found := strings.Cut(value, ":")
			agg = strings.ToLower(agg)
			if !found || col == "" || (agg != "max" && agg != "min") {
				return r, fmt.Errorf("option ofMany needs column:max or column:min, not %q", value)
			}
			r.ofMany, r.ofManyColumn = agg, col
		}
	}
	switch {
	case (r.kind == "hasOneThrough" || r.kind == "hasManyThrough") && r.throughExpr == "":
		return r, fmt.Errorf("%s relations need the through=Model option", r.kind)
	case slices.Contains(needsName, r.kind) && r.morphName == "":
		return r, fmt.Errorf("%s relations need the name= option (the morph name, as \"commentable\")", r.kind)
	case r.pendingAttributes && len(r.attributes) == 0:
		return r, fmt.Errorf("option pendingAttributes needs withAttributes")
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
