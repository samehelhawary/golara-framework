// Package gen generates Strata model metadata from struct declarations. It
// backs the "golara gen models" command.
//
// A model is a struct type marked with a //golara:model directive in its
// doc comment:
//
//	//golara:model table=people notrack
//	type Person struct {
//		strata.IDModel             // id, created_at, updated_at
//		Name  string   `db:"name"`
//		Bio   *string  `db:"bio"`  // nullable
//		Admin bool     `db:"is_admin"`
//		Temp  string   `db:"-"`    // not a column
//		Posts []*Post   `rel:"hasMany"` // relations are not columns
//	}
//
// The generated file registers a strata.Meta for each model in init and
// declares the column names as <Model>Col<Field> constants and a
// <Model>Cols variable. Columns are the exported fields in declaration
// order; the column name is the db tag, or the snake_case field name with
// Go initialisms kept together (UserID is user_id). Table names follow the
// source framework: the snake_case plural of the type name.
// strata.IDModel contributes id, created_at and updated_at; embedded
// structs of the same package are flattened. Every model must embed
// strata.Model (directly, through strata.IDModel or through an embedded
// struct).
//
// Directive options (space separated):
//
//	table=name        table name (default: snake_case plural of the type)
//	connection=name   connection name (default: the default connection)
//	key=column        primary key column (default: id)
//	keytype=string    string keys (UUID/ULID); implies noincrement
//	noincrement       the database does not generate the key
//	notimestamps      no created_at/updated_at maintenance
//	created_at=col    created_at column; "created_at=" disables it
//	updated_at=col    updated_at column; "updated_at=" disables it
//	notrack           no dirty tracking: saves write every column
//	softdeletes=col   soft deletes with this column (embedding
//	                  strata.SoftDeletes uses deleted_at)
//	uuid              ordered (version 7) UUIDs for the key on insert
//	uuid4             version 4 UUIDs (the source's HasVersion4Uuids)
//	ulid              lower-case ULIDs
//	uniqueids=a,b     the columns that receive unique IDs (default: key);
//	                  a unique key column makes the key a string key
//	unguarded         no default mass-assignment guard
//	hidden=a|b        keys left out of the JSON (with the hidden:"" tags);
//	                  for keys without a field, such as the IDModel columns
//	visible=a|b       the only keys shown in the JSON (with visible:"")
//	appends=a|b       accessors added to the JSON: the key full_name calls
//	                  the method FullName() of the model, which takes no
//	                  argument and returns one value
//	dateformat=layout the Go time layout of the times in the JSON; quote a
//	                  layout with spaces: dateformat="2006-01-02 15:04:05"
//	nojson            no MarshalJSON method
//
// Values are Go-quoted when they hold spaces or quotes (key="a b").
//
// strata.UUIDModel and strata.ULIDModel are IDModel with a string id that
// receives a UUID or ULID. Mass assignment (strata.Fill and the attribute
// map helpers) accepts the fields tagged fillable:"" and refuses those
// tagged guarded:""; without guarded tags the model is guarded with "*",
// so only fillable fields are mass assignable, as in the source framework,
// unless the unguarded option is set.
//
// Fields tagged readonly:"" hold computed selects, such as the counts
// WithCount loads (PostsCount int64 `db:"posts_count" readonly:""`):
// they are scanned when a query selects them but never inserted, updated,
// dirty-checked or mass assigned. A key, timestamp, soft-delete or unique
// ID column cannot be read-only.
//
// Every model gets a MarshalJSON method that encodes it as the source
// framework's toJson (strata.MarshalJSON), unless the nojson option is
// set; a model declaring its own MarshalJSON must set it. Fields tagged
// hidden:"" are left out, fields tagged visible:"" are the only ones shown,
// and format:"layout" sets the Go time layout of a time.Time or
// strata.Date field.
//
// Relations are fields tagged rel:"kind,options": *Related for belongsTo
// and hasOne, []Related for hasMany and belongsToMany. The related type is
// a model of this package or a type of an imported package. The generated
// <Model>Rel variable holds one *strata.Relation per field, named after
// the field in lower camel case ("posts"); keys that are not given are
// resolved at run time with the source framework's defaults. Options:
//
//	foreignKey=col     belongsTo, hasOne, hasMany
//	localKey=col       hasOne, hasMany
//	ownerKey=col       belongsTo
//	table=name, foreignPivotKey=col, relatedPivotKey=col,
//	parentKey=col, relatedKey=col, withPivot=a|b, timestamps, as=name
//	                   belongsToMany
//	touch              belongsTo, belongsToMany: saving touches the related models
//	withDefault        belongsTo, hasOne: a new model instead of nil
//	chaperone, inverse=name
//	                   hasOne, hasMany, morphOne, morphMany: link the
//	                   related models back to the parent (chaperone guesses
//	                   the inverse relation's name)
//	withAttributes=col:value|col:value, pendingAttributes
//	                   has and pivot kinds: attributes set on models made
//	                   through the relation, and where conditions unless
//	                   pendingAttributes is set
//	withPivotValue=col:value|...
//	                   pivot kinds: pivot conditions written on attach
//
// Non-pointer fields of the basic types (strings, booleans, integers,
// floats and time.Time) scan through NULL-tolerant destinations that store
// the zero value for NULL; they are pointer conversions, so scanning does
// not allocate for them. Pointer fields scan NULL as nil.
package gen

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/samehelhawary/golara-framework/support/str"
)

