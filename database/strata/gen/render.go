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
	for _, m := range models {
		writeModel(&body, m, used)
	}
	var file bytes.Buffer
	fmt.Fprintf(&file, "%s\n\npackage %s\n\n", header, pkg)
	file.WriteString("import (\n")
	if len(used) > 0 {
		file.WriteString("\t\"database/sql\"\n")
	}
	if needsStrconv(used) {
		file.WriteString("\t\"strconv\"\n")
	}
	if used["time"] {
		file.WriteString("\t\"time\"\n")
	}
	file.WriteString("\n\t\"" + strataPath + "\"\n")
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

	fmt.Fprintf(w, "func init() {\n\tstrata.Register(&strata.Meta[%s]{\n", m.name)
	fmt.Fprintf(w, "\t\tName: %q,\n\t\tTable: %q,\n", m.name, m.table)
	if m.connection != "" {
		fmt.Fprintf(w, "\t\tConnection: %q,\n", m.connection)
	}
	fmt.Fprintf(w, "\t\tPrimaryKey: %q,\n\t\tKeyType: %q,\n\t\tIncrementing: %t,\n", m.key, m.keyType, m.incrementing)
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
		fmt.Fprintf(w, "\t\tRelations: []strata.Relationship[%s]{", m.name)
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
	fmt.Fprintf(w, "\t\tState: func(m *%s) *strata.State { return m.StrataState() },\n", m.name)
	w.WriteString("\t})\n}\n\n")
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
		fmt.Fprintf(w, "\t\tUniqueIDs: %q,\n\t\tUniqueIDColumns: %s,\n", m.uniqueIDs, list(m.uniqueIDColumns))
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
		fmt.Fprintf(w, "\t%s *strata.Relation[%s, %s]\n", r.field, m.name, r.related)
	}
	w.WriteString("}{\n")
	for _, r := range m.relations {
		fmt.Fprintf(w, "\t%s: &strata.Relation[%s, %s]{\n", r.field, m.name, r.related)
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
			fmt.Fprintf(w, "\t\tThrough: strata.ThroughOf[%s](),\n", r.through)
		}
		str("FirstKey", r.firstKey)
		str("SecondKey", r.secondKey)
		str("SecondLocalKey", r.secondLocalKey)
		str("MorphName", r.morphName)
		str("MorphType", r.morphType)
		str("MorphID", r.morphID)
		str("OfMany", r.ofMany)
		str("OfManyColumn", r.ofManyColumn)
		if slices.Contains(oneKinds, r.kind) {
			fmt.Fprintf(w, "\t\tOne: func(m *%s) **%s { return &m.%s },\n", m.name, r.related, r.path)
		} else {
			fmt.Fprintf(w, "\t\tMany: func(m *%s) *[]%s { return &m.%s },\n", m.name, r.related, r.path)
		}
		w.WriteString("\t},\n")
	}
	w.WriteString("}\n\n")
}
