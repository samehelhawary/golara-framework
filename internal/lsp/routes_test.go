package lsp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListRoutesRunsTheApp(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	root := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/app\n\ngo 1.25\n")
	// A log line before the JSON, and a route without a name.
	write("cmd/app/main.go", "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(`booting`)\n"+
		"\tfmt.Println(`[{\"name\":\"home\",\"method\":\"GET|HEAD\",\"uri\":\"/\",\"action\":\"Closure\",\"definition\":\"routes/web.go:4\"},`+\n"+
		"\t\t`{\"name\":null,\"method\":\"POST\",\"uri\":\"/x\",\"action\":\"Closure\",\"definition\":null},`+\n"+
		"\t\t`{\"name\":\"old\",\"method\":\"GET|HEAD\",\"uri\":\"/old\",\"action\":\"Closure\"}]`)\n}\n")
	t.Setenv("GOWORK", "off")
	routes, err := ListRoutes(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 3 || routes[0] != (Route{Name: "home", Method: "GET|HEAD", URI: "/", Action: "Closure", Definition: "routes/web.go:4"}) ||
		routes[1].Name != "" || routes[1].URI != "/x" || routes[2].Definition != "" {
		t.Fatalf("routes = %+v", routes)
	}
	write("cmd/app/main.go", "package main\n\nimport \"os\"\n\nfunc main() { os.Stderr.WriteString(\"no APP_KEY\"); os.Exit(1) }\n")
	if _, err := ListRoutes(context.Background(), root); err == nil || !strings.Contains(err.Error(), "no APP_KEY") {
		t.Fatalf("a failing app: %v", err)
	}
}
