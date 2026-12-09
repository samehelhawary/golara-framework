package gen

import (
	"strings"
	"testing"
)

func TestSplitOptions(t *testing.T) {
	for in, want := range map[string]string{
		"":                                     "",
		"a b=1   c":                            "a|b=1|c",
		`dateformat="2006-01-02 15:04" nojson`: "dateformat=2006-01-02 15:04|nojson",
		"x=`a b`":                              "x=a b",
		`q="say \"hi\""`:                       `q=say "hi"`,
		"\ta\t":                                "a",
	} {
		got, err := splitOptions(in)
		if err != nil || strings.Join(got, "|") != want {
			t.Errorf("splitOptions(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{`a="open`, "a=`open", `a="\q"`} {
		if _, err := splitOptions(bad); err == nil {
			t.Errorf("splitOptions(%q): no error", bad)
		}
	}
}

func TestSerializationOptions(t *testing.T) {
	src, err := renderSrc(t, "import \"time\"\n\n//golara:model hidden=id|posts visible=name|id appends=label dateformat=`02/01/2006 15:04`\n"+
		"type M struct {\n\tstrata.IDModel\n\tName string `visible:\"\"`\n\tPin string `hidden:\"\"`\n\tAt *time.Time `format:\"15:04\"`\n\tDay strata.Date `format:\"2006\"`\n}\n\n"+
		"func (m M) Label() string { return m.Name }\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`Hidden:       []string{MColID, "posts", MColPin},`,
		`Visible:      []string{MColName, MColID},`,
		`{Name: "label", Value: func(m *M) any { return m.Label() }},`,
		`DateFormat:  "02/01/2006 15:04",`,
		`DateFormats: map[string]string{MColAt: "15:04", MColDay: "2006"},`,
		`AppendJSON: func(b []byte, m *M, i int, layout string) ([]byte, error) {`,
		"func (m M) MarshalJSON() ([]byte, error) { return strata.MarshalJSON(&m) }",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("output lacks %q:\n%s", want, src)
		}
	}
	src, err = renderSrc(t, "//golara:model nojson\ntype M struct{ strata.IDModel }\n\nfunc (M) MarshalJSON() ([]byte, error) { return nil, nil }\n")
	if err != nil || strings.Contains(src, "MarshalJSON") || strings.Contains(src, "AppendJSON") {
		t.Errorf("nojson: err=%v\n%s", err, src)
	}
}

func TestSerializationErrors(t *testing.T) {
	for name, c := range map[string]struct{ body, msg string }{
		"format on string": {"//golara:model\ntype M struct{ strata.IDModel; A string `format:\"2006\"` }\n", "only time.Time and strata.Date"},
		"hidden visible":   {"//golara:model\ntype M struct{ strata.IDModel; A string `hidden:\"\" visible:\"\"` }\n", "both hidden and visible"},
		"no append method": {"//golara:model appends=full_name\ntype M struct{ strata.IDModel }\n", "has no method FullName"},
		"append signature": {"//golara:model appends=full_name\ntype M struct{ strata.IDModel }\n\nfunc (M) FullName(x int) string { return \"\" }\n", "no arguments and return one value"},
		"own MarshalJSON":  {"//golara:model\ntype M struct{ strata.IDModel }\n\nfunc (M) MarshalJSON() ([]byte, error) { return nil, nil }\n", "set the nojson option"},
		"hidden no value":  {"//golara:model hidden\ntype M struct{ strata.IDModel }\n", "needs a value"},
		"hidden empty":     {"//golara:model hidden=|\ntype M struct{ strata.IDModel }\n", "needs a value"},
		"dateformat empty": {"//golara:model dateformat=\ntype M struct{ strata.IDModel }\n", "needs a value"},
		"dateformat none":  {"//golara:model dateformat\ntype M struct{ strata.IDModel }\n", "needs a value"},
		"nojson value":     {"//golara:model nojson=1\ntype M struct{ strata.IDModel }\n", "takes no value"},
		"bad quote":        {"//golara:model dateformat=\"x\ntype M struct{ strata.IDModel }\n", "unterminated quote"},
	} {
		_, err := renderSrc(t, c.body)
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s: err = %v, want %q", name, err, c.msg)
		}
	}
}

// The AppendJSON cases cover each kind of field.
func TestAppendJSONKinds(t *testing.T) {
	src, err := renderSrc(t, `import "time"

type Level string
type Mood int
func (Mood) MarshalJSON() ([]byte, error) { return nil, nil }
type Blob []byte
type Box struct{ X int }

//golara:model notimestamps
type M struct {
	strata.Model
	ID     int64
	N      int
	U      uint16
	F      float32
	B      bool
	L      Level
	PL     *Level
	Mo     Mood
	Bl     Blob
	PBl    *Blob
	Raw    []byte
	PRaw   *[]byte
	Box    Box
	PBox   *Box
	At     time.Time
	Day    strata.Date
	PDay   *strata.Date
}
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"return strconv.AppendInt(b, m.ID, 10), nil",
		"return strconv.AppendInt(b, int64(m.N), 10), nil",
		"return strconv.AppendUint(b, uint64(m.U), 10), nil",
		"return strata.AppendJSONFloat(b, float64(m.F), 32)",
		"return strconv.AppendBool(b, m.B), nil",
		"return strata.AppendJSONString(b, string(m.L)), nil",
		"return strata.AppendJSONString(b, string(*m.PL)), nil",
		"return strata.AppendJSONValue(b, &m.Mo, layout)",
		"return strata.AppendJSONBytes(b, []byte(m.Bl)), nil",
		"return strata.AppendJSONValue(b, m.PBl, layout)",
		"return strata.AppendJSONBytes(b, []byte(m.Raw)), nil",
		"return strata.AppendJSONValue(b, m.PRaw, layout)",
		"return strata.AppendJSONValue(b, &m.Box, layout)",
		"return strata.AppendJSONValue(b, m.PBox, layout)",
		"return strata.AppendJSONTime(b, m.At, layout), nil",
		"return strata.AppendJSONValue(b, &m.Day, layout)",
		"return strata.AppendJSONValue(b, m.PDay, layout)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	// format is accepted on every time kind.
	if _, err := renderSrc(t, "//golara:model\ntype M struct{ strata.IDModel; A *strata.Date `format:\"2006\"`; B strata.Date `format:\"2006\"` }\n"); err != nil {
		t.Error(err)
	}
}
