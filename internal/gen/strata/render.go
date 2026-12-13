package gen

import (
	"bytes"
	"fmt"
	"go/format"
	"maps"
	"slices"
	"strconv"
	"strings"
)

func render(pkg string, models []*model) ([]byte, error) {
	var body bytes.Buffer
	used := map[string]bool{}
	jsonStrconv := false
	for _, m := range models {
		writeModel(&body, m, used)
		jsonStrconv = jsonStrconv || needsJSONStrconv(m)
	}
	var file bytes.Buffer
	fmt.Fprintf(&file, "%s\n\npackage %s\n\n", header, pkg)
	file.WriteString("import (\n")
	if len(used) > 0 {
		file.WriteString("\t\"database/sql\"\n")
	}
	if needsStrconv(used) || jsonStrconv {
		file.WriteString("\t\"strconv\"\n")
	}
	if used["time"] {
		file.WriteString("\t\"time\"\n")
	}
	file.WriteString("\n\t\"" + strataPath + "\"\n")
	if bytes.Contains(body.Bytes(), []byte("genapi.")) {
		file.WriteString("\t\"" + strataPath + "/genapi\"\n")
	}
	writeImports(&file, models)
	file.WriteString(")\n\n")
	file.Write(body.Bytes())
	writeAdapters(&file, used)
	src, err := format.Source(file.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gen: format: %w", err)
	}
	return src, nil
}

// keyKinds and uniqueIDKinds name the strata constants of the generator's
// key and unique ID kinds.
var (
	keyKinds      = map[string]string{"int": "strata.KeyInt", "string": "strata.KeyString"}
	uniqueIDKinds = map[string]string{"uuid": "strata.UniqueIDUUID", "uuid4": "strata.UniqueIDUUID4", "ulid": "strata.UniqueIDULID"}
)

func needsStrconv(used map[string]bool) bool {
	for k := range used {
		if k != "string" && k != "time" && k != "bytes" {
			return true
		}
	}
	return false
}

// constNames returns the constant suffix of each column: the field name,
// or the full field path when two columns share a field name.
func constNames(m *model) []string {
	count := map[string]int{}
	for _, c := range m.columns {
		count[c.field]++
	}
	out := make([]string, len(m.columns))
	for i, c := range m.columns {
		out[i] = c.field
		if count[c.field] > 1 {
			out[i] = strings.ReplaceAll(c.path, ".", "")
		}
	}
	return out
}