// header starts every generated file; files with it are not read.
const header = "// Code generated by golara gen models. DO NOT EDIT."

// DefaultOutput is the generated file name.
const DefaultOutput = "zz_generated_models.go"

// directive marks a model type.
const directive = "//golara:model"

// strataPath is the import path of the strata package.
const strataPath = "github.com/samehelhawary/golara-framework/database/strata"

// Options configures Generate.
type Options struct {
	// Output is the file name written in the package directory;
	// DefaultOutput when empty.
	Output string
}

// Generate writes the generated file for the Go package in dir. When the
// package has no model, an existing generated file is removed. It returns
// the names of the models it generated code for.
func Generate(dir string, opts Options) ([]string, error) {
	out := opts.Output
	if out == "" {
		out = DefaultOutput
	}
	src, models, err := Render(dir, out)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, out)
	if src == nil {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("gen: %w", err)
		}
		return nil, nil
	}
	if err := os.WriteFile(path, src, 0o644); err != nil { //nolint:gosec // generated source is meant to be readable
		return nil, fmt.Errorf("gen: %w", err)
	}
	return models, nil
}

// Render returns the generated source for the package in dir (nil when it
// has no model) and the model names. Files named output, earlier
// generated files and test files are not read.
func Render(dir, output string) ([]byte, []string, error) {
	p, err := load(dir, output)
	if err != nil {
		return nil, nil, err
	}
	var models []*model
	for _, d := range p.decls {
		if d.directive == "" {
			continue
		}
		m, err := p.model(d)
		if err != nil {
			return nil, nil, err
		}
		models = append(models, m)
	}
	if len(models) == 0 {
		return nil, nil, nil
	}
	src, err := render(p.name, models)
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, len(models))
	for i, m := range models {
		names[i] = m.name
	}
	return src, names, nil
}

// --- loading ---------------------------------------------------------------

type pkgInfo struct {
	name    string
	fset    *token.FileSet
	decls   []*decl
	byKey   map[string]*decl
	named   map[string]namedType // non-struct type declarations
	scanner map[string]bool      // types declaring a Scan method
	valuer  map[string]bool      // types declaring a Value method
	// methods holds the methods each type of the package declares.
	methods map[string]map[string]*ast.FuncDecl
}

// hasMethod reports whether type name declares method.
func (p *pkgInfo) hasMethod(name, method string) bool {
	_, ok := p.methods[name][method]
	return ok
}

// namedType is a non-struct type declaration, such as type Role string.
type namedType struct {
	typ     ast.Expr
	imports map[string]string
}

// decl is a struct type declaration of the package.
type decl struct {
	spec      *ast.TypeSpec
	st        *ast.StructType
	imports   map[string]string // local name -> import path
	directive string            // the //golara:model line, or ""
}

