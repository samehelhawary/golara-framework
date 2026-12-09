package foundation

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/str"
)

// resourceCommands returns the API resource commands (make:resource).
func resourceCommands(a *App) []console.Command {
	return []console.Command{&makeResourceCommand{app: a}}
}

type makeResourceCommand struct{ app *App }

func (*makeResourceCommand) Signature() string {
	return `make:resource
		{name : The name of the resource}
		{--f|force : Create the class even if the resource already exists}
		{--j|json-api : Create a JSON:API resource}
		{--c|collection : Create a resource collection}`
}

func (*makeResourceCommand) Description() string { return "Create a new resource" }

// resourceStub is the file make:resource writes, resourceCollectionStub
// the one for a collection. stubs/resource.go.stub and
// stubs/resource-collection.go.stub in the base path replace them;
// {{ package }} and {{ class }} are substituted.
const resourceStub = `package {{ package }}

import (
	"github.com/samehelhawary/golara-framework/http/resource"
)

// {{ class }} transforms values into JSON. Without a transform function
// it writes each value's own JSON (a model's serialization); replace
// any with the model type and nil with a function returning the fields:
//
//	resource.Of(func(c *http.Ctx, m models.Model) resource.Map {
//		return resource.Map{{"id", m.ID}}
//	})
var {{ class }} = resource.Of[any](nil)
`

const resourceCollectionStub = `package {{ package }}

import (
	"github.com/samehelhawary/golara-framework/http/resource"
)

// {{ class }} transforms collections into JSON. Without a fields
// function it writes the transformed items as a list; pass one to add
// keys:
//
//	func(c *http.Ctx, data []any, items []any) resource.Map {
//		return resource.Map{{"data", data}, {"links", resource.Map{{"self", "link-value"}}}}
//	}
var {{ class }} = resource.CollectionOf(resource.Of[any](nil), nil)
`

func (c *makeResourceCommand) Handle(_ context.Context, io *console.IO) error {
	name := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(io.Argument("name")), ".go"), ".php")
	if goKeywords[name] {
		return console.Fail(`The name "%s" is reserved by Go.`, name)
	}
	if !goIdentRe.MatchString(name) {
		return console.Fail(`The name "%s" is not a valid Go type name.`, name)
	}
	collection := io.OptionBool("collection") || strings.HasSuffix(name, "Collection")
	if io.OptionBool("json-api") && !collection {
		return console.Fail("JSON:API resources are not supported yet.")
	}
	kind, stub, custom := "Resource", resourceStub, "resource.go.stub"
	if collection {
		kind, stub, custom = "Resource collection", resourceCollectionStub, "resource-collection.go.stub"
	}
	dir := c.app.BasePath("app", "http", "resources")
	path := filepath.Join(dir, str.Snake(name)+".go")
	if _, err := os.Stat(path); err == nil && !io.OptionBool("force") {
		io.Components().Error(kind + " already exists.")
		return console.Exit(1)
	}
	if b, err := os.ReadFile(c.app.BasePath("stubs", custom)); err == nil {
		stub = string(b)
	}
	content := strings.NewReplacer("{{ package }}", filepath.Base(dir), "{{ class }}", name).Replace(stub)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil { //nolint:gosec // generated source is meant to be readable
		return err
	}
	io.Components().Info(kind + " [" + path + "] created successfully.")
	return nil
}
