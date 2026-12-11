package foundation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata"
)

// fakePrunable returns a prunable model that prunes total rows in two
// progress steps, or fails.
func fakePrunable(name string, total int64, fail bool, pruned *[]string) strata.PrunableModel {
	return strata.PrunableModel{
		Name: name,
		Prune: func(_ context.Context, chunk int, progress func(int64)) (int64, error) {
			*pruned = append(*pruned, name)
			if fail {
				return 0, errors.New("prune " + name + " failed")
			}
			if total > 0 {
				progress(total / 2)
				progress(total)
			}
			_ = chunk
			return total, nil
		},
		Count: func(context.Context) (int64, error) { return total, nil },
	}
}

// Source: Illuminate\Tests\Database\PruneCommandTest
func TestModelPrune(t *testing.T) {
	app, _ := seedApp(t)
	var pruned []string
	prev := prunableModels
	t.Cleanup(func() { prunableModels = prev })
	prunableModels = func() []strata.PrunableModel {
		return []strata.PrunableModel{fakePrunable("Post", 10, false, &pruned), fakePrunable("Log", 0, false, &pruned)}
	}

	out, code := call(t, app, "model:prune")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	wantContains(t, out, "Pruning [Post] records.", "Post", "5 records", "10 records", "No prunable [Log] records found.")

	pruned = nil
	if out, code := call(t, app, "model:prune --model=Log"); code != 0 || strings.Contains(out, "Post") || len(pruned) != 1 {
		t.Errorf("--model: exit %d, pruned %v: %s", code, pruned, out)
	}
	pruned = nil
	if out, code := call(t, app, "model:prune --except=Log --except=Post"); code != 0 || len(pruned) != 0 {
		t.Errorf("--except: exit %d, pruned %v: %s", code, pruned, out)
	} else {
		wantContains(t, out, "No prunable models found.")
	}
	out, code = call(t, app, "model:prune --model=Post --except=Log")
	if code != 1 {
		t.Errorf("--model with --except: exit %d", code)
	}
	wantContains(t, out, "The --model and --except options cannot be combined.")

	pruned = nil
	out, code = call(t, app, "model:prune --pretend")
	if code != 0 || len(pruned) != 0 {
		t.Errorf("--pretend: exit %d, pruned %v", code, pruned)
	}
	wantContains(t, out, "10 [Post] records will be pruned.", "No prunable [Log] records found.")

	if out, code := call(t, app, "model:prune --chunk=0"); code != 1 || !strings.Contains(out, "The chunk size must be a positive integer.") {
		t.Errorf("--chunk=0: exit %d: %s", code, out)
	}

	prunableModels = func() []strata.PrunableModel {
		return []strata.PrunableModel{fakePrunable("Bad", 0, true, &pruned)}
	}
	out, code = call(t, app, "model:prune")
	if code != 1 {
		t.Errorf("failing prune: exit %d", code)
	}
	wantContains(t, out, "prune Bad failed")

	prunableModels = func() []strata.PrunableModel {
		m := fakePrunable("Err", 0, false, &pruned)
		m.Count = func(context.Context) (int64, error) { return 0, errors.New("count failed") }
		return []strata.PrunableModel{m}
	}
	if _, code := call(t, app, "model:prune --pretend"); code == 0 {
		t.Error("failing count: exit 0")
	}
}

const wantObserverFile = `package models

import (
	"context"
)

// PostObserver observes Post models. Register it at boot with
// strata.Observe[*Post](PostObserver{}).
type PostObserver struct{}

// Created handles the Post "created" event.
func (PostObserver) Created(ctx context.Context, post *Post) error {
	return nil
}
`

// Source: Illuminate\Tests\Integration\Generators\ObserverMakeCommandTest
func TestMakeObserver(t *testing.T) {
	app, base := seedApp(t)
	out, code := call(t, app, "make:observer PostObserver --model=Post")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	wantContains(t, out, "Observer ["+filepath.Join("app", "models", "post_observer.go")+"] created successfully.")
	got, err := os.ReadFile(filepath.Join(base, "app", "models", "post_observer.go"))
	if err != nil || !strings.HasPrefix(string(got), wantObserverFile) ||
		!strings.Contains(string(got), "func (PostObserver) ForceDeleted(ctx context.Context, post *Post) error") {
		t.Fatalf("file = %s, %v", got, err)
	}

	out, code = call(t, app, "make:observer PostObserver")
	if code != 0 {
		t.Errorf("existing: exit %d", code)
	}
	wantContains(t, out, "Observer already exists.")
	if out, code := call(t, app, "make:observer PostObserver --force"); code != 0 {
		t.Errorf("--force: exit %d: %s", code, out)
	}
	got, _ = os.ReadFile(filepath.Join(base, "app", "models", "post_observer.go"))
	if !strings.Contains(string(got), "type PostObserver struct{}") || strings.Contains(string(got), "func (PostObserver) Created") {
		t.Errorf("plain observer = %s", got)
	}

	writeFile(t, filepath.Join(base, "stubs", "observer.go.stub"), "package {{ package }} // {{ class }} {{ model }} {{ modelVariable }}\n")
	if out, code := call(t, app, "make:observer TypeObserver -m Type"); code != 0 {
		t.Fatalf("custom stub: exit %d: %s", code, out)
	}
	got, _ = os.ReadFile(filepath.Join(base, "app", "models", "type_observer.go"))
	if string(got) != "package models // TypeObserver Type m\n" {
		t.Errorf("custom stub = %q", got)
	}

	for line, want := range map[string]string{
		"make:observer func":            `The name "func" is reserved by Go.`,
		"make:observer A/B":             `The name "A/B" is not a valid Go type name.`,
		"make:observer X --model=1Post": `The model "1Post" is not a valid Go type name.`,
	} {
		out, code := call(t, app, line)
		if code != 1 {
			t.Errorf("%s: exit %d", line, code)
		}
		wantContains(t, out, want)
	}
}