func load(dir, output string) (*pkgInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("gen: %w", err)
	}
	var files []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || n == output {
			continue
		}
		files = append(files, n)
	}
	slices.Sort(files)
	p := &pkgInfo{fset: token.NewFileSet(), byKey: map[string]*decl{}, named: map[string]namedType{}, scanner: map[string]bool{}, valuer: map[string]bool{}, methods: map[string]map[string]*ast.FuncDecl{}}
	for _, n := range files {
		path := filepath.Join(dir, n)
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("gen: %w", err)
		}
		if bytes.HasPrefix(src, []byte(header)) {
			continue // an earlier output, possibly under another name
		}
		f, err := parser.ParseFile(p.fset, path, src, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("gen: %w", err)
		}
		if p.name == "" {
			p.name = f.Name.Name
		} else if p.name != f.Name.Name {
			return nil, fmt.Errorf("gen: %s: package %s, expected %s", n, f.Name.Name, p.name)
		}
		imports := fileImports(f)
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				if name := recvName(fd); name != "" {
					if p.methods[name] == nil {
						p.methods[name] = map[string]*ast.FuncDecl{}
					}
					p.methods[name][fd.Name.Name] = fd
				}
				if name := recvName(fd); name != "" && fd.Name.Name == "Scan" {
					p.scanner[name] = true
				} else if name != "" && fd.Name.Name == "Value" {
					p.valuer[name] = true
				}
				continue
			}
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, s := range gd.Specs {
				ts := s.(*ast.TypeSpec)
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					if ts.TypeParams == nil {
						p.named[ts.Name.Name] = namedType{typ: ts.Type, imports: imports}
					}
					if dir := findDirective(ts.Doc, gd.Doc, len(gd.Specs)); dir != "" {
						return nil, p.errorf(ts.Pos(), "%s is marked %s but is not a struct", ts.Name.Name, directive)
					}
					continue
				}
				dc := &decl{spec: ts, st: st, imports: imports, directive: findDirective(ts.Doc, gd.Doc, len(gd.Specs))}
				if dc.directive != "" && ts.TypeParams != nil {
					return nil, p.errorf(ts.Pos(), "%s is marked %s but is generic", ts.Name.Name, directive)
				}
				p.decls = append(p.decls, dc)
				p.byKey[ts.Name.Name] = dc
			}
		}
	}
	if p.name == "" {
		return nil, fmt.Errorf("gen: no Go files in %s", dir)
	}
	return p, nil
}

func (p *pkgInfo) errorf(pos token.Pos, format string, args ...any) error {
	position := p.fset.Position(pos)
	return fmt.Errorf("gen: %s:%d: %s", filepath.Base(position.Filename), position.Line, fmt.Sprintf(format, args...))
}

// recvName is the receiver type name of a method, or "".
func recvName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) != 1 {
		return ""
	}
	t := fd.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func fileImports(f *ast.File) map[string]string {
	out := map[string]string{}
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		name := path[strings.LastIndex(path, "/")+1:]
		if im.Name != nil {
			name = im.Name.Name
		}
		out[name] = path
	}
	return out
}

// findDirective returns the //golara:model line of a type spec's own doc
// comment, or of its declaration's doc when the declaration has one spec.
func findDirective(spec, gen *ast.CommentGroup, specs int) string {
	if d := directiveIn(spec); d != "" {
		return d
	}
	if specs == 1 {
		return directiveIn(gen)
	}
	return ""
}

func directiveIn(g *ast.CommentGroup) string {
	if g == nil {
		return ""
	}
	for _, c := range g.List {
		if c.Text == directive || strings.HasPrefix(c.Text, directive+" ") || strings.HasPrefix(c.Text, directive+"\t") {
			return c.Text
		}
	}
	return ""
}

// --- models ----------------------------------------------------------------

type model struct {
	name         string
	table        string
	connection   string
	key          string
	keyType      string
	incrementing bool
	timestamps   bool
	createdAt    string
	updatedAt    string
	track        bool
	columns      []column
	// softDelete is the soft-delete column, or "".
	softDelete string
	// uniqueIDs is the unique ID kind ("uuid", "uuid4", "ulid") or "".
	uniqueIDs string
	// uniqueIDColumns are the columns that receive unique IDs.
	uniqueIDColumns []string
	// unguarded disables the default Guarded = ["*"].
	unguarded bool
	// relations are the model's relations, in field order.
	relations []relation
	// imports are the packages of related types, by local name.
	imports map[string]string
	// hidden, visible and appends are the serialization keys of the
	// options (the tags add to hidden and visible); dateFormat is the
	// dateformat option; noJSON is the nojson option.
	hidden, visible, appends []string
	dateFormat               string
	noJSON                   bool
}

type column struct {
	name  string // database column
	field string // Go field name, for the constants
	path  string // selector from the receiver: "Name", "Address.City"
	adapt string // NULL-tolerant destination kind ("string", "int64"...), or ""
	// convert is the basic type Value converts a named field type to
	// (type Role string → string), so dirty checks compare plain values
	// and drivers get them without reflection; "" returns the field as is.
	convert string
	// fillable and guarded are set by the fillable:"" and guarded:"" tags.
	fillable, guarded bool
	// readonly is set by the readonly:"" tag.
	readonly bool
	// hidden and visible are set by the hidden:"" and visible:"" tags,
	// format by format:"layout".
	hidden, visible bool
	format          string
	// json is how the generated AppendJSON writes the field (jsonString,
	// jsonTime...); ptr is set for pointer fields and named for named
	// types, which convert to the basic type.
	json  string
	ptr   bool
	named bool
	// timeLike is set for time.Time and strata.Date fields and their
	// pointers, which take a format.
	timeLike bool
	// assignPtr is set for a pointer to a type strata's own conversions
	// cannot allocate without reflection (a nullable custom cast,
	// Discount *Money): the generated Assign handles it.
	assignPtr bool
}

