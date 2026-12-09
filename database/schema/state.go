package schema

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/samehelhawary/golara-framework/database"
)

// State dumps a connection's schema to a SQL file and loads it back, the
// source framework's SchemaState. Dumps include the rows of the migrations
// table, so a loaded schema knows which migrations already ran.
type State interface {
	// Dump writes the schema (and the migrations table rows) to path.
	Dump(ctx context.Context, conn *database.Connection, path string) error
	// Load runs the SQL dump at path against the connection.
	Load(ctx context.Context, conn *database.Connection, path string) error
}

// StateOptions configures a State.
type StateOptions struct {
	// MigrationTable is the migrations table whose rows are dumped.
	MigrationTable string
	// WithoutMigrationData dumps the schema without the migrations table
	// rows (schema:dump --without-migration-data).
	WithoutMigrationData bool
	// Output receives the tools' diagnostic output (their stderr), the
	// source framework's handleOutputUsing. Nil discards it.
	Output io.Writer
	// Runner runs the command-line tools; nil runs them with os/exec.
	Runner ProcessRunner
	// Binaries overrides tool paths by name ("pg_dump", "mysql",
	// "sqlite3"...); tools not listed are looked up on PATH.
	Binaries map[string]string
}

// StateFactory builds the State of a driver.
type StateFactory func(opts StateOptions) State

var (
	statesMu sync.RWMutex
	states   = map[string]StateFactory{}
)

// RegisterState sets the schema State of a driver.
func RegisterState(driver string, f StateFactory) {
	statesMu.Lock()
	defer statesMu.Unlock()
	states[driver] = f
}

// StateFor returns the schema State of the connection's driver.
func StateFor(conn *database.Connection, opts StateOptions) (State, error) {
	statesMu.RLock()
	f := states[conn.DriverName()]
	statesMu.RUnlock()
	if f == nil {
		return nil, fmt.Errorf("schema: no schema state for driver %q", conn.DriverName())
	}
	if opts.MigrationTable == "" {
		opts.MigrationTable = "migrations"
	}
	return f(opts), nil
}
