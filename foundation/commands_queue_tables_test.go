package foundation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/queue"
)

// Source: Queue\Console\TableCommand (make:queue-table, alias queue:table).
func TestMakeQueueTable(t *testing.T) {
	a := consoleApp(t)
	out, code := call(t, a, "make:queue-table")
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out)
	}
	wantContains(t, out, "Migration created successfully.")
	files, _ := filepath.Glob(filepath.Join(a.DatabasePath("migrations"), "*_create_jobs_table.go"))
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	got, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimSuffix(filepath.Base(files[0]), ".go")
	want := strings.ReplaceAll(strings.ReplaceAll(queueTableStub, "{{ migration }}", name), "{{ table }}", "jobs")
	if string(got) != want {
		t.Errorf("migration =\n%s\nwant\n%s", got, want)
	}
	out, code = call(t, a, "queue:table")
	if code != 1 {
		t.Errorf("second run code = %d", code)
	}
	wantContains(t, out, "Migration already exists.")
}

// The stub's table is the one queue.Columns builds.
func TestQueueTableStubMatchesColumns(t *testing.T) {
	var cols []string
	bp := &schema.Blueprint{}
	queue.Columns(bp)
	for _, c := range bp.Columns() {
		cols = append(cols, c.Name)
	}
	for _, c := range cols {
		if !strings.Contains(queueTableStub, `("`+c+`")`) {
			t.Errorf("stub lacks column %s", c)
		}
	}
}