func writeModel(w *bytes.Buffer, m *model, used map[string]bool) {
	names := constNames(m)
	writeRelations(w, m)
	fmt.Fprintf(w, "// Column names of %s.\nconst (\n", m.name)
	for i, c := range m.columns {
		fmt.Fprintf(w, "\t%sCol%s = %s\n", m.name, names[i], strconv.Quote(c.name))
	}
	w.WriteString(")\n\n")

	fmt.Fprintf(w, "// %sCols holds the column names of %s.\nvar %sCols = struct {\n", m.name, m.name, m.name)
	for _, n := range names {
		fmt.Fprintf(w, "\t%s string\n", n)
	}
	w.WriteString("}{\n")
	for _, n := range names {
		fmt.Fprintf(w, "\t%s: %sCol%s,\n", n, m.name, n)
	}
	w.WriteString("}\n\n")

	fmt.Fprintf(w, "func init() {\n\tstrata.Register(&strata.Meta[*%s]{\n", m.name)
	fmt.Fprintf(w, "\t\tName: %q,\n\t\tTable: %q,\n", m.name, m.table)
	if m.connection != "" {
		fmt.Fprintf(w, "\t\tConnection: %q,\n", m.connection)
	}
	fmt.Fprintf(w, "\t\tPrimaryKey: %q,\n\t\tKeyType: %s,\n\t\tIncrementing: %t,\n", m.key, keyKinds[m.keyType], m.incrementing)
	fmt.Fprintf(w, "\t\tTimestamps: %t,\n", m.timestamps)
	if m.timestamps {
		fmt.Fprintf(w, "\t\tCreatedAt: %q,\n\t\tUpdatedAt: %q,\n", m.createdAt, m.updatedAt)
	}
	w.WriteString("\t\tColumns: []string{")
	for i, n := range names {
		if i > 0 {
			w.WriteString(", ")
		}
		fmt.Fprintf(w, "%sCol%s", m.name, n)
	}
	w.WriteString("},\n")
	fmt.Fprintf(w, "\t\tTrack: %t,\n", m.track)
	writeLifecycle(w, m, names)
	if len(m.relations) > 0 {
		fmt.Fprintf(w, "\t\tRelations: []strata.Relationship[*%s]{", m.name)
		for i, r := range m.relations {
			if i > 0 {
				w.WriteString(", ")
			}
			fmt.Fprintf(w, "%sRel.%s", m.name, r.field)
		}
		w.WriteString("},\n")
	}

	fmt.Fprintf(w, "\t\tPtr: func(m *%s, i int) any {\n\t\t\tswitch i {\n", m.name)
	for i, c := range m.columns {
		if c.adapt != "" {
			used[c.adapt] = true
			fmt.Fprintf(w, "\t\t\tcase %d:\n\t\t\t\treturn (*%s)(&m.%s)\n", i, adapterType(c.adapt), c.path)
		} else {
			fmt.Fprintf(w, "\t\t\tcase %d:\n\t\t\t\treturn &m.%s\n", i, c.path)
		}
	}
	w.WriteString("\t\t\t}\n\t\t\treturn nil\n\t\t},\n")

	fmt.Fprintf(w, "\t\tValue: func(m *%s, i int) any {\n\t\t\tswitch i {\n", m.name)
	for i, c := range m.columns {
		if c.convert != "" {
			fmt.Fprintf(w, "\t\t\tcase %d:\n\t\t\t\treturn %s(m.%s)\n", i, c.convert, c.path)
		} else {
			fmt.Fprintf(w, "\t\t\tcase %d:\n\t\t\t\treturn m.%s\n", i, c.path)
		}
	}
	w.WriteString("\t\t\t}\n\t\t\treturn nil\n\t\t},\n")
	writeAssign(w, m)
	writeAppendJSON(w, m)
	fmt.Fprintf(w, "\t\tModel: func(m *%s) *strata.Model { return &m.Model },\n", m.name)
	fmt.Fprintf(w, "\t\tNew: func() *%s { return new(%s) },\n", m.name, m.name)
	fmt.Fprintf(w, "\t\tNewN: func(n int) *%s { return &make([]%s, n)[0] },\n", m.name, m.name)
	fmt.Fprintf(w, "\t\tCopy: func(dst, src *%s) { *dst = *src },\n", m.name)
	w.WriteString("\t})\n}\n\n")
	if !m.noJSON {
		fmt.Fprintf(w, "// MarshalJSON encodes %s as the source framework's toJson.\n", m.name)
		fmt.Fprintf(w, "func (m %s) MarshalJSON() ([]byte, error) { return strata.MarshalJSON(&m) }\n\n", m.name)
	}
}

// writeSerialization writes the Hidden, Visible, Appends and date format
// fields of the Meta.
func writeSerialization(w *bytes.Buffer, m *model, list func([]string) string) {
	hidden, visible := slices.Clone(m.hidden), slices.Clone(m.visible)
	formats := map[string]string{}
	var formatted []string
	for _, c := range m.columns {
		if c.hidden && !slices.Contains(hidden, c.name) {
			hidden = append(hidden, c.name)
		}
		if c.visible && !slices.Contains(visible, c.name) {
			visible = append(visible, c.name)
		}
		if c.format != "" {
			formats[c.name] = c.format
			formatted = append(formatted, c.name)
		}
	}
	if len(hidden) > 0 {
		fmt.Fprintf(w, "\t\tHidden: %s,\n", list(hidden))
	}
	if len(visible) > 0 {
		fmt.Fprintf(w, "\t\tVisible: %s,\n", list(visible))
	}
	if len(m.appends) > 0 {
		fmt.Fprintf(w, "\t\tAppends: []strata.Append[*%s]{\n", m.name)
		for _, a := range m.appends {
			fmt.Fprintf(w, "\t\t\t{Name: %q, Value: func(m *%s) any { return m.%s() }},\n", a, m.name, appendMethod(a))
		}
		w.WriteString("\t\t},\n")
	}
	if m.dateFormat != "" {
		fmt.Fprintf(w, "\t\tDateFormat: %q,\n", m.dateFormat)
	}
	if len(formatted) > 0 {
		w.WriteString("\t\tDateFormats: map[string]string{")
		for i, c := range formatted {
			if i > 0 {
				w.WriteString(", ")
			}
			fmt.Fprintf(w, "%s: %q", strings.TrimSuffix(strings.TrimPrefix(list([]string{c}), "[]string{"), "}"), formats[c])
		}
		w.WriteString("},\n")
	}
}

