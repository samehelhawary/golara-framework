package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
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

func TestLspServesStdio(t *testing.T) {
	var out bytes.Buffer
	root := NewRootCmd(&out)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"capabilities":{}}}`
	exit := `{"jsonrpc":"2.0","method":"exit"}`
	root.SetIn(strings.NewReader(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body) + fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(exit), exit)))
	root.SetArgs([]string{"lsp", "--stdio"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"hoverProvider":true`) {
		t.Fatalf("no initialize reply: %s", out.String())
	}
}
