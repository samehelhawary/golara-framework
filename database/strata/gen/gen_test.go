package gen

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
		t.Errorf("%s mismatch (run go test -update):\n%s", name, got)
	}
}

func TestRenderGolden(t *testing.T) {
	src, models, err := Render(filepath.Join("testdata", "models"), DefaultOutput)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "models", src)
	if got := strings.Join(models, ","); got != "Account,Tag,Doc,Secret,Open,Club,Crest,League,Member,Raw" {
		t.Errorf("models = %s", got)
	}
	again, _, _ := Render(filepath.Join("testdata", "models"), DefaultOutput)
	if !bytes.Equal(src, again) {
		t.Error("output is not deterministic")
	}
	out := string(src)
	for _, want := range []string{
		`AccountColName      = "name"`, `AccountColSettings  = "settings"`,
		"return (*strataNullUint8)(&m.B)", "return (*strataNullInt32)(&m.R)",
		"return &m.Note", "return &m.Payload", "return &m.Settings",
		"return (*strataNullTime)(&m.Stamp)", `Table:        "tags"`, "Timestamps:   false",
		"return (*strataNullInt16)(&m.Kind)", "return (*strataNullBytes)(&m.Blob)", "return &m.Custom",
		"return (*strataNullTime)(&m.When)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(out, "Plain") {
		t.Error("Plain has no directive but got code")
	}
}

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const imp = "import \"github.com/samehelhawary/golara-framework/database/strata\"\n\n"

func renderSrc(t *testing.T, body string) (string, error) {
	t.Helper()
	dir := write(t, map[string]string{"m.go": "package m\n\n" + imp + body})
	src, _, err := Render(dir, DefaultOutput)
	return string(src), err
}

// Source: Model::getTable (snake_case plural of the class basename).
func TestTableNames(t *testing.T) {
	for typ, table := range map[string]string{
		"User": "users", "PostComment": "post_comments", "Person": "people", "Category": "categories",
		// Source: DatabaseEloquentIrregularPluralTest::testItPluralizesTheTableName.
		"IrregularPluralHuman": "irregular_plural_humans", "IrregularPluralMotto": "irregular_plural_mottoes",
		"UserHTTPLog": "user_h_t_t_p_logs", "Sheep": "sheep",
	} {
		src, err := renderSrc(t, "//golara:model\ntype "+typ+" struct {\n\tstrata.IDModel\n}\n")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(src, `Table:        "`+table+`"`) {
			t.Errorf("%s: table not %q:\n%s", typ, table, src)
		}
	}
}