// needsJSONStrconv reports whether m's AppendJSON uses strconv.
func needsJSONStrconv(m *model) bool {
	if m.noJSON {
		return false
	}
	for _, c := range m.columns {
		if c.json == "bool" || strings.HasPrefix(c.json, "int") || strings.HasPrefix(c.json, "uint") {
			return true
		}
	}
	return false
}

// writeAppendJSON writes the AppendJSON function of the Meta: every
// column written without boxing when its type allows.
func writeAppendJSON(w *bytes.Buffer, m *model) {
	if m.noJSON {
		return
	}
	fmt.Fprintf(w, "\t\tAppendJSON: func(b []byte, m *%s, i int, layout string) ([]byte, error) {\n\t\t\tswitch i {\n", m.name)
	last := len(m.columns) - 1
	for i, c := range m.columns {
		if i < last {
			fmt.Fprintf(w, "\t\t\tcase %d:\n", i)
		} else {
			w.WriteString("\t\t\t}\n")
		}
		writeJSONColumn(w, c)
	}
	w.WriteString("\t\t},\n")
}

// writeJSONColumn writes the return statement of one AppendJSON case.
func writeJSONColumn(w *bytes.Buffer, c column) {
	x := "m." + c.path
	if c.json == "value" {
		if c.ptr {
			fmt.Fprintf(w, "\t\t\t\treturn genapi.AppendJSONValue(b, %s, layout)\n", x)
		} else {
			fmt.Fprintf(w, "\t\t\t\treturn genapi.AppendJSONValue(b, &%s, layout)\n", x)
		}
		return
	}
	if c.ptr {
		fmt.Fprintf(w, "\t\t\t\tif %s == nil {\n\t\t\t\t\treturn append(b, \"null\"...), nil\n\t\t\t\t}\n", x)
		x = "*" + x
	}
	conv := func(t string) string {
		if c.named || (t != c.json && t != "") {
			return t + "(" + x + ")"
		}
		return x
	}
	switch k := c.json; {
	case k == "string":
		fmt.Fprintf(w, "\t\t\t\treturn genapi.AppendJSONString(b, %s), nil\n", conv("string"))
	case k == "bool":
		fmt.Fprintf(w, "\t\t\t\treturn strconv.AppendBool(b, %s), nil\n", conv("bool"))
	case strings.HasPrefix(k, "int"):
		fmt.Fprintf(w, "\t\t\t\treturn strconv.AppendInt(b, %s, 10), nil\n", conv("int64"))
	case strings.HasPrefix(k, "uint"):
		fmt.Fprintf(w, "\t\t\t\treturn strconv.AppendUint(b, %s, 10), nil\n", conv("uint64"))
	case strings.HasPrefix(k, "float"):
		fmt.Fprintf(w, "\t\t\t\treturn genapi.AppendJSONFloat(b, %s, %d)\n", conv("float64"), bitSize(k))
	case k == "time":
		fmt.Fprintf(w, "\t\t\t\treturn genapi.AppendJSONTime(b, %s, layout), nil\n", x)
	case k == "bytes":
		fmt.Fprintf(w, "\t\t\t\treturn genapi.AppendJSONBytes(b, %s), nil\n", conv("[]byte"))
	}
}

