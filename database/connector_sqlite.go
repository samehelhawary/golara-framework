package database

import (
	"database/sql/driver"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"modernc.org/sqlite"
)

// SQLiteDatabaseDoesNotExistError is returned when the configured SQLite
// database file does not exist.
type SQLiteDatabaseDoesNotExistError struct {
	Path string
}

func (e *SQLiteDatabaseDoesNotExistError) Error() string {
	return fmt.Sprintf("Database file at path [%s] does not exist. Ensure this is an absolute path to the database.", e.Path)
}

func sqliteConnector(cfg ConnectionConfig, _ string) (driver.Connector, error) {
	dsn, err := sqliteDSN(cfg)
	if err != nil {
		return nil, err
	}
	base, err := sqlite.NewConnector(dsn)
	if err != nil {
		return nil, fmt.Errorf("database: connection [%s]: %w", cfg.Name, err)
	}
	return SessionConnector(base, statementSetup(sqliteSession(cfg))), nil
}

// sqliteInMemory reports whether path names an in-memory database.
func sqliteInMemory(path string) bool {
	return path == ":memory:" || strings.Contains(path, "?mode=memory") ||
		strings.Contains(path, "&mode=memory") || strings.HasPrefix(path, "file::memory:")
}

// sqliteDSN resolves the database path and adds the driver parameters.
func sqliteDSN(cfg ConnectionConfig) (string, error) {
	path := cfg.Database
	if path == "" {
		return "", fmt.Errorf("database: connection [%s]: a sqlite database path is required", cfg.Name)
	}
	if !sqliteInMemory(path) && !strings.HasPrefix(path, "file:") {
		abs := path
		if !filepath.IsAbs(abs) {
			if base := cfg.String("base_path"); base != "" {
				abs = filepath.Join(base, abs)
			}
		}
		abs, err := filepath.Abs(abs)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(abs); err != nil {
			return "", &SQLiteDatabaseDoesNotExistError{Path: path}
		}
		path = abs
	}
	// SQLite reads a double-quoted name that is not a column as a string
	// literal, so a misspelled column in a where clause compares the
	// name as text instead of failing. Turn that off unless the
	// connection asks for it ("double_quoted_strings": true).
	dqs := "0"
	if cfg.Has("double_quoted_strings") {
		if on, _ := toBool(cfg.Options["double_quoted_strings"]); on {
			dqs = "1"
		}
	}
	params := []string{"_time_format=sqlite", "_dqs=" + dqs}
	if mode := cfg.String("transaction_mode"); mode != "" {
		params = append(params, "_txlock="+strings.ToLower(mode))
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + strings.Join(params, "&"), nil
}

// sqliteSession returns the pragmas run on every new connection.
func sqliteSession(cfg ConnectionConfig) []string {
	var out []string
	if pragmas, ok := cfg.Options["pragmas"].(map[string]any); ok {
		for _, k := range slices.Sorted(maps.Keys(pragmas)) {
			v, _ := toString(pragmas[k])
			out = append(out, fmt.Sprintf("pragma %s = %s", k, v))
		}
	}
	if cfg.Has("foreign_key_constraints") {
		on, _ := toBool(cfg.Options["foreign_key_constraints"])
		out = append(out, fmt.Sprintf("pragma foreign_keys = %d", boolInt(on)))
	}
	for _, k := range []string{"busy_timeout", "journal_mode", "synchronous"} {
		if cfg.Has(k) {
			out = append(out, fmt.Sprintf("pragma %s = %s", k, cfg.String(k)))
		}
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
