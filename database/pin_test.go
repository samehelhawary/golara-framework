package database

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// fileConn opens a file SQLite database, which uses a real multi-session pool.
func fileConn(t *testing.T) *Connection {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pin.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": path})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	return c
}

func TestWithPinnedConnectionKeepsSessionState(t *testing.T) {
	c := fileConn(t)
	ctx := context.Background()

	err := c.WithPinnedConnection(ctx, func(ctx context.Context) error {
		if err := c.Statement(ctx, "pragma cache_size = 1234"); err != nil {
			return err
		}
		// Hold other sessions busy so an unpinned query would get a fresh one.
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() { _, _ = c.Scalar(context.Background(), "select 1") })
		}
		wg.Wait()
		for range 10 {
			v, err := c.Scalar(ctx, "pragma cache_size")
			if err != nil {
				return err
			}
			if pinInt(v) != 1234 {
				t.Errorf("cache_size = %v on a different session", v)
			}
		}
		// A transaction begun inside runs on the pinned session too.
		return c.Transaction(ctx, func(ctx context.Context) error {
			v, err := c.Scalar(ctx, "pragma cache_size")
			if err == nil && pinInt(v) != 1234 {
				t.Errorf("transaction cache_size = %v", v)
			}
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	// Nested pins and pins inside transactions reuse the outer session.
	_ = c.Transaction(ctx, func(ctx context.Context) error {
		return c.WithPinnedConnection(ctx, func(inner context.Context) error {
			if c.pinned(inner) != nil {
				t.Error("pinned a session inside a transaction")
			}
			return nil
		})
	})
	_ = c.WithPinnedConnection(ctx, func(outer context.Context) error {
		return c.WithPinnedConnection(outer, func(inner context.Context) error {
			if c.pinned(inner) != c.pinned(outer) {
				t.Error("nested pin took a new session")
			}
			return nil
		})
	})
}

func pinInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	}
	return -1
}
