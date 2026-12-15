package foundation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/workflow"
)

func TestWorkflowsAreWired(t *testing.T) {
	old := workflow.Default()
	t.Cleanup(func() { workflow.SetDefault(old) })

	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv))
	if workflow.Default() != app.Workflows() {
		t.Fatal("the application's manager is not the default")
	}
	if _, ok := app.Workflows().Store().(*workflow.Database); !ok {
		t.Errorf("default store %T, want the database store", app.Workflows().Store())
	}

	app = mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(bridgeEnv(map[string]string{"APP_ENV": "testing"})))
	if _, ok := app.Workflows().Store().(*workflow.Memory); !ok {
		t.Errorf("testing store %T, want the memory store", app.Workflows().Store())
	}

	_, err := Configure(UseBasePath(t.TempDir())).WithEnvLookup(bridgeEnv(map[string]string{"WORKFLOW_STORE": "redis"})).Create()
	if err == nil || !strings.Contains(err.Error(), `workflow store "redis"`) {
		t.Errorf("an unknown store: %v", err)
	}
}

func TestMakeWorkflowTables(t *testing.T) {
	old := workflow.Default()
	t.Cleanup(func() { workflow.SetDefault(old) })
	base := t.TempDir()
	app := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(bridgeEnv(map[string]string{"DB_WORKFLOW_PREFIX": "flows"})))
	if out, code := call(t, app, "make:workflow-tables"); code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	files, _ := filepath.Glob(filepath.Join(base, "database", "migrations", "*_create_flows_table.go"))
	if len(files) != 1 {
		t.Fatalf("migrations: %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), `workflow.CreateTables(ctx, s, "flows_")`) || !strings.Contains(string(b), `workflow.DropTables(ctx, s, "flows_")`) {
		t.Errorf("migration:\n%s", b)
	}
	if _, code := call(t, app, "workflow:table"); code == 0 {
		t.Error("a second run wrote another migration")
	}
}