func (p *pkgInfo) model(d *decl) (*model, error) {
	name := d.spec.Name.Name
	m := &model{
		name:         name,
		table:        str.Snake(str.PluralStudly(name)),
		key:          "id",
		keyType:      "int",
		incrementing: true,
		timestamps:   true,
		createdAt:    "created_at",
		updatedAt:    "updated_at",
		track:        true,
	}
	if err := m.options(strings.TrimSpace(strings.TrimPrefix(d.directive, directive))); err != nil {
		return nil, p.errorf(d.spec.Pos(), "%s: %v", name, err)
	}
	w := walker{p: p, seen: map[string]bool{name: true}}
	if err := w.fields(d, ""); err != nil {
		return nil, err
	}
	if !w.hasModel {
		return nil, p.errorf(d.spec.Pos(), "%s must embed strata.Model (or strata.IDModel)", name)
	}
	m.columns = w.columns
	m.relations = w.relations
	m.imports = w.imports
	seen := map[string]bool{}
	for _, c := range m.columns {
		if seen[c.name] {
			return nil, p.errorf(d.spec.Pos(), "%s: column %q is declared twice", name, c.name)
		}
		seen[c.name] = true
	}
	if !seen[m.key] {
		return nil, p.errorf(d.spec.Pos(), "%s: primary key column %q is not a field; embed strata.IDModel, add a field tagged db:%q or set key=", name, m.key, m.key)
	}
	if m.timestamps {
		for _, c := range []string{m.createdAt, m.updatedAt} {
			if c != "" && !seen[c] {
				return nil, p.errorf(d.spec.Pos(), "%s: timestamp column %q is not a field; embed strata.IDModel, add the field, or use notimestamps / %s=", name, c, timestampOption(c, m))
			}
		}
	}
	if err := m.lifecycle(&w, seen); err != nil {
		return nil, p.errorf(d.spec.Pos(), "%s: %v", name, err)
	}
	if err := p.serialization(m); err != nil {
		return nil, p.errorf(d.spec.Pos(), "%s: %v", name, err)
	}
	return m, nil
}

// serialization checks the JSON settings of m: formats on time fields,
// appends naming methods of the model, and a MarshalJSON of the model's
// own only with nojson.
func (p *pkgInfo) serialization(m *model) error {
	for _, c := range m.columns {
		if c.format != "" && !c.timeLike {
			return fmt.Errorf("format:%q on column %q: only time.Time and strata.Date fields take a format", c.format, c.name)
		}
		if c.hidden && c.visible {
			return fmt.Errorf("column %q is tagged both hidden and visible", c.name)
		}
	}
	for _, a := range m.appends {
		method := appendMethod(a)
		fd, ok := p.methods[m.name][method]
		if !ok {
			return fmt.Errorf("append %q: %s has no method %s", a, m.name, method)
		}
		if fd.Type.Params.NumFields() != 0 || fd.Type.Results.NumFields() != 1 || fd.Type.TypeParams != nil {
			return fmt.Errorf("append %q: method %s must take no arguments and return one value", a, method)
		}
	}
	if !m.noJSON && p.hasMethod(m.name, "MarshalJSON") {
		return fmt.Errorf("%s declares MarshalJSON; set the nojson option", m.name)
	}
	return nil
}

// appendMethod is the method an append key calls: full_name calls
// FullName.
func appendMethod(key string) string { return str.Studly(key) }

