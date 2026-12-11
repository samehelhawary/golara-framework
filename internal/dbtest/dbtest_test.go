package dbtest

import "testing"

func TestURL(t *testing.T) {
	t.Setenv("GOLARA_DB_PGSQL_URL", "")
	if got := URL("pgsql", "def"); got != "def" {
		t.Errorf("default = %q", got)
	}
	t.Setenv("GOLARA_DB_PGSQL_URL", "postgres://x")
	if got := URL("pgsql", "def"); got != "postgres://x" {
		t.Errorf("override = %q", got)
	}
}
