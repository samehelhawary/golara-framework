package database

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestPoolLimits(t *testing.T) {
	for _, tc := range []struct {
		pool          PoolConfig
		maxOpen, idle int
	}{
		{PoolConfig{}, DefaultMaxOpen, DefaultMaxOpen},
		{PoolConfig{MaxOpen: 10}, 10, 10},
		{PoolConfig{MaxOpen: 10, MaxIdle: 4}, 10, 4},
		{PoolConfig{MaxOpen: 10, MaxIdle: 40}, 10, 10},
		{PoolConfig{MaxOpen: -1}, 0, DefaultMaxIdle},
		{PoolConfig{MaxOpen: -1, MaxIdle: 100}, 0, 100},
		{PoolConfig{MaxIdle: -1}, DefaultMaxOpen, 0},
	} {
		open, idle := tc.pool.limits()
		if open != tc.maxOpen || idle != tc.idle {
			t.Errorf("%+v: limits = %d, %d; want %d, %d", tc.pool, open, idle, tc.maxOpen, tc.idle)
		}
	}
}

// TestPoolKeepsConnections checks the pool that a connection opens: it
// keeps the connections that concurrent queries opened, for the next
// ones, instead of the two that database/sql keeps by default.
func TestPoolKeepsConnections(t *testing.T) {
	for _, tc := range []struct {
		name     string
		pool     PoolConfig
		maxOpen  int
		wantIdle int
	}{
		{"default", PoolConfig{}, DefaultMaxOpen, 5},
		{"no idle", PoolConfig{MaxIdle: -1}, DefaultMaxOpen, 0},
		{"unlimited", PoolConfig{MaxOpen: -1}, 0, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "pool.sqlite")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			db, err := openPool([]ConnectionConfig{{
				Name: "sqlite", Driver: "sqlite", Database: file,
				Pool: tc.pool,
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if got := db.Stats().MaxOpenConnections; got != tc.maxOpen {
				t.Errorf("MaxOpenConnections = %d, want %d", got, tc.maxOpen)
			}
			// Five queries at once hold five connections; when they are
			// done, the pool keeps them for the next queries.
			ctx := context.Background()
			var conns []*sql.Conn
			for range 5 {
				c, err := db.Conn(ctx)
				if err != nil {
					t.Fatal(err)
				}
				conns = append(conns, c)
			}
			for _, c := range conns {
				if err := c.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if got := db.Stats().Idle; got != tc.wantIdle {
				t.Errorf("idle connections = %d, want %d", got, tc.wantIdle)
			}
		})
	}
}