// lifecycle settles the soft-delete, unique ID and mass-assignment
// settings from the embedded types, the options and the field tags.
func (m *model) lifecycle(w *walker, seen map[string]bool) error {
	if m.softDelete == "" && w.softDeletes {
		m.softDelete = "deleted_at"
	}
	if m.softDelete != "" && !seen[m.softDelete] {
		return fmt.Errorf("soft-delete column %q is not a field; embed strata.SoftDeletes or add the field", m.softDelete)
	}
	if m.uniqueIDs == "" {
		m.uniqueIDs = w.uniqueIDs
	}
	if len(m.uniqueIDColumns) > 0 && m.uniqueIDs == "" {
		return fmt.Errorf("option uniqueids needs uuid, uuid4 or ulid")
	}
	if m.uniqueIDs != "" {
		if len(m.uniqueIDColumns) == 0 {
			m.uniqueIDColumns = []string{m.key}
		}
		for _, c := range m.uniqueIDColumns {
			if !seen[c] {
				return fmt.Errorf("unique ID column %q is not a field", c)
			}
			if c == m.key {
				// The source framework's HasUniqueStringIds: a unique
				// string key is not incrementing.
				m.keyType = "string"
				m.incrementing = false
			}
		}
	}
	var guarded bool
	for _, c := range m.columns {
		guarded = guarded || c.guarded
		if err := m.checkReadOnly(c); err != nil {
			return err
		}
	}
	if m.unguarded && guarded {
		return fmt.Errorf("option unguarded conflicts with guarded:\"\" tags")
	}
	return nil
}

// checkReadOnly refuses read-only columns the runtime has to write.
func (m *model) checkReadOnly(c column) error {
	if !c.readonly {
		return nil
	}
	if c.fillable || c.guarded {
		return fmt.Errorf("read-only column %q cannot be tagged fillable or guarded", c.name)
	}
	role := ""
	switch {
	case c.name == m.key:
		role = "the primary key"
	case m.timestamps && (c.name == m.createdAt || c.name == m.updatedAt):
		role = "a timestamp column"
	case c.name == m.softDelete:
		role = "the soft-delete column"
	case slices.Contains(m.uniqueIDColumns, c.name):
		role = "a unique ID column"
	default:
		return nil
	}
	return fmt.Errorf("read-only column %q is %s, which strata writes", c.name, role)
}

func timestampOption(col string, m *model) string {
	if col == m.createdAt {
		return "created_at"
	}
	return "updated_at"
}

func (m *model) options(s string) error {
	opts, err := splitOptions(s)
	if err != nil {
		return err
	}
	for _, opt := range opts {
		key, value, hasValue := strings.Cut(opt, "=")
		valued := func() error {
			if !hasValue {
				return fmt.Errorf("option %s needs a value (%s=...)", key, key)
			}
			return nil
		}
		switch key {
		case "table", "connection", "key", "keytype":
			if err := valued(); err != nil {
				return err
			}
			if value == "" {
				return fmt.Errorf("option %s needs a value", key)
			}
			switch key {
			case "table":
				m.table = value
			case "connection":
				m.connection = value
			case "key":
				m.key = value
			case "keytype":
				if value != "int" && value != "string" {
					return fmt.Errorf("keytype must be int or string, not %q", value)
				}
				m.keyType = value
				if value == "string" {
					m.incrementing = false
				}
			}
		case "created_at", "updated_at":
			if err := valued(); err != nil {
				return err
			}
			if key == "created_at" {
				m.createdAt = value
			} else {
				m.updatedAt = value
			}
		case "softdeletes":
			if err := valued(); err != nil {
				return err
			}
			if value == "" {
				return fmt.Errorf("option %s needs a value", key)
			}
			m.softDelete = value
		case "uniqueids":
			if err := valued(); err != nil {
				return err
			}
			for c := range strings.SplitSeq(value, ",") {
				if c = strings.TrimSpace(c); c != "" {
					m.uniqueIDColumns = append(m.uniqueIDColumns, c)
				}
			}
			if len(m.uniqueIDColumns) == 0 {
				return fmt.Errorf("option %s needs a value", key)
			}
		case "hidden", "visible", "appends":
			if err := valued(); err != nil {
				return err
			}
			var keys []string
			for k := range strings.SplitSeq(value, "|") {
				if k = strings.TrimSpace(k); k != "" {
					keys = append(keys, k)
				}
			}
			if len(keys) == 0 {
				return fmt.Errorf("option %s needs a value", key)
			}
			switch key {
			case "hidden":
				m.hidden = append(m.hidden, keys...)
			case "visible":
				m.visible = append(m.visible, keys...)
			default:
				m.appends = append(m.appends, keys...)
			}
		case "dateformat":
			if err := valued(); err != nil {
				return err
			}
			if value == "" {
				return fmt.Errorf("option %s needs a value", key)
			}
			m.dateFormat = value
		case "nojson":
			if hasValue {
				return fmt.Errorf("option %s takes no value", key)
			}
			m.noJSON = true
		case "noincrement", "notimestamps", "notrack", "uuid", "uuid4", "ulid", "unguarded":
			if hasValue {
				return fmt.Errorf("option %s takes no value", key)
			}
			switch key {
			case "noincrement":
				m.incrementing = false
			case "notimestamps":
				m.timestamps = false
			case "notrack":
				m.track = false
			case "unguarded":
				m.unguarded = true
			default:
				if m.uniqueIDs != "" && m.uniqueIDs != key {
					return fmt.Errorf("options %s and %s conflict", m.uniqueIDs, key)
				}
				m.uniqueIDs = key
			}
		default:
			return fmt.Errorf("unknown option %q", opt)
		}
	}
	if m.timestamps && m.createdAt == "" && m.updatedAt == "" {
		m.timestamps = false
	}
	return nil
}

