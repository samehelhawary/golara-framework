package dock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncVersion(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module shop\n\nrequire "+FrameworkModule+" v1.3.0\n")
	write(ComposeFile, "services:\n  app:\n    build:\n      args:\n        GOLARA_VERSION: v1.2.4\n  worker:\n    build:\n      args:\n        GOLARA_VERSION: v1.2.4\n        EXTRA: mine\n")

	from, to, err := SyncVersion(dir)
	if err != nil || from != "v1.2.4" || to != "v1.3.0" {
		t.Fatalf("SyncVersion = %q, %q, %v", from, to, err)
	}
	c := read(t, dir, ComposeFile)
	if strings.Count(c, "GOLARA_VERSION: v1.3.0\n") != 2 || strings.Contains(c, "v1.2.4") || !strings.Contains(c, "EXTRA: mine\n") {
		t.Errorf("compose.yaml:\n%s", c)
	}

	// Already in step: nothing to do.
	if from, _, err := SyncVersion(dir); err != nil || from != "" {
		t.Errorf("second SyncVersion = %q, %v", from, err)
	}

	// A replaced framework keeps the file as it is.
	write("go.mod", "module shop\n\nrequire "+FrameworkModule+" v1.4.0\n\nreplace "+FrameworkModule+" => ../fw\n")
	if from, to, err := SyncVersion(dir); err != nil || from != "" || to != "latest" || !strings.Contains(read(t, dir, ComposeFile), "v1.3.0") {
		t.Errorf("replaced: %q, %q, %v", from, to, err)
	}
}