func TestColumnName(t *testing.T) {
	for in, want := range map[string]string{
		"ID": "id", "UserID": "user_id", "HTTPCode": "http_code", "IsAdmin": "is_admin", "UUID": "uuid",
		"Name": "name", "Line2Text": "line2_text", "APIKeyV2": "api_key_v2", "X": "x",
	} {
		if got := columnName(in); got != want {
			t.Errorf("columnName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOptions(t *testing.T) {
	src, err := renderSrc(t, `//golara:model table=x connection=c key=uuid keytype=string created_at=made updated_at= notrack
type M struct {
	strata.Model
	UUID string `+"`db:\"uuid\"`"+`
	Made string `+"`db:\"made\"`"+`
}
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`Table:        "x"`, `Connection:   "c"`, `PrimaryKey:   "uuid"`, "KeyType:      strata.KeyString",
		"Incrementing: false", `CreatedAt:    "made"`, `UpdatedAt:    ""`, "Track:        false"} {
		if !strings.Contains(src, want) {
			t.Errorf("output lacks %q:\n%s", want, src)
		}
	}
	// Both timestamp columns disabled means no timestamps.
	src, err = renderSrc(t, "//golara:model created_at= updated_at= noincrement\ntype M struct {\n\tstrata.Model\n\tID int64\n}\n")
	if err != nil || !strings.Contains(src, "Timestamps:   false") || !strings.Contains(src, "Incrementing: false") {
		t.Errorf("err=%v\n%s", err, src)
	}
}

func TestEmbeddedFlattening(t *testing.T) {
	src, err := renderSrc(t, `type Base struct {
	strata.IDModel
	Tenant int64 `+"`db:\"tenant_id\"`"+`
}
type Geo struct{ City string }
type Other struct{ City string }

//golara:model
type M struct {
	Base
	Geo
	Other `+"`db:\"other\"`"+`
	Home Geo `+"`db:\"-\"`"+`
}
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"return (*strataNullInt64)(&m.Base.IDModel.ID)", "return (*strataNullInt64)(&m.Base.Tenant)",
		"return (*strataNullString)(&m.Geo.City)", "return &m.Other", `MColTenant    = "tenant_id"`, `MColOther     = "other"`} {
		if !strings.Contains(src, want) {
			t.Errorf("output lacks %q:\n%s", want, src)
		}
	}
	// Two fields named City from different embedded structs get path names.
	src, err = renderSrc(t, `type A struct{ City string }
type B struct{ City string `+"`db:\"b_city\"`"+` }

//golara:model
type M struct {
	strata.IDModel
	A
	B
}
`)
	if err != nil || !strings.Contains(src, "MColACity") || !strings.Contains(src, "MColBCity") {
		t.Errorf("err=%v\n%s", err, src)
	}
}

func TestErrors(t *testing.T) {
	for name, body := range map[string]string{
		"no model":         "//golara:model\ntype M struct{ ID int64 }\n",
		"no key":           "//golara:model notimestamps\ntype M struct{ strata.Model; Name string }\n",
		"no timestamps":    "//golara:model\ntype M struct{ strata.Model; ID int64 }\n",
		"duplicate column": "//golara:model\ntype M struct{ strata.IDModel; A string `db:\"id\"` }\n",
		"unknown option":   "//golara:model bogus\ntype M struct{ strata.IDModel }\n",
		"bad keytype":      "//golara:model keytype=uuid\ntype M struct{ strata.IDModel }\n",
		"value needed":     "//golara:model table\ntype M struct{ strata.IDModel }\n",
		"empty value":      "//golara:model table=\ntype M struct{ strata.IDModel }\n",
		"no value allowed": "//golara:model notrack=1\ntype M struct{ strata.IDModel }\n",
		"timestamp value":  "//golara:model created_at\ntype M struct{ strata.IDModel }\n",
		"not a struct":     "//golara:model\ntype M int\n",
		"generic":          "//golara:model\ntype M[T any] struct{ strata.IDModel }\n",
		"foreign embed":    "//golara:model\ntype M struct{ strata.IDModel; strata.State }\n",
		"recursive embed":  "type A struct{ B }\ntype B struct{ A }\n//golara:model\ntype M struct{ strata.IDModel; A }\n",
		"no soft column":   "//golara:model softdeletes=gone\ntype M struct{ strata.IDModel }\n",
		"empty soft":       "//golara:model softdeletes=\ntype M struct{ strata.IDModel }\n",
		"soft no value":    "//golara:model softdeletes\ntype M struct{ strata.IDModel }\n",
		"ids without kind": "//golara:model uniqueids=id\ntype M struct{ strata.IDModel }\n",
		"ids no value":     "//golara:model uniqueids\ntype M struct{ strata.IDModel }\n",
		"ids empty":        "//golara:model uuid uniqueids=,\ntype M struct{ strata.IDModel }\n",
		"ids no column":    "//golara:model uuid uniqueids=nope\ntype M struct{ strata.IDModel }\n",
		"kinds conflict":   "//golara:model uuid ulid\ntype M struct{ strata.IDModel }\n",
		"uuid value":       "//golara:model uuid=1\ntype M struct{ strata.IDModel }\n",
		"unguarded guard":  "//golara:model unguarded\ntype M struct{ strata.IDModel; A string `guarded:\"\"` }\n",
		"readonly fill":    "//golara:model\ntype M struct{ strata.IDModel; A int64 `readonly:\"\" fillable:\"\"` }\n",
		"readonly key":     "//golara:model\ntype M struct{ strata.Model; ID int64 `readonly:\"\"`; CreatedAt, UpdatedAt time.Time }\n",
		"readonly stamp":   "//golara:model\ntype M struct{ strata.Model; ID int64; CreatedAt time.Time `readonly:\"\"`; UpdatedAt time.Time }\n",
		"readonly soft":    "//golara:model softdeletes=gone\ntype M struct{ strata.IDModel; Gone *time.Time `readonly:\"\"` }\n",
		"readonly id col":  "//golara:model uuid uniqueids=ref\ntype M struct{ strata.IDModel; Ref string `readonly:\"\"` }\n",
	} {
		if _, err := renderSrc(t, body); err == nil {
			t.Errorf("%s: expected an error", name)
		} else if !strings.Contains(err.Error(), "m.go:") && name != "unknown option" {
			t.Logf("%s: %v", name, err)
		}
	}
}

func TestLifecycleOptions(t *testing.T) {
	src, err := renderSrc(t, "//golara:model\ntype M struct {\n\tstrata.UUIDModel\n\tstrata.SoftDeletes\n\tName string `fillable:\"\"`\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"KeyType:         strata.KeyString", "Incrementing:    false", "SoftDelete:      MColDeletedAt",
		"UniqueIDs:       strata.UniqueIDUUID", "UniqueIDColumns: []string{MColID}", "Fillable:        []string{MColName}",
		`Guarded:         []string{"*"}`, "return (*strataNullString)(&m.UUIDModel.ID)", "return &m.SoftDeletes.DeletedAt"} {
		if !strings.Contains(src, want) {
			t.Errorf("output lacks %q:\n%s", want, src)
		}
	}
	// A unique ID column that is not the key keeps the integer key.
	src, err = renderSrc(t, "//golara:model ulid uniqueids=ref unguarded\ntype M struct {\n\tstrata.IDModel\n\tRef string\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"KeyType:         strata.KeyInt", "Incrementing:    true", "UniqueIDs:       strata.UniqueIDULID", "UniqueIDColumns: []string{MColRef}"} {
		if !strings.Contains(src, want) {
			t.Errorf("output lacks %q:\n%s", want, src)
		}
	}
	if strings.Contains(src, "Guarded") {
		t.Errorf("unguarded model has Guarded:\n%s", src)
	}
	// Read-only columns, also stored from an embedded struct.
	src, err = renderSrc(t, "type Geo struct{ City string }\n//golara:model\ntype M struct {\n\tstrata.IDModel\n\tPostsCount int64 `readonly:\"\"`\n\tGeo `db:\"geo\" readonly:\"\"`\n}\n")
	if err != nil || !strings.Contains(src, "ReadOnly:     []string{MColPostsCount, MColGeo}") {
		t.Errorf("err=%v\n%s", err, src)
	}
	// A column stored from an embedded struct takes its tags.
	src, err = renderSrc(t, "type Geo struct{ City string }\n//golara:model\ntype M struct {\n\tstrata.IDModel\n\tGeo `db:\"geo\" guarded:\"\"`\n}\n")
	if err != nil || !strings.Contains(src, "Guarded:      []string{MColGeo}") {
		t.Errorf("err=%v\n%s", err, src)
	}
}

func TestSkipsAndRelations(t *testing.T) {
	src, err := renderSrc(t, `//golara:model
type M struct {
	strata.IDModel
	Posts []*M `+"`rel:\"hasMany\"`"+`
	Temp  string `+"`db:\"-\"`"+`
	hidden string
	A, B string
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(src, "MColPosts") || strings.Contains(src, "Temp") || strings.Contains(src, "hidden") {
		t.Errorf("skipped fields in output:\n%s", src)
	}
	// Relations are not columns; they are in MRel.
	if !strings.Contains(src, "Posts *strata.Relation[*M, *M]") || !strings.Contains(src, "[]strata.Relationship[*M]{MRel.Posts}") {
		t.Errorf("relation missing:\n%s", src)
	}
	if !strings.Contains(src, `MColA         = "a"`) || !strings.Contains(src, `MColB         = "b"`) {
		t.Errorf("multi-name field missing:\n%s", src)
	}
}

func TestGenerate(t *testing.T) {
	dir := write(t, map[string]string{
		"m.go":      "package m\n\n" + imp + "//golara:model\ntype M struct{ strata.IDModel }\n",
		"m_test.go": "package m\n\nthis is not parsed\n",
		"old.go":    header + "\n\npackage m\n\nbroken {\n",
	})
	models, err := Generate(dir, Options{})
	if err != nil || len(models) != 1 {
		t.Fatalf("models=%v err=%v", models, err)
	}
	out := filepath.Join(dir, DefaultOutput)
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
	// Regenerating reads past the earlier output; removing the model removes it.
	if err := os.WriteFile(filepath.Join(dir, "m.go"), []byte("package m\n\ntype M struct{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if models, err := Generate(dir, Options{}); err != nil || models != nil {
		t.Fatalf("models=%v err=%v", models, err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Error("stale output was not removed")
	}
	if _, err := Generate(dir, Options{Output: "custom.go"}); err != nil {
		t.Fatal(err)
	}
	// Errors: missing dir, no Go files, mixed packages, parse errors, unwritable output.
	if _, err := Generate(filepath.Join(dir, "missing"), Options{}); err == nil {
		t.Error("missing dir: no error")
	}
	if _, _, err := Render(t.TempDir(), DefaultOutput); err == nil {
		t.Error("empty dir: no error")
	}
	mixed := write(t, map[string]string{"a.go": "package a\n", "b.go": "package b\n"})
	if _, _, err := Render(mixed, DefaultOutput); err == nil {
		t.Error("mixed packages: no error")
	}
	bad := write(t, map[string]string{"a.go": "package a\n\nfunc {\n"})
	if _, _, err := Render(bad, DefaultOutput); err == nil {
		t.Error("parse error: no error")
	}
	ro := write(t, map[string]string{"m.go": "package m\n\n" + imp + "//golara:model\ntype M struct{ strata.IDModel }\n"})
	if err := os.Mkdir(filepath.Join(ro, DefaultOutput), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(ro, Options{}); err == nil {
		t.Error("output is a directory: no error")
	}
}