// walker collects the columns of a model, flattening embedded structs.
type walker struct {
	p        *pkgInfo
	seen     map[string]bool
	columns  []column
	hasModel bool
	// softDeletes is set by an embedded strata.SoftDeletes.
	softDeletes bool
	// uniqueIDs is set by an embedded strata.UUIDModel or ULIDModel.
	uniqueIDs string
	// relations are the fields tagged rel:"...".
	relations []relation
	// imports are the packages of related types from other packages, by
	// local name.
	imports map[string]string
}

func (w *walker) fields(d *decl, prefix string) error {
	for _, f := range d.st.Fields.List {
		tag := ""
		if f.Tag != nil {
			tag, _ = strconv.Unquote(f.Tag.Value)
		}
		if rel, isRel := lookupTag(tag, "rel"); isRel {
			if err := w.relation(d, f, prefix, rel); err != nil {
				return err
			}
			continue
		}
		db, hasDB := lookupTag(tag, "db")
		if db == "-" {
			continue
		}
		_, fillable := lookupTag(tag, "fillable")
		_, guarded := lookupTag(tag, "guarded")
		_, readonly := lookupTag(tag, "readonly")
		_, hidden := lookupTag(tag, "hidden")
		_, visible := lookupTag(tag, "visible")
		format, _ := lookupTag(tag, "format")
		tags := func(c *column) {
			c.fillable, c.guarded, c.readonly = fillable, guarded, readonly
			c.hidden, c.visible, c.format = hidden, visible, format
		}
		if len(f.Names) == 0 { // embedded
			n := len(w.columns)
			if err := w.embedded(d, f, prefix, db, hasDB); err != nil {
				return err
			}
			if hasDB && db != "" && len(w.columns) == n+1 {
				tags(&w.columns[n])
			}
			continue
		}
		for _, n := range f.Names {
			if !n.IsExported() {
				continue
			}
			col := db
			if col == "" {
				col = columnName(n.Name)
			}
			c := w.column(d, col, n.Name, prefix+n.Name, f.Type)
			tags(&c)
			w.columns = append(w.columns, c)
		}
	}
	return nil
}

func (w *walker) embedded(d *decl, f *ast.Field, prefix, db string, hasDB bool) error {
	typ := f.Type
	name := embeddedName(typ)
	if hasDB && db != "" { // stored as one column
		w.columns = append(w.columns, w.column(d, db, name, prefix+name, typ))
		return nil
	}
	if sel, ok := typ.(*ast.SelectorExpr); ok {
		if pkg, ok := sel.X.(*ast.Ident); ok && d.imports[pkg.Name] == strataPath {
			switch sel.Sel.Name {
			case "Model":
				w.hasModel = true
				return nil
			case "IDModel":
				w.hasModel = true
				base := prefix + "IDModel."
				w.columns = append(w.columns,
					column{name: "id", field: "ID", path: base + "ID", adapt: "int64", json: "int64"},
					column{name: "created_at", field: "CreatedAt", path: base + "CreatedAt", adapt: "time", json: "time", timeLike: true},
					column{name: "updated_at", field: "UpdatedAt", path: base + "UpdatedAt", adapt: "time", json: "time", timeLike: true},
				)
				return nil
			case "UUIDModel", "ULIDModel":
				w.hasModel = true
				w.uniqueIDs = "uuid"
				if sel.Sel.Name == "ULIDModel" {
					w.uniqueIDs = "ulid"
				}
				base := prefix + sel.Sel.Name + "."
				w.columns = append(w.columns,
					column{name: "id", field: "ID", path: base + "ID", adapt: "string", json: "string"},
					column{name: "created_at", field: "CreatedAt", path: base + "CreatedAt", adapt: "time", json: "time", timeLike: true},
					column{name: "updated_at", field: "UpdatedAt", path: base + "UpdatedAt", adapt: "time", json: "time", timeLike: true},
				)
				return nil
			case "SoftDeletes":
				w.softDeletes = true
				w.columns = append(w.columns, column{name: "deleted_at", field: "DeletedAt", path: prefix + "SoftDeletes.DeletedAt", json: "time", ptr: true, timeLike: true})
				return nil
			}
		}
	}
	if id, ok := typ.(*ast.Ident); ok {
		if inner, ok := w.p.byKey[id.Name]; ok {
			if w.seen[id.Name] {
				return w.p.errorf(f.Pos(), "embedded struct %s is recursive", id.Name)
			}
			w.seen[id.Name] = true
			defer delete(w.seen, id.Name)
			return w.fields(inner, prefix+id.Name+".")
		}
	}
	return w.p.errorf(f.Pos(), "embedded field %s is not supported: embed strata.Model, strata.IDModel, strata.UUIDModel, strata.ULIDModel, strata.SoftDeletes or a struct of this package, or tag it db:\"column\" to store it as one column", exprString(typ))
}

