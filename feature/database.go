package feature

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// DBResolver resolves database connections; *database.Manager is one.
type DBResolver interface {
	Connection(name ...string) (*database.Connection, error)
}

// DatabaseOptions configure a database store.
type DatabaseOptions struct {
	Connection string // "" for the default connection
	Table      string // "features" by default
}

// Database is a Store in a table (see Columns), shared by every process
// of the application: the "database" store.
type Database struct {
	db   DBResolver
	opts DatabaseOptions
}

var _ Store = (*Database)(nil)

// NewDatabase returns a database store.
func NewDatabase(db DBResolver, opts DatabaseOptions) *Database {
	if opts.Table == "" {
		opts.Table = "features"
	}
	return &Database{db: db, opts: opts}
}

// Columns defines the features table (make:features-table writes its
// migration):
//
//	s.Create(ctx, "features", feature.Columns)
func Columns(t *schema.Blueprint) {
	t.ID()
	t.String("name")
	t.String("scope")
	t.Text("value")
	t.Timestamps()
	t.Unique([]string{"name", "scope"})
}

func (s *Database) table() (*query.Builder, error) {
	var (
		c   *database.Connection
		err error
	)
	if s.opts.Connection == "" {
		c, err = s.db.Connection()
	} else {
		c, err = s.db.Connection(s.opts.Connection)
	}
	if err != nil {
		return nil, err
	}
	return query.Table(c, s.opts.Table).UseWriteConnection(), nil
}

// Get implements Store.
func (s *Database) Get(ctx context.Context, name, scope string) (json.RawMessage, bool, error) {
	t, err := s.table()
	if err != nil {
		return nil, false, err
	}
	r, ok, err := t.Where("name", name).Where("scope", scope).First(ctx, "value")
	if err != nil || !ok {
		return nil, false, err
	}
	switch v := r.Value("value").(type) {
	case string:
		return json.RawMessage(v), true, nil
	case []byte:
		return json.RawMessage(v), true, nil
	default:
		return nil, false, fmt.Errorf("feature: %s %q for %q: unexpected value %T", s.opts.Table, name, scope, v)
	}
}

// Add implements Store.
func (s *Database) Add(ctx context.Context, name, scope string, value json.RawMessage) (json.RawMessage, error) {
	t, err := s.table()
	if err != nil {
		return nil, err
	}
	now := chrono.Now(ctx)
	if _, err := t.InsertOrIgnore(ctx, map[string]any{
		"name": name, "scope": scope, "value": string(value), "created_at": now, "updated_at": now,
	}); err != nil {
		return nil, err
	}
	stored, ok, err := s.Get(ctx, name, scope)
	if err != nil || !ok {
		return value, err
	}
	return stored, nil
}

// Set implements Store.
func (s *Database) Set(ctx context.Context, name, scope string, value json.RawMessage) error {
	t, err := s.table()
	if err != nil {
		return err
	}
	now := chrono.Now(ctx)
	_, err = t.Upsert(ctx, []map[string]any{{
		"name": name, "scope": scope, "value": string(value), "created_at": now, "updated_at": now,
	}}, []string{"name", "scope"}, []any{"value", "updated_at"})
	return err
}

// SetForAllScopes implements Store.
func (s *Database) SetForAllScopes(ctx context.Context, name string, value json.RawMessage) error {
	t, err := s.table()
	if err != nil {
		return err
	}
	_, err = t.Where("name", name).Update(ctx, map[string]any{"value": string(value), "updated_at": chrono.Now(ctx)})
	return err
}

// Delete implements Store.
func (s *Database) Delete(ctx context.Context, name, scope string) error {
	t, err := s.table()
	if err != nil {
		return err
	}
	_, err = t.Where("name", name).Where("scope", scope).Delete(ctx)
	return err
}

// Purge implements Store.
func (s *Database) Purge(ctx context.Context, names ...string) error {
	t, err := s.table()
	if err != nil {
		return err
	}
	if len(names) > 0 {
		t = t.WhereIn("name", names)
	}
	_, err = t.Delete(ctx)
	return err
}

// Stored implements Store.
func (s *Database) Stored(ctx context.Context) ([]string, error) {
	t, err := s.table()
	if err != nil {
		return nil, err
	}
	vals, err := t.Distinct().OrderBy("name").Pluck(ctx, "name")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(vals))
	for _, v := range vals {
		switch n := v.(type) {
		case string:
			names = append(names, n)
		case []byte:
			names = append(names, string(n))
		}
	}
	return slices.Compact(names), nil
}