// writeLifecycle writes the soft-delete, unique ID and mass-assignment
// fields of the Meta.
func writeLifecycle(w *bytes.Buffer, m *model, names []string) {
	constOf := map[string]string{}
	for i, c := range m.columns {
		constOf[c.name] = m.name + "Col" + names[i]
	}
	list := func(cols []string) string {
		parts := make([]string, len(cols))
		for i, c := range cols {
			if k, ok := constOf[c]; ok {
				parts[i] = k
			} else {
				parts[i] = strconv.Quote(c)
			}
		}
		return "[]string{" + strings.Join(parts, ", ") + "}"
	}
	if m.softDelete != "" {
		fmt.Fprintf(w, "\t\tSoftDelete: %s,\n", constOf[m.softDelete])
	}
	if m.uniqueIDs != "" {
		fmt.Fprintf(w, "\t\tUniqueIDs: %s,\n\t\tUniqueIDColumns: %s,\n", uniqueIDKinds[m.uniqueIDs], list(m.uniqueIDColumns))
	}
	var fillable, guarded []string
	for _, c := range m.columns {
		if c.fillable {
			fillable = append(fillable, c.name)
		}
		if c.guarded {
			guarded = append(guarded, c.name)
		}
	}
	if len(fillable) > 0 {
		fmt.Fprintf(w, "\t\tFillable: %s,\n", list(fillable))
	}
	switch {
	case len(guarded) > 0:
		fmt.Fprintf(w, "\t\tGuarded: %s,\n", list(guarded))
	case !m.unguarded:
		w.WriteString("\t\tGuarded: []string{\"*\"},\n")
	}
	var readonly []string
	for _, c := range m.columns {
		if c.readonly {
			readonly = append(readonly, c.name)
		}
	}
	if len(readonly) > 0 {
		fmt.Fprintf(w, "\t\tReadOnly: %s,\n", list(readonly))
	}
	writeSerialization(w, m, list)
}

// bitSize is the strconv bit size of a numeric kind (0 for int and uint).
func bitSize(kind string) int {
	n, _ := strconv.Atoi(strings.TrimLeft(kind, "intuflao"))
	return n
}

func article(t string) string {
	if t == "[]byte" {
		return "a"
	}
	if strings.HasPrefix(t, "int") {
		return "an"
	}
	return "a"
}

func zeroValue(kind, typ string) string {
	switch kind {
	case "string":
		return `""`
	case "bool":
		return "false"
	case "time":
		return typ + "{}"
	case "bytes":
		return "nil"
	}
	return "0"
}

func adapterType(kind string) string {
	return "strataNull" + strings.ToUpper(kind[:1]) + kind[1:]
}

