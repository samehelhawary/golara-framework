package foundation

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/routing"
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

// Waiter waits for "ok" and outputs its payload.
type Waiter struct{}

func (Waiter) Handle(run *workflow.Run) error {
	tok, err := run.NewToken("ok")
	if err != nil {
		return err
	}
	if err := run.Do("link", func(ctx context.Context) error {
		u, err := workflow.ResumeURL(ctx, tok)
		waiterURL = u
		return err
	}); err != nil {
		return err
	}
	v, err := workflow.WaitFor[string](run, "ok")
	if err != nil {
		return err
	}
	return run.SetOutput(v)
}

var waiterURL string

func TestWorkflowResumeRoute(t *testing.T) {
	old := workflow.Default()
	t.Cleanup(func() { workflow.SetDefault(old) })
	// Registered here, not in init, so the other tests' applications
	// have no workflows and no resume route.
	workflow.Register[Waiter]("foundation.waiter")
	t.Cleanup(func() { workflow.Unregister("foundation.waiter") })
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithRouting(func(r *routing.Router) {}).
		WithEnvLookup(bridgeEnv(map[string]string{"APP_ENV": "testing", "APP_URL": "https://flows.test", "QUEUE_CONNECTION": "sync"})))
	ctx := context.Background()
	id, err := workflow.Start(ctx, Waiter{})
	if err != nil {
		t.Fatal(err)
	}
	// The sync queue advanced the run in Start, and does on a resume:
	// waits without a timeout need no delayed job.
	if !strings.HasPrefix(waiterURL, "https://flows.test/_workflow/resume/"+id+".") {
		t.Fatalf("resume URL %q", waiterURL)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(stdhttp.MethodPost, strings.TrimPrefix(waiterURL, "https://flows.test"), strings.NewReader(`"yes"`))
	app.Handler().ServeHTTP(w, req)
	if w.Code != 202 {
		t.Fatalf("resume: %d %s", w.Code, w.Body)
	}
	if info, _ := workflow.Find(ctx, id); info.Status != workflow.StatusCompleted || string(info.Output) != `"yes"` {
		t.Fatalf("%+v", info.RunRecord)
	}
}
