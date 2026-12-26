package compiler

import (
	"reflect"
	"testing"
)

func TestTemplateProps(t *testing.T) {
	props, err := TemplateProps("card.katana.html", []byte("@props(idea *models.Idea, active bool = false, userId int)\n<div></div>"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Prop{{"idea", "*models.Idea", ""}, {"active", "bool", "false"}, {"userId", "int", ""}}
	if !reflect.DeepEqual(props, want) {
		t.Errorf("props = %#v", props)
	}
	if props, err := TemplateProps("a.katana.html", []byte("<p>no props</p>")); err != nil || props != nil {
		t.Errorf("no props: %v %v", props, err)
	}
	if _, err := TemplateProps("a.katana.html", []byte("@if(")); err == nil {
		t.Error("want a parse error")
	}
}

func TestComponentTag(t *testing.T) {
	for rel, want := range map[string]string{
		"components/idea/card.katana.html":   "idea.card",
		"components/alert/index.katana.html": "alert",
		"components/alert/alert.katana.html": "alert",
		"components/modal.katana.html":       "modal",
		"components/forms/field.katana.html": "forms.field",
	} {
		if got, ok := ComponentTag(rel); !ok || got != want {
			t.Errorf("ComponentTag(%q) = %q, %v; want %q", rel, got, ok, want)
		}
	}
	if _, ok := ComponentTag("ideas/index.katana.html"); ok {
		t.Error("ideas/index is not a component")
	}
}

func TestComponentTemplatesMatchTheCompiler(t *testing.T) {
	got := ComponentTemplates("idea.card")
	want := []string{"components/idea/card.katana.html", "components/idea/card/index.katana.html", "components/idea/card/card.katana.html"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	// Each candidate round-trips through ComponentTag.
	for _, rel := range got {
		if name, _ := ComponentTag(rel); name != "idea.card" {
			t.Errorf("%s → %q", rel, name)
		}
	}
	if GeneratedFile("ideas.show") != "zz_ideas_show.katana.go" {
		t.Error("GeneratedFile")
	}
	if AttributeName("userId") != "user-id" || AttributeName("title") != "title" {
		t.Error("AttributeName")
	}
}
