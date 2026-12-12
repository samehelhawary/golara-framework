package schema

import (
	"context"
	"os"
	"regexp"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

func init() {
	RegisterState("sqlite", func(opts StateOptions) State { return sqliteSchemaState{baseState{opts}} })
}

// sqliteSchemaState dumps with the sqlite3 shell (".schema --indent" and
// ".dump") and loads by feeding the file to it, the source framework's
// SqliteSchemaState.
//
// Golara addition: when the sqlite3 shell is not installed, or the
// database is in memory (which the shell cannot see), Dump reads the
// schema from sqlite_master and Load runs the file on the connection
// itself, so dumps work with the pure-Go driver alone. The source does the
// latter for in-memory databases only.
type sqliteSchemaState struct{ baseState }

var (
	sqliteInternalTableRe = regexp.MustCompile(`(?is)CREATE TABLE sqlite_.+?\);[\r\n]+`)
	sqliteDumpLineRe      = regexp.MustCompile(`(?i)^\s*(--|INSERT\s)`)
	plainIdentRe          = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Dump writes the schema, without SQLite's internal and shadow tables,
// then the migrations table rows, to path.
func (s sqliteSchemaState) Dump(ctx context.Context, conn *database.Connection, path string) error {
	schema, useCLI, err := s.schemaText(ctx, conn)
	if err != nil {
		return err
	}
	schema = sqliteInternalTableRe.ReplaceAllString(schema, "")
	if schema, err = s.removeShadowTables(ctx, conn, schema); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(schema+"\n"), 0o644); err != nil {
		return err
	}
	has, err := s.hasMigrationTable(ctx, conn)
	if err != nil || !has {
		return err
	}
	var lines []string
	if useCLI {
		out, err := s.run(ctx, s.Process(conn.Config(), ".dump '"+s.migrationTable(conn)+"'"))
		if err != nil {
			return err
		}
		for line := range strings.Lines(string(out)) {
			line = strings.TrimRight(line, "\r\n")
			if line != "" && sqliteDumpLineRe.MatchString(line) {
				lines = append(lines, line)
			}
		}
	} else if lines, err = s.migrationInserts(ctx, conn); err != nil {
		return err
	}
	return appendFile(path, []byte(strings.Join(lines, "\n")+"\n"))
}

// Load runs the SQL file at path against the database.
func (s sqliteSchemaState) Load(ctx context.Context, conn *database.Connection, path string) error {
	if !isMemoryDatabase(conn.DatabaseName()) {
		p := s.Process(conn.Config(), "")
		p.Args, p.Stdin = p.Args[:1], path
		_, err := s.run(ctx, p)
		if err == nil || !errNotFound(err) {
			return err
		}
	}
	sql, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return conn.Unprepared(ctx, string(sql))
}

// Process is the sqlite3 shell on the connection's database, running the
// dot-command (or reading standard input when it is "").
func (s sqliteSchemaState) Process(cfg database.ConnectionConfig, command string) Process {
	return Process{Name: "sqlite3", Args: []string{cfg.Database, command}}
}

// schemaText returns ".schema --indent", and whether the shell produced it.
func (s sqliteSchemaState) schemaText(ctx context.Context, conn *database.Connection) (string, bool, error) {
	if !isMemoryDatabase(conn.DatabaseName()) {
		out, err := s.run(ctx, s.Process(conn.Config(), ".schema --indent"))
		if err == nil {
			return string(out), true, nil
		}
		if !errNotFound(err) {
			return "", false, err
		}
	}
	rows, err := conn.SelectFromWriteConnection(ctx,
		"select sql from sqlite_master where sql is not null and name not like 'sqlite_%' order by rowid")
	if err != nil {
		return "", false, err
	}
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.TrimSpace(asString(r.Value("sql"))) + ";\n")
	}
	return b.String(), false, nil
}

// removeShadowTables drops the CREATE TABLE statements of virtual tables'
// shadow tables (fts5 data, index...), which the virtual table recreates.
func (s sqliteSchemaState) removeShadowTables(ctx context.Context, conn *database.Connection, schema string) (string, error) {
	rows, err := conn.SelectFromWriteConnection(ctx, "pragma main.table_list")
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if asString(r.Value("type")) != "shadow" {
			continue
		}
		name := regexp.QuoteMeta(asString(r.Value("name")))
		re := regexp.MustCompile(`(?m)^CREATE TABLE (?:IF NOT EXISTS )?(?:'` + name + `'|"` + name + `")[^;]*;(?:\r\n|\n|\r)`)
		schema = re.ReplaceAllString(schema, "")
	}
	return schema, nil
}

// migrationInserts renders the migrations table rows like ".dump" does.
func (s sqliteSchemaState) migrationInserts(ctx context.Context, conn *database.Connection) ([]string, error) {
	table := s.migrationTable(conn)
	quoted := table
	if !plainIdentRe.MatchString(table) {
		quoted = `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
	}
	rows, err := conn.SelectFromWriteConnection(ctx, `select * from "`+strings.ReplaceAll(table, `"`, `""`)+`" order by rowid`)
	if err != nil {
		return nil, err
	}
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		vals := make([]string, 0, r.Len())
		for _, v := range r.Values() {
			vals = append(vals, sqlLiteral(v))
		}
		lines = append(lines, "INSERT INTO "+quoted+" VALUES("+strings.Join(vals, ",")+");")
	}
	return lines, nil
}

// isMemoryDatabase reports whether database names an in-memory database.
func isMemoryDatabase(database string) bool {
	return database == ":memory:" || strings.Contains(database, "?mode=memory") || strings.Contains(database, "&mode=memory")
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case nil:
		return ""
	}
	return sqlLiteral(v)
}
