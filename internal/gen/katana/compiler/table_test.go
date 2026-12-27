package compiler

import "testing"

func TestDirectivesListsTheTable(t *testing.T) {
	list := Directives()
	if len(list) != len(directives) {
		t.Fatalf("Directives() has %d entries, the table %d", len(list), len(directives))
	}
	byName := map[string]DirectiveInfo{}
	for i, d := range list {
		if i > 0 && list[i-1].Name >= d.Name {
			t.Fatalf("not sorted at %q", d.Name)
		}
		if d.Kind == "" || d.Args == "" {
			t.Fatalf("%q has no kind or args: %+v", d.Name, d)
		}
		byName[d.Name] = d
	}
	if d := byName["if"]; d.Kind != "block" || d.Args != "required" || d.End != "endif" || len(d.Branches) == 0 {
		t.Errorf("@if = %+v", d)
	}
	if d := byName["csrf"]; d.Kind != "inline" || d.Args != "none" {
		t.Errorf("@csrf = %+v", d)
	}
	if d := byName["endforeach"]; d.Kind != "end" {
		t.Errorf("@endforeach = %+v", d)
	}
	if d := byName["verbatim"]; !d.RawBody {
		t.Errorf("@verbatim = %+v", d)
	}
}
