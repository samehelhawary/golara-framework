package gen

import (
	"strings"
	"testing"
)

const relModels = `
//golara:model
type Team struct {
	strata.IDModel
}

//golara:model
type Member struct {
	strata.IDModel
	TeamID int64
`

func TestRelationErrors(t *testing.T) {
	for name, tc := range map[string]struct{ field, want string }{
		"unknown kind":    {"X *Team `rel:\"hasSome\"`", `unknown relation kind "hasSome"`},
		"unsupported":     {"X *Team `rel:\"belongsTo,table=t\"`", `option "table" is not supported by belongsTo relations`},
		"flag with value": {"X *Team `rel:\"belongsTo,touch=1\"`", "option touch takes no value"},
		"missing value":   {"X *Team `rel:\"belongsTo,foreignKey=\"`", "option foreignKey needs a value"},
		"one as slice":    {"X []*Team `rel:\"belongsTo\"`", "a belongsTo relation field must be *Related, not []*Team"},
		"many as pointer": {"X *Team `rel:\"hasMany\"`", "a hasMany relation field must be []*Related, not *Team"},
		"array":           {"X [2]Team `rel:\"hasMany\"`", "must be []*Related, not [2]Team"},
		"unexported":      {"x *Team `rel:\"belongsTo\"`", "relation field x must be exported"},
		"embedded":        {"*Team `rel:\"belongsTo\"`", "a rel tag needs a named field"},
		"not a model":     {"X *Plain `rel:\"belongsTo\"`", "related type Plain is not a //golara:model struct"},
		"unknown type":    {"X *Nope `rel:\"belongsTo\"`", "related type Nope is not a //golara:model struct"},
		"not imported":    {"X *other.T `rel:\"belongsTo\"`", "package other of other.T is not imported"},
		"not named":       {"X []*map[string]int `rel:\"hasMany\"`", "related type map[string]int must be a named struct type"},
		"no through":      {"X []*Team `rel:\"hasManyThrough\"`", "hasManyThrough relations need the through=Model option"},
		"bad through":     {"X []*Team `rel:\"hasManyThrough,through=a(\"`", "through=a( is not a type name"},
		"through unknown": {"X []*Team `rel:\"hasManyThrough,through=Nope\"`", "related type Nope is not a //golara:model struct"},
		"no morph name":   {"X []*Team `rel:\"morphMany\"`", "morphMany relations need the name= option"},
		"morphTo type":    {"X *Team `rel:\"morphTo\"`", "a morphTo relation field must be *strata.Morph, not *Team"},
		"morphTo slice":   {"X []*strata.Morph `rel:\"morphTo\"`", "must be *strata.Morph"},
		"morphTo other":   {"X *strata.Model `rel:\"morphTo\"`", "must be *strata.Morph"},
		"morphTo ident":   {"X *Morph `rel:\"morphTo\"`", "must be *strata.Morph"},
		"two of many":     {"X *Team `rel:\"hasOne,latestOfMany,oldestOfMany\"`", "options latestOfMany and oldestOfMany cannot be combined"},
		"bad of many":     {"X *Team `rel:\"hasOne,ofMany=price:avg\"`", "option ofMany needs column:max or column:min"},
		"of many no col":  {"X *Team `rel:\"hasOne,ofMany=max\"`", "option ofMany needs column:max or column:min"},
		"empty latest":    {"X *Team `rel:\"hasOne,latestOfMany=\"`", "option latestOfMany needs a column after ="},
		"of many on many": {"X []*Team `rel:\"hasMany,latestOfMany\"`", `option "latestOfMany" is not supported by hasMany relations`},
		"of many through": {"X []*Team `rel:\"hasManyThrough,through=Member,ofMany=id:max\"`", `option "ofMany" is not supported by hasManyThrough relations`},
		"pending alone":   {"X []*Team `rel:\"hasMany,pendingAttributes\"`", "option pendingAttributes needs withAttributes"},
		"bad attributes":  {"X []*Team `rel:\"hasMany,withAttributes=type\"`", "option withAttributes needs column:value pairs"},
		"chaperone value": {"X []*Team `rel:\"hasMany,chaperone=x\"`", "option chaperone takes no value"},
		"inverse on bt":   {"X *Team `rel:\"belongsTo,inverse=x\"`", `option "inverse" is not supported by belongsTo relations`},
		"morph one many":  {"X []*Team `rel:\"morphOne,name=x\"`", "a morphOne relation field must be *Related"},
		"twice":           {"X *Team `rel:\"belongsTo\"`\n\tx2 int\n\tX2 *Team `rel:\"belongsTo\"`\n\tX3 []*Team `rel:\"hasMany\"`\n\tXx []*Team `rel:\"hasMany\"`\n\tXX []*Team `rel:\"hasMany\"`", "relation xx is declared twice"},
	} {
		t.Run(name, func(t *testing.T) {
			body := relModels + "\t" + tc.field + "\n}\n\ntype Plain struct{}\n"
			_, err := renderSrc(t, body)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRelationImports(t *testing.T) {
	dir := write(t, map[string]string{"m.go": `package m

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	shop "example.com/shop/models"
	time "example.com/clock"
)

//golara:model
type A struct {
	strata.IDModel
	X *shop.Customer ` + "`rel:\"belongsTo\"`" + `
}
`, "n.go": `package m

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	"example.com/models"
	shop "example.com/other"
)

//golara:model
type B struct {
	strata.IDModel
	Y []*models.Thing ` + "`rel:\"hasMany\"`" + `
}
`})
	src, _, err := Render(dir, DefaultOutput)
	if err != nil {
		t.Fatal(err)
	}
	out := string(src)
	for _, want := range []string{"\t\"example.com/models\"\n", "\tshop \"example.com/shop/models\"\n", "[]strata.Relationship[*B]{BRel.Y}"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	// A package name the generated file uses itself is refused.
	reserved := write(t, map[string]string{"m.go": `package m

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	time "example.com/clock"
)

//golara:model
type A struct {
	strata.IDModel
	X *time.Customer ` + "`rel:\"belongsTo\"`" + `
}
`})
	if _, _, err := Render(reserved, DefaultOutput); err == nil || !strings.Contains(err.Error(), "time is used by the generated file") {
		t.Errorf("reserved = %v", err)
	}

	// Two packages under one name in one model are refused.
	clash := write(t, map[string]string{"m.go": `package m

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	shop "example.com/shop/models"
)

//golara:model
type A struct {
	strata.IDModel
	X *shop.Customer ` + "`rel:\"belongsTo\"`" + `
	Inner
}
`, "n.go": `package m

import shop "example.com/other"

type Inner struct {
	Y []*shop.Thing ` + "`rel:\"hasMany\"`" + `
}
`})
	if _, _, err := Render(clash, DefaultOutput); err == nil || !strings.Contains(err.Error(), "package name shop is used for both") {
		t.Errorf("clash = %v", err)
	}
}

func TestRelationInEmbeddedStruct(t *testing.T) {
	src, err := renderSrc(t, relModels+"\tWithTeam\n}\n\ntype WithTeam struct {\n\tTeam *Team `rel:\"belongsTo\"`\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(src, "return &m.WithTeam.Team") {
		t.Errorf("embedded relation path:\n%s", src)
	}
}

func TestLowerFirst(t *testing.T) {
	for in, want := range map[string]string{
		"Posts": "posts", "ProfilePhoto": "profilePhoto", "URLPath": "urlPath", "ID": "id", "X": "x", "IDs": "iDs", "already": "already",
	} {
		if got := lowerFirst(in); got != want {
			t.Errorf("lowerFirst(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAttrLiteral(t *testing.T) {
	for in, want := range map[string]string{
		"true": "true", "null": "nil", "12": "int64(12)", "1.5": "float64(1.5)",
		"featured": `"featured"`, "'12'": `"12"`, "": `""`,
	} {
		if got := attrLiteral(in); got != want {
			t.Errorf("attrLiteral(%q) = %s, want %s", in, got, want)
		}
	}
	r, err := parseRelTag("belongsToMany,withPivotValue=pinned:1|role:admin,withAttributes=x:y")
	if err != nil || len(r.pivotValues) != 2 || r.pivotValues[1].lit != `"admin"` || len(r.attributes) != 1 {
		t.Errorf("parse = %+v, %v", r, err)
	}
}

// Source: DatabaseEloquentBelongsToManyWithAttributesTest (withPivotValue),
// DatabaseEloquentInverseRelationTest (chaperone/inverse options).
func TestRenderRelationAttributes(t *testing.T) {
	src, err := renderSrc(t, `//golara:model
type M struct {
	strata.IDModel
	Kids  []*M `+"`rel:\"hasMany,chaperone,withAttributes=type:kid|age:3\"`"+`
	Tags  []*M `+"`rel:\"belongsToMany,withPivotValue=pinned:true\"`"+`
	First *M  `+"`rel:\"hasOne,inverse=parent,withAttributes=x:null,pendingAttributes\"`"+`
}
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`Chaperone:  true,`, `Attributes: map[string]any{"type": "kid", "age": int64(3)},`,
		`PivotValues: map[string]any{"pinned": true},`, `Inverse:           "parent",`,
		`PendingAttributes: true,`, `map[string]any{"x": nil}`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %s in:\n%s", want, src)
		}
	}
}
