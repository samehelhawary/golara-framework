package scaffold_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGeneratedCodeCompiles generates every kind of file into a module
// that uses this repository, and vets it: the stubs must compile against
// the framework's real APIs.
func TestGeneratedCodeCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a module")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed")
	}
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	e.write("go.mod", "module example.com/shop\n\ngo 1.27\n\nrequire github.com/samehelhawary/golara-framework v0.0.0\n\n"+
		"replace github.com/samehelhawary/golara-framework => "+filepath.ToSlash(repo)+"\n")
	if sum, err := os.ReadFile(filepath.Join(repo, "go.sum")); err == nil {
		e.write("go.sum", string(sum))
	}
	// The starter application's bootstrap package, which feature tests use.
	e.write("bootstrap/app.go", "package bootstrap\n\nimport \"github.com/samehelhawary/golara-framework/foundation\"\n\n"+
		"// App configures the application.\nfunc App() *foundation.Builder { return foundation.Configure() }\n")
	e.write("bootstrap/providers.go", "package bootstrap\n\nimport \"github.com/samehelhawary/golara-framework/foundation\"\n\n"+
		"// Providers lists the application's service providers.\nfunc Providers() []foundation.Provider {\n\treturn []foundation.Provider{}\n}\n")
	e.write("app/http/controllers/controller.go", "package controllers\n\n// Controller is the base controller.\ntype Controller struct{}\n")
	e.write("app/models/user.go", "package models\n\nimport \"github.com/samehelhawary/golara-framework/database/strata\"\n\n"+
		"// User is a user.\n//\n//golara:model\ntype User struct{ strata.IDModel }\n")

	for _, c := range [][]string{
		{"make:cast", "Money"}, {"make:cast", "Raw", "--inbound"},
		{"make:channel", "OrderChannel"},
		{"make:class", "Service"}, {"make:class", "Action", "-i"},
		{"make:command", "SendEmails"},
		{"make:component", "Alert", "--test"}, {"make:component", "Forms/Input"}, {"make:component", "Badge", "--inline"},
		{"make:config", "payments"},
		{"make:enum", "Status"}, {"make:enum", "Level", "--int"}, {"make:enum", "Kind", "--string"},
		{"make:event", "OrderShipped"}, {"make:event", "Admin/UserCreated"}, {"make:event", "OrderBroadcast", "--broadcast"},
		{"make:exception", "E1"}, {"make:exception", "E2", "--render"}, {"make:exception", "E3", "--report"},
		{"make:exception", "E4", "--render", "--report"},
		{"make:interface", "Payer"},
		{"make:job", "Ship", "--test"}, {"make:job", "ShipNow", "--sync"}, {"make:job", "ShipMany", "--batched"},
		{"make:job-middleware", "RateLimited"},
		{"make:workflow", "Onboard", "--test"},
		{"make:listener", "L1"}, {"make:listener", "L2", "--queued"},
		{"make:listener", "L3", "--event=OrderShipped"}, {"make:listener", "L4", "--event=Admin/UserCreated", "--queued"},
		{"make:listener", "L5", `--event=Illuminate\Auth\Events\Login`},
		{"make:mail", "M1", "--test"}, {"make:mail", "M2", "--markdown"}, {"make:mail", "M3", "--view"},
		{"make:middleware", "EnsureToken", "--test"},
		{"make:model", "Post", "--all", "--test"}, {"make:model", "Blog/Tag", "-f", "-m", "-c", "-r"},
		{"make:model", "RoleUser", "--pivot"}, {"make:model", "Taggable", "--morph-pivot"},
		{"make:notification", "N1"}, {"make:notification", "N2", "--markdown"},
		{"make:observer", "PostObserver", "--model=Post"}, {"make:observer", "PlainObserver"},
		{"make:policy", "PlainPolicy"}, {"make:policy", "GuardedPolicy", "--model=Post", "--guard=web"},
		{"make:provider", "BillingServiceProvider"},
		{"make:resource", "PostResource"}, {"make:resource", "PostCollection"}, {"make:resource", "PostAPIResource", "--json-api"},
		{"make:rule", "Uppercase"}, {"make:rule", "Required", "--implicit"},
		{"make:scope", "Published"},
		{"make:test", "CheckoutTest"}, {"make:test", "MathTest", "--unit"},
		{"make:trait", "HasUUID"},
		{"make:view", "home", "--test"},
		{"make:controller", "PlainController"}, {"make:controller", "InvokeController", "-i"},
		{"make:controller", "ResController", "-r"}, {"make:controller", "ApiController", "--api"},
		{"make:controller", "PhotoController", "--model=Photo", "--requests"},
		{"make:controller", "PhotoApiController", "--model=Photo", "--api"},
		{"make:controller", "CommentController", "--parent=Photo", "--model=Comment"},
		{"make:controller", "CommentApiController", "--parent=Photo", "--model=Comment", "--api"},
		{"make:controller", "ProfileController", "--singleton"},
		{"make:controller", "ProfileApiController", "--singleton", "--api", "--creatable"},
		{"make:controller", "AddressController", "--parent=Photo", "--model=Comment", "--singleton"},
		{"make:controller", "AddressApiController", "--parent=Photo", "--model=Comment", "--singleton", "--api"},
		{"make:controller", "Admin/UserController", "--model=Blog/Tag"},
		{"make:factory", "UserFactory"},
		{"make:seeder", "DatabaseSeeder"},
		{"make:migration", "create_flights_table"}, {"make:migration", "add_votes_to_users_table"},
	} {
		e.ok(c[0], c[1:]...)
	}

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(goBin, args...) //nolint:gosec // the go tool on a generated module
		cmd.Dir = e.base
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			if args[0] == "mod" {
				t.Skipf("go mod tidy (offline): %v\n%s", err, out)
			}
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	run("mod", "tidy")
	run("vet", "./...")
}
