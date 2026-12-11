package console

import (
	"slices"
	"strings"
	"testing"
)

func TestSearchPrompts(t *testing.T) {
	names := func(q string) []string {
		var out []string
		for _, n := range []string{"John", "Jane", "Sally"} {
			if q != "" && strings.Contains(n, q) {
				out = append(out, n)
			}
		}
		return out
	}
	f := NewFakePrompter().
		ExpectQuestion("Name?", "J").ExpectChoice("Name?", "Jane", "John", "Jane").
		ExpectQuestion("Names?", "a").ExpectMultiChoice("Names?", []string{"Jane", "Sally"}, "Jane", "Sally").
		ExpectQuestion("Nothing?", "zzz")
	io := &IO{prompter: f}
	if got, err := io.Search("Name?", names); err != nil || got != "Jane" {
		t.Fatalf("Search = %q %v", got, err)
	}
	if got, err := io.MultiSearch("Names?", names); err != nil || !slices.Equal(got, []string{"Jane", "Sally"}) {
		t.Fatalf("MultiSearch = %q %v", got, err)
	}
	if got, err := io.Search("Nothing?", names); err != nil || got != "" {
		t.Fatalf("empty Search = %q %v", got, err)
	}
	if err := f.Verify(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Search("Unknown?", names); err == nil {
		t.Error("unexpected question should fail")
	}
	if _, err := io.MultiSearch("Unknown?", names); err == nil {
		t.Error("unexpected question should fail")
	}
	f.ExpectQuestion("Again?", "zzz")
	if got, err := io.MultiSearch("Again?", names); err != nil || got != nil {
		t.Errorf("empty MultiSearch = %q %v", got, err)
	}
}
