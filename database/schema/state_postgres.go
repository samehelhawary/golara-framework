package schema

import (
	"context"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

func init() {
	RegisterState("pgsql", func(opts StateOptions) State { return postgresSchemaState{baseState{opts}} })
}

// postgresSchemaState dumps with pg_dump and loads with psql (".sql" files) or
// pg_restore (archives), the source framework's postgresSchemaState.
type postgresSchemaState struct{ baseState }

// Dump writes the schema, then the migrations table rows, to path.
func (s postgresSchemaState) Dump(ctx context.Context, conn *database.Connection, path string) error {
	env := s.Variables(conn.Config())
	schemaOnly := s.dumpProcess(conn.Config(), "--schema-only")
	schemaOnly.Stdout, schemaOnly.Env = path, env
	if _, err := s.run(ctx, schemaOnly); err != nil {
		return err
	}
	has, err := s.hasMigrationTable(ctx, conn)
	if err != nil || !has {
		return err
	}
	table, err := s.qualifiedMigrationTable(ctx, conn)
	if err != nil {
		return err
	}
	data := s.dumpProcess(conn.Config(), "-t", table, "--data-only")
	data.Stdout, data.Append, data.Env = path, true, env
	_, err = s.run(ctx, data)
	return err
}

// Load runs the dump at path: psql for ".sql" files, pg_restore otherwise.
func (s postgresSchemaState) Load(ctx context.Context, conn *database.Connection, path string) error {
	_, err := s.run(ctx, s.LoadProcess(conn.Config(), path))
	return err
}

// LoadProcess returns the process Load runs.
func (s postgresSchemaState) LoadProcess(cfg database.ConnectionConfig, path string) Process {
	conn := []string{
		"--host=" + firstHost(cfg), "--port=" + portString(cfg),
		"--username=" + cfg.Username, "--dbname=" + cfg.Database,
	}
	p := Process{Env: s.Variables(cfg)}
	if strings.HasSuffix(path, ".sql") {
		p.Name = "psql"
		p.Args = append([]string{"--file=" + path}, conn...)
		return p
	}
	p.Name = "pg_restore"
	p.Args = append(append([]string{"--no-owner", "--no-acl", "--clean", "--if-exists"}, conn...), path)
	return p
}

// dumpProcess is the source's baseDumpCommand plus extra arguments.
func (s postgresSchemaState) dumpProcess(cfg database.ConnectionConfig, extra ...string) Process {
	return Process{Name: "pg_dump", Args: append([]string{
		"--no-owner", "--no-acl",
		"--host=" + firstHost(cfg), "--port=" + portString(cfg),
		"--username=" + cfg.Username, "--dbname=" + cfg.Database,
	}, extra...)}
}

// Variables returns the environment of the tools: the password and, when
// configured, the SSL mode. The source's other LARAVEL_LOAD_* variables are
// passed as arguments instead.
func (s postgresSchemaState) Variables(cfg database.ConnectionConfig) map[string]string {
	env := map[string]string{"PGPASSWORD": cfg.Password}
	if mode := cfg.String("sslmode"); mode != "" {
		env["PGSSLMODE"] = mode
	}
	return env
}

// qualifiedMigrationTable is "schema.prefix_table", with the current
// schema when the configured table names none.
func (s postgresSchemaState) qualifiedMigrationTable(ctx context.Context, conn *database.Connection) (string, error) {
	schema, table, err := For(conn).ParseSchemaAndTableCurrent(ctx, s.opts.MigrationTable)
	if err != nil {
		return "", err
	}
	if schema == "" {
		schema = "public"
	}
	return schema + "." + conn.TablePrefix() + table, nil
}
