package cli

import (
	"encoding/json"
	"testing"
)

func TestLspDirectives(t *testing.T) {
	out, err := runErr("lsp", "--directives")
	if err != nil {
		t.Fatal(err)
	}
	var list []struct {
		Name, Kind, Args, End string
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	seen := map[string]bool{}
	for _, d := range list {
		seen[d.Name] = true
	}
	for _, name := range []string{"if", "endif", "foreach", "props", "csrf", "auth", "can", "verbatim"} {
		if !seen[name] {
			t.Errorf("@%s is missing from %d directives", name, len(list))
		}
	}
}

func TestLspWithoutFlagFails(t *testing.T) {
	if _, err := runErr("lsp"); err == nil {
		t.Fatal("want an error until the server exists")
	}
}