// writeAdapters writes the NULL-tolerant scan destinations used by the
// file. Each is a defined type over the field's type, so the generated
// Ptr converts a field pointer without allocating. The common driver
// values are handled inline; others go through database/sql's conversion.
func writeAdapters(w *bytes.Buffer, used map[string]bool) {
	kinds := make([]string, 0, len(used))
	for k := range used {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	for _, k := range kinds {
		t := adapterType(k)
		goType := k
		switch k {
		case "time":
			goType = "time.Time"
		case "bytes":
			goType = "[]byte"
		}
		fmt.Fprintf(w, "// %s scans %s %s column, storing the zero value for NULL.\n", t, article(goType), goType)
		fmt.Fprintf(w, "type %s %s\n\n", t, goType)
		fmt.Fprintf(w, "func (n *%s) Scan(v any) error {\n\tswitch x := v.(type) {\n\tcase nil:\n\t\t*n = %s\n\t\treturn nil\n", t, zeroValue(k, t))
		switch {
		case k == "string":
			fmt.Fprintf(w, "\tcase string:\n\t\t*n = %s(x)\n\t\treturn nil\n\tcase []byte:\n\t\t*n = %s(x)\n\t\treturn nil\n", t, t)
		case k == "bool":
			fmt.Fprintf(w, "\tcase bool:\n\t\t*n = %s(x)\n\t\treturn nil\n\tcase int64:\n\t\t*n = x != 0\n\t\treturn nil\n", t)
			fmt.Fprintf(w, "\tcase []byte:\n\t\tif b, err := strconv.ParseBool(string(x)); err == nil {\n\t\t\t*n = %s(b)\n\t\t\treturn nil\n\t\t}\n", t)
		case strings.HasPrefix(k, "int"):
			if k == "int64" {
				fmt.Fprintf(w, "\tcase int64:\n\t\t*n = %s(x)\n\t\treturn nil\n", t)
			} else {
				fmt.Fprintf(w, "\tcase int64:\n\t\tif int64(%s(x)) == x {\n\t\t\t*n = %s(x)\n\t\t\treturn nil\n\t\t}\n", k, t)
			}
			fmt.Fprintf(w, "\tcase []byte:\n\t\tif i, err := strconv.ParseInt(string(x), 10, %d); err == nil {\n\t\t\t*n = %s(i)\n\t\t\treturn nil\n\t\t}\n", bitSize(k), t)
		case strings.HasPrefix(k, "uint"):
			fmt.Fprintf(w, "\tcase int64:\n\t\tif x >= 0 && int64(%s(x)) == x {\n\t\t\t*n = %s(x)\n\t\t\treturn nil\n\t\t}\n", k, t)
			fmt.Fprintf(w, "\tcase []byte:\n\t\tif u, err := strconv.ParseUint(string(x), 10, %d); err == nil {\n\t\t\t*n = %s(u)\n\t\t\treturn nil\n\t\t}\n", bitSize(k), t)
		case strings.HasPrefix(k, "float"):
			fmt.Fprintf(w, "\tcase float64:\n\t\t*n = %s(x)\n\t\treturn nil\n\tcase int64:\n\t\t*n = %s(x)\n\t\treturn nil\n", t, t)
			fmt.Fprintf(w, "\tcase []byte:\n\t\tif f, err := strconv.ParseFloat(string(x), %d); err == nil {\n\t\t\t*n = %s(f)\n\t\t\treturn nil\n\t\t}\n", bitSize(k), t)
		case k == "bytes":
			fmt.Fprintf(w, "\tcase []byte:\n\t\t*n = append([]byte{}, x...) // the driver reuses its buffer\n\t\treturn nil\n\tcase string:\n\t\t*n = []byte(x)\n\t\treturn nil\n")
		case k == "time":
			fmt.Fprintf(w, "\tcase time.Time:\n\t\t*n = %s(x)\n\t\treturn nil\n\tcase string:\n\t\treturn n.parse(x)\n\tcase []byte:\n\t\treturn n.parse(string(x))\n", t)
		}
		fmt.Fprintf(w, "\t}\n\tvar s sql.Null[%s]\n\tif err := s.Scan(v); err != nil {\n\t\treturn err\n\t}\n\t*n = %s(s.V)\n\treturn nil\n}\n\n", goType, t)
		if k == "time" {
			fmt.Fprintf(w, `// parse reads the text forms databases use for date and time columns.
func (n *%s) parse(s string) error {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999", time.RFC3339Nano, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			*n = %s(t)
			return nil
		}
	}
	var s2 sql.Null[time.Time]
	return s2.Scan(s)
}

`, t, t)
		}
	}
}

// writeImports writes the imports of related types of other packages,
// sorted by path, under their local names when those differ from the
// last path element.
func writeImports(w *bytes.Buffer, models []*model) {
	byPath := map[string]string{}
	for _, m := range models {
		for name, path := range m.imports {
			byPath[path] = name
		}
	}
	if len(byPath) == 0 {
		return
	}
	paths := slices.Sorted(maps.Keys(byPath))
	for _, path := range paths {
		name := byPath[path]
		if path[strings.LastIndex(path, "/")+1:] == name {
			fmt.Fprintf(w, "\t%q\n", path)
		} else {
			fmt.Fprintf(w, "\t%s %q\n", name, path)
		}
	}
}

// writeRelations writes the <Model>Rel variable: one *strata.Relation
// per relation field, with the options of its tag.
func writeRelations(w *bytes.Buffer, m *model) {
	if len(m.relations) == 0 {
		return
	}
	fmt.Fprintf(w, "// %sRel holds the relations of %s.\nvar %sRel = struct {\n", m.name, m.name, m.name)
	for _, r := range m.relations {
		fmt.Fprintf(w, "\t%s *strata.Relation[*%s, *%s]\n", r.field, m.name, r.related)
	}
	w.WriteString("}{\n")
	for _, r := range m.relations {
		fmt.Fprintf(w, "\t%s: &strata.Relation[*%s, *%s]{\n", r.field, m.name, r.related)
		fmt.Fprintf(w, "\t\tName: %q,\n\t\tKind: %s,\n", r.name, relKinds[r.kind])
		str := func(field, v string) {
			if v != "" {
				fmt.Fprintf(w, "\t\t%s: %q,\n", field, v)
			}
		}
		str("ForeignKey", r.foreignKey)
		str("LocalKey", r.localKey)
		str("OwnerKey", r.ownerKey)
		str("Table", r.table)
		str("ForeignPivotKey", r.foreignPivotKey)
		str("RelatedPivotKey", r.relatedPivotKey)
		str("ParentKey", r.parentKey)
		str("RelatedKey", r.relatedKey)
		if len(r.pivotColumns) > 0 {
			quoted := make([]string, len(r.pivotColumns))
			for i, c := range r.pivotColumns {
				quoted[i] = strconv.Quote(c)
			}
			fmt.Fprintf(w, "\t\tPivotColumns: []string{%s},\n", strings.Join(quoted, ", "))
		}
		if r.pivotTimestamps {
			w.WriteString("\t\tPivotTimestamps: true,\n")
		}
		str("PivotAccessor", r.pivotAccessor)
		if r.touch {
			w.WriteString("\t\tTouch: true,\n")
		}
		if r.withDefault {
			w.WriteString("\t\tWithDefault: true,\n")
		}
		if r.through != "" {
			fmt.Fprintf(w, "\t\tThrough: strata.ThroughOf[*%s](),\n", r.through)
		}
		str("FirstKey", r.firstKey)
		str("SecondKey", r.secondKey)
		str("SecondLocalKey", r.secondLocalKey)
		str("MorphName", r.morphName)
		str("MorphType", r.morphType)
		str("MorphID", r.morphID)
		str("OfMany", r.ofMany)
		str("OfManyColumn", r.ofManyColumn)
		if r.chaperone {
			w.WriteString("\t\tChaperone: true,\n")
		}
		str("Inverse", r.inverse)
		attrMap(w, "Attributes", r.attributes)
		if r.pendingAttributes {
			w.WriteString("\t\tPendingAttributes: true,\n")
		}
		attrMap(w, "PivotValues", r.pivotValues)
		if slices.Contains(oneKinds, r.kind) {
			fmt.Fprintf(w, "\t\tOne: func(m *%s) **%s { return &m.%s },\n", m.name, r.related, r.path)
		} else {
			fmt.Fprintf(w, "\t\tMany: func(m *%s) *[]*%s { return &m.%s },\n", m.name, r.related, r.path)
		}
		w.WriteString("\t},\n")
	}
	w.WriteString("}\n\n")
}

// attrMap writes a map[string]any field of column:value pairs.
func attrMap(w *bytes.Buffer, field string, vals []attrValue) {
	if len(vals) == 0 {
		return
	}
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = strconv.Quote(v.column) + ": " + v.lit
	}
	fmt.Fprintf(w, "\t\t%s: map[string]any{%s},\n", field, strings.Join(parts, ", "))
}

// writeAssign writes the Assign field of the Meta for the columns strata
// cannot assign without reflection (column.assignPtr); models without
// such a column get none.
func writeAssign(w *bytes.Buffer, m *model) {
	var cols []int
	for i, c := range m.columns {
		if c.assignPtr {
			cols = append(cols, i)
		}
	}
	if len(cols) == 0 {
		return
	}
	fmt.Fprintf(w, "\t\tAssign: func(m *%s, i int, v any) (bool, error) {\n\t\t\tswitch i {\n", m.name)
	for _, i := range cols {
		fmt.Fprintf(w, "\t\t\tcase %d:\n\t\t\t\treturn genapi.AssignPointer(&m.%s, v)\n", i, m.columns[i].path)
	}
	w.WriteString("\t\t\t}\n\t\t\treturn false, nil\n\t\t},\n")
}
