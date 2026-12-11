package foundation

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Source: ResourceMakeCommand (make:resource, --collection, the
// "Collection" suffix, --force, custom stubs).
func TestMakeResource(t *testing.T) {
	app, base := seedApp(t)
	dir := filepath.Join(base, "app", "http", "resources")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), name, b, 0); err != nil {
			t.Errorf("%s does not parse: %v", name, err)
		}
		return string(b)
	}

	out, code := call(t, app, "make:resource UserResource")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	wantContains(t, out, "Resource ["+filepath.Join("app", "http", "resources", "user_resource.go")+"] created successfully.")
	if got := read("user_resource.go"); !strings.HasPrefix(got, "package resources\n") ||
		!strings.Contains(got, "var UserResource = resource.Of[any](nil)") {
		t.Errorf("resource = %s", got)
	}

	out, code = call(t, app, "make:resource UserResource")
	if code != 0 {
		t.Errorf("existing: exit %d", code)
	}
	wantContains(t, out, "Resource already exists.")
	if out, code := call(t, app, "make:resource UserResource --force"); code != 0 {
		t.Errorf("--force: exit %d: %s", code, out)
	}

	for line, file := range map[string]string{
		"make:resource UserCollection":                   "user_collection.go",
		"make:resource Users -c":                         "users.go",
		"make:resource Posts.go --json-api --collection": "posts.go",
	} {
		out, code := call(t, app, line)
		if code != 0 {
			t.Fatalf("%s: exit %d: %s", line, code, out)
		}
		wantContains(t, out, "Resource collection [")
		if got := read(file); !strings.Contains(got, "resource.CollectionOf(resource.Of[any](nil), nil)") {
			t.Errorf("%s: collection = %s", line, got)
		}
	}
	out, code = call(t, app, "make:resource UserCollection")
	if code != 0 {
		t.Errorf("existing collection: exit %d", code)
	}
	wantContains(t, out, "Resource collection already exists.")

	writeFile(t, filepath.Join(base, "stubs", "resource.go.stub"), "package {{ package }} // {{ class }}\n")
	if out, code := call(t, app, "make:resource PostResource"); code != 0 {
		t.Fatalf("custom stub: exit %d: %s", code, out)
	}
	if got := read("post_resource.go"); got != "package resources // PostResource\n" {
		t.Errorf("custom stub = %q", got)
	}

	if out, code := call(t, app, "make:resource Item --json-api"); code != 0 {
		t.Errorf("--json-api: exit %d: %s", code, out)
	} else if got := read("item.go"); !strings.Contains(got, "resource.JSONAPI[any](nil)") {
		t.Errorf("--json-api = %s", got)
	}

	for line, want := range map[string]string{
		"make:resource func": `The name "func" is reserved by Go.`,
		"make:resource 9Bad": `The name "9Bad" is not a valid Go type name.`,
	} {
		out, code := call(t, app, line)
		if code == 0 {
			t.Errorf("%s: exit 0", line)
		}
		wantContains(t, out, want)
	}
}
