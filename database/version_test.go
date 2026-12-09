package database

import (
	"context"
	"regexp"
	"testing"
)

// Source: Connection::getServerVersion.
func TestServerVersion(t *testing.T) {
	c := memoryConn(t)
	queries := 0
	c.Listen(func(context.Context, QueryExecuted) { queries++ })
	v := c.ServerVersion()
	if !regexp.MustCompile(`^3\.\d+\.\d+`).MatchString(v) {
		t.Fatalf("sqlite version = %q", v)
	}
	if c.ServerVersion() != v || queries != 0 {
		t.Errorf("not cached or logged: %q, %d queries", c.ServerVersion(), queries)
	}
	unknown := &Connection{driver: "oracle"}
	if unknown.ServerVersion() != "" {
		t.Error("unknown driver has a version")
	}
}

func TestIntegrationServerVersion(t *testing.T) {
	for name, c := range integrationConns(t) {
		v := c.ServerVersion()
		if v == "" || (name == "mariadb") != regexp.MustCompile(`(?i)mariadb`).MatchString(v) {
			t.Errorf("%s version = %q", name, v)
		}
	}
}
