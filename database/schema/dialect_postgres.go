package schema

import (
	"context"
	"fmt"
	"slices"

	"github.com/samehelhawary/golara-framework/database"
)

// PostgresDialect is the Postgres builder behaviour: the search path is
// the current schema listing, and everything in it can be dropped.
type PostgresDialect struct{ BaseDialect }

var _ Dialect = PostgresDialect{}

func pgGrammar(b *Builder) PostgresGrammar {
	if g, ok := b.grammar.(PostgresGrammar); ok {
		return g
	}
	return PostgresGrammar{}
}

// CurrentSchemaListing parses the connection's search_path (or schema,
// default "public"), replacing "$user" with the username.
func (PostgresDialect) CurrentSchemaListing(_ context.Context, b *Builder) ([]string, error) {
	cfg := b.conn.Config()
	sp := cfg.Options["search_path"]
	if s, ok := sp.(string); sp == nil || ok && s == "" {
		sp = cfg.Options["schema"]
	}
	if s, ok := sp.(string); sp == nil || ok && s == "" {
		sp = "public"
	}
	path := database.ParseSearchPath(sp)
	for i, s := range path {
		if s == "$user" {
			path[i] = cfg.Username
		}
	}
	return path, nil
}

// CurrentSchemaName returns the first schema of the search path.
func (d PostgresDialect) CurrentSchemaName(ctx context.Context, b *Builder) (string, error) {
	l, err := d.CurrentSchemaListing(ctx, b)
	if err != nil || len(l) == 0 {
		return "", err
	}
	return l[0], nil
}

// DropAllTables drops the tables of the search path except those named in
// the dont_drop option (default spatial_ref_sys), by name or qualified
// name.
func (d PostgresDialect) DropAllTables(ctx context.Context, b *Builder) error {
	schemas, err := d.CurrentSchemaListing(ctx, b)
	if err != nil {
		return err
	}
	excluded := []string{"spatial_ref_sys"}
	if v, ok := b.conn.Config().Options["dont_drop"]; ok && v != nil {
		excluded = toStrings(v)
	}
	tables, err := b.GetTables(ctx, schemas...)
	if err != nil {
		return err
	}
	var names []string
	for _, t := range tables {
		if !slices.Contains(excluded, t.Name) && !slices.Contains(excluded, t.SchemaQualifiedName) {
			names = append(names, t.SchemaQualifiedName)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return b.Statement(ctx, func(c *Compiler) string { return pgGrammar(b).CompileDropAllTables(c, names) })
}

// DropAllViews drops the views of the search path.
func (d PostgresDialect) DropAllViews(ctx context.Context, b *Builder) error {
	schemas, err := d.CurrentSchemaListing(ctx, b)
	if err != nil {
		return err
	}
	views, err := b.GetViews(ctx, schemas...)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(views))
	for _, v := range views {
		names = append(names, v.SchemaQualifiedName)
	}
	if len(names) == 0 {
		return nil
	}
	return b.Statement(ctx, func(c *Compiler) string { return pgGrammar(b).CompileDropAllViews(c, names) })
}

// DropAllTypes drops the user-defined types and domains of the search
// path.
func (d PostgresDialect) DropAllTypes(ctx context.Context, b *Builder) error {
	schemas, err := d.CurrentSchemaListing(ctx, b)
	if err != nil {
		return err
	}
	all, err := b.GetTypes(ctx, schemas...)
	if err != nil {
		return err
	}
	var types, domains []string
	for _, t := range all {
		if t.Implicit {
			continue
		}
		if t.Type == "domain" {
			domains = append(domains, t.SchemaQualifiedName)
		} else {
			types = append(types, t.SchemaQualifiedName)
		}
	}
	if len(types) > 0 {
		if err := b.Statement(ctx, func(c *Compiler) string { return pgGrammar(b).CompileDropAllTypes(c, types) }); err != nil {
			return err
		}
	}
	if len(domains) > 0 {
		return b.Statement(ctx, func(c *Compiler) string { return pgGrammar(b).CompileDropAllDomains(c, domains) })
	}
	return nil
}

// ServerVersion reads "show server_version".
func (PostgresDialect) ServerVersion(ctx context.Context, b *Builder) (string, error) {
	v, err := b.conn.Scalar(ctx, "show server_version")
	if err != nil || v == nil {
		return "", err
	}
	switch x := v.(type) {
	case string:
		return x, nil
	case []byte:
		return string(x), nil
	default:
		return fmt.Sprint(x), nil
	}
}

func toStrings(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
		return out
	}
	return nil
}
