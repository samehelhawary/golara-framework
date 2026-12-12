package jsonschema_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	gen "github.com/samehelhawary/golara-framework/internal/gen/jsonschema"
	"github.com/samehelhawary/golara-framework/jsonschema"
	"github.com/samehelhawary/golara-framework/jsonschema/internal/example"
)

func TestFromStruct(t *testing.T) {
	// Golara addition: schemas generated from //golara:schema structs.
	res, err := gen.Generate(gen.Options{Dir: "internal/example"})
	if err != nil {
		t.Fatal(err)
	}
	if err := gen.Check(res); err != nil {
		t.Fatalf("%v; run go generate ./jsonschema/internal/example", err)
	}
	post, err := jsonschema.FromStruct[example.Post]()
	if err != nil {
		t.Fatal(err)
	}
	s := post.ToSchema()
	req, _ := s.Get("required")
	if got, _ := json.Marshal(req); string(got) != `["id","created_at","title","status","tags","author","Extra","email"]` {
		t.Errorf("required = %s", got)
	}
	if !strings.Contains(post.String(), `"description": "Post is a blog post."`) {
		t.Errorf("schema = %s", post.String())
	}
	// Each call is a fresh schema.
	post.Title("changed")
	if again := jsonschema.MustFromStruct[example.Post](); again.ToSchema().Has("title") {
		t.Error("FromStruct should build a new schema per call")
	}
	rules, err := jsonschema.Rules(jsonschema.MustFromStruct[example.Author]())
	if err != nil {
		t.Fatal(err)
	}
	set, err := rules.Compile()
	if err != nil {
		t.Fatal(err)
	}
	if !set.Validate(context.Background(), map[string]any{"name": "Taylor", "raw": "x"}).Passes() {
		t.Error("a valid author should pass")
	}
	if set.Validate(context.Background(), map[string]any{"raw": "x"}).Passes() {
		t.Error("a missing name should fail")
	}

	type unregistered struct{}
	if _, err := jsonschema.FromStruct[unregistered](); !errors.Is(err, jsonschema.ErrInvalid) || !strings.Contains(err.Error(), "golara gen schemas") {
		t.Errorf("err = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustFromStruct should panic")
		}
	}()
	jsonschema.MustFromStruct[unregistered]()
}

func TestRegister(t *testing.T) {
	type manual struct{}
	jsonschema.Register[manual](func() *jsonschema.ObjectType {
		return jsonschema.Object(jsonschema.P("a", jsonschema.String()))
	})
	if got := jsonschema.MustFromStruct[manual]().String(); !strings.Contains(got, `"a"`) {
		t.Errorf("schema = %s", got)
	}
}

func BenchmarkSerialize(b *testing.B) {
	user := jsonschema.Object(
		jsonschema.P("id", jsonschema.Integer().Min(1).Required()),
		jsonschema.P("name", jsonschema.String().Min(1).Max(50).Required()),
		jsonschema.P("email", jsonschema.String().Format("email").Required()),
		jsonschema.P("age", jsonschema.Integer().Min(0).Max(150)),
		jsonschema.P("score", jsonschema.Number().Min(0).Max(100).MultipleOf(0.5)),
		jsonschema.P("active", jsonschema.Boolean().Default(true)),
		jsonschema.P("role", jsonschema.String().Enum("admin", "editor", "viewer").Nullable()),
		jsonschema.P("tags", jsonschema.Array().Items(jsonschema.String().Max(20)).Max(10).Unique()),
		jsonschema.P("address", jsonschema.Object(
			jsonschema.P("street", jsonschema.String().Required()),
			jsonschema.P("city", jsonschema.String().Required()),
			jsonschema.P("zip", jsonschema.String().Pattern(`^\d{5}$`)),
		).WithoutAdditionalProperties()),
	).Title("User").Description("A user payload")
	b.Run("String", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = user.String()
		}
	})
	b.Run("MarshalJSON", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := user.MarshalJSON(); err != nil {
				b.Fatal(err)
			}
		}
	})
}