// columnName is the default column of a field: snake_case that keeps Go
// initialisms together (ID is id, UserID is user_id, HTTPCode is
// http_code), unlike the source framework's Str::snake, which splits every
// capital letter.
func columnName(field string) string {
	var b strings.Builder
	rs := []rune(field)
	for i, r := range rs {
		if unicode.IsUpper(r) && i > 0 {
			prev := rs[i-1]
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func embeddedName(t ast.Expr) string {
	switch t := t.(type) {
	case *ast.StarExpr:
		return embeddedName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return embeddedName(t.X)
	case *ast.IndexListExpr:
		return embeddedName(t.X)
	}
	return ""
}

// basicAdapters maps basic Go types to their NULL-tolerant destination.
var basicAdapters = map[string]string{
	"string": "string", "bool": "bool",
	"int": "int", "int8": "int8", "int16": "int16", "int32": "int32", "int64": "int64",
	"uint": "uint", "uint8": "uint8", "uint16": "uint16", "uint32": "uint32", "uint64": "uint64",
	"float32": "float32", "float64": "float64",
	"byte": "uint8", "rune": "int32",
}

func (w *walker) column(d *decl, name, field, path string, typ ast.Expr) column {
	c := column{name: name, field: field, path: path}
	c.adapt = w.adapter(typ, d.imports, map[string]bool{})
	c.convert = w.conversion(typ, c.adapt)
	w.jsonKind(&c, typ, d.imports)
	c.assignPtr = needsAssign(typ, d.imports)
	return c
}

// needsAssign reports whether a field is a pointer to a type other than
// the basic types, time.Time and byte slices, which strata converts
// itself: a nullable custom cast, assigned through genapi.AssignPointer.
func needsAssign(typ ast.Expr, imports map[string]string) bool {
	s, ok := typ.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch t := s.X.(type) {
	case *ast.Ident:
		_, basic := basicAdapters[t.Name]
		return !basic && t.Name != "any"
	case *ast.SelectorExpr:
		pkg, ok := t.X.(*ast.Ident)
		return !ok || imports[pkg.Name] != "time" || t.Sel.Name != "Time"
	case *ast.IndexExpr, *ast.IndexListExpr:
		return true
	}
	return false
}

// jsonKind sets how the generated AppendJSON writes a field: directly for
// the basic types, time.Time, byte slices, their pointers and named types
// of this package over them that do not marshal themselves; through
// genapi.AppendJSONValue for the others (casts, structs, named types with
// a MarshalJSON or MarshalText method).
func (w *walker) jsonKind(c *column, typ ast.Expr, imports map[string]string) {
	c.json = "value"
	if s, ok := typ.(*ast.StarExpr); ok {
		c.ptr = true
		typ = s.X
	}
	if sel, ok := typ.(*ast.SelectorExpr); ok {
		if pkg, ok := sel.X.(*ast.Ident); ok {
			switch {
			case imports[pkg.Name] == "time" && sel.Sel.Name == "Time":
				c.json, c.timeLike = "time", true
			case imports[pkg.Name] == strataPath && sel.Sel.Name == "Date":
				c.timeLike = true
			}
		}
		return
	}
	if isByteSlice(typ) {
		if !c.ptr {
			c.json = "bytes"
		}
		return
	}
	id, ok := typ.(*ast.Ident)
	if !ok {
		return
	}
	kind := w.adapter(typ, imports, map[string]bool{})
	if kind == "" || kind == "time" {
		return
	}
	if _, basic := basicAdapters[id.Name]; !basic {
		for name, seen := id.Name, map[string]bool{}; !seen[name]; {
			seen[name] = true
			if w.p.hasMethod(name, "MarshalJSON") || w.p.hasMethod(name, "MarshalText") {
				return
			}
			nt, ok := w.p.named[name]
			if !ok {
				break
			}
			next, ok := nt.typ.(*ast.Ident)
			if !ok {
				break
			}
			name = next.Name
		}
		c.named = true
	}
	if kind == "bytes" && c.ptr {
		return
	}
	c.json = kind
}

// conversion returns the basic type a named field type of this package
// converts to for Value: its adapter kind, when no type in the chain
// declares its own Value method. Basic and time types are not converted.
func (w *walker) conversion(typ ast.Expr, adapt string) string {
	id, ok := typ.(*ast.Ident)
	if !ok || adapt == "" || adapt == "time" {
		return ""
	}
	if _, basic := basicAdapters[id.Name]; basic {
		return ""
	}
	for name, seen := id.Name, map[string]bool{}; !seen[name]; {
		seen[name] = true
		if w.p.valuer[name] {
			return ""
		}
		nt, ok := w.p.named[name]
		if !ok {
			break
		}
		next, ok := nt.typ.(*ast.Ident)
		if !ok {
			break
		}
		name = next.Name
	}
	if adapt == "bytes" {
		return "[]byte"
	}
	return adapt
}

// adapter returns the NULL-tolerant destination kind of a field type: the
// basic types, time.Time, and named types of this package over them that
// do not scan themselves (type Role string). Their pointers convert to the
// adapter's pointer because the underlying types are identical.
func (w *walker) adapter(typ ast.Expr, imports map[string]string, seen map[string]bool) string {
	switch t := typ.(type) {
	case *ast.Ident:
		if k, ok := basicAdapters[t.Name]; ok {
			return k
		}
		nt, ok := w.p.named[t.Name]
		if !ok || w.p.scanner[t.Name] || seen[t.Name] {
			return ""
		}
		seen[t.Name] = true
		if isByteSlice(nt.typ) {
			// database/sql scans NULL into *[]byte but not into a named
			// byte slice.
			return "bytes"
		}
		return w.adapter(nt.typ, nt.imports, seen)
	case *ast.SelectorExpr:
		if pkg, ok := t.X.(*ast.Ident); ok && imports[pkg.Name] == "time" && t.Sel.Name == "Time" {
			return "time"
		}
	}
	return ""
}

func isByteSlice(t ast.Expr) bool {
	at, ok := t.(*ast.ArrayType)
	if !ok || at.Len != nil {
		return false
	}
	id, ok := at.Elt.(*ast.Ident)
	return ok && (id.Name == "byte" || id.Name == "uint8")
}

func exprString(t ast.Expr) string {
	var b bytes.Buffer
	_ = format.Node(&b, token.NewFileSet(), t)
	return b.String()
}

// lookupTag returns the value of key in a struct tag, following the
// conventional `key:"value" key2:"value"` syntax, and whether it is set.
func lookupTag(tag, key string) (string, bool) {
	for tag != "" {
		i := 0
		for i < len(tag) && tag[i] == ' ' {
			i++
		}
		tag = tag[i:]
		if tag == "" {
			break
		}
		i = 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 || i+1 >= len(tag) || tag[i] != ':' || tag[i+1] != '"' {
			break
		}
		name := tag[:i]
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			break
		}
		qvalue := tag[:i+1]
		tag = tag[i+1:]
		if name == key {
			v, err := strconv.Unquote(qvalue)
			if err != nil {
				break
			}
			return v, true
		}
	}
	return "", false
}

// splitOptions splits directive options at spaces; a Go-quoted part of an
// option, such as the value of dateformat="2006-01-02 15:04", may hold
// spaces and quotes.
func splitOptions(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	started := false
	for i := 0; i < len(s); {
		switch c := s[i]; c {
		case ' ', '\t':
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
			i++
		case '"', '`':
			j := i + 1
			for j < len(s) && s[j] != c {
				if c == '"' && s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(s) {
				return nil, fmt.Errorf("unterminated quote in options: %s", s[i:])
			}
			v, err := strconv.Unquote(s[i : j+1])
			if err != nil {
				return nil, fmt.Errorf("bad quoted option value %s: %w", s[i:j+1], err)
			}
			cur.WriteString(v)
			started = true
			i = j + 1
		default:
			cur.WriteByte(c)
			started = true
			i++
		}
	}
	if started {
		out = append(out, cur.String())
	}
	return out, nil
}
