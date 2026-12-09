package migrate

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// DefaultTable is the migrations table name of the source framework.
const DefaultTable = "migrations"

// Ran is one row of the migrations table.
type Ran struct {
	Migration string
	Batch     int
}

// Resolver resolves connections by name; *database.Manager implements it.
// An empty name is the default connection.
type Resolver interface {
	Connection(name ...string) (*database.Connection, error)
}

// Repository is the source framework's DatabaseMigrationRepository: the
// migrations table with the columns id, migration and batch.
type Repository struct {
	resolver Resolver
	table    string

	mu     sync.RWMutex
	source string
}

// NewRepository returns the repository of table ("migrations" when empty)
// on the connections of resolver.
func NewRepository(resolver Resolver, table string) *Repository {
	if table == "" {
		table = DefaultTable
	}
	return &Repository{resolver: resolver, table: table}
}

// Table returns the migrations table name.
func (r *Repository) Table() string { return r.table }

// SetSource sets the connection the repository uses; empty is the default
// connection.
func (r *Repository) SetSource(name string) {
	r.mu.Lock()
	r.source = name
	r.mu.Unlock()
}

// Source returns the connection name set with SetSource.
func (r *Repository) Source() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.source
}

// Connection returns the repository's connection.
func (r *Repository) Connection() (*database.Connection, error) {
	if s := r.Source(); s != "" {
		return r.resolver.Connection(s)
	}
	return r.resolver.Connection()
}

func (r *Repository) query() (*query.Builder, error) {
	conn, err := r.Connection()
	if err != nil {
		return nil, err
	}
	return query.Table(conn, r.table).UseWriteConnection(), nil
}

func (r *Repository) schema() (*schema.Builder, error) {
	conn, err := r.Connection()
	if err != nil {
		return nil, err
	}
	return schema.For(conn), nil
}

// GetRan returns the names of the migrations that ran, by batch then name.
func (r *Repository) GetRan(ctx context.Context) ([]string, error) {
	q, err := r.query()
	if err != nil {
		return nil, err
	}
	vals, err := q.OrderBy("batch", "asc").OrderBy("migration", "asc").Pluck(ctx, "migration")
	if err != nil {
		return nil, err
	}
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = toString(v)
	}
	return out, nil
}

// GetMigrations returns the last steps migrations that ran, newest first.
func (r *Repository) GetMigrations(ctx context.Context, steps int) ([]Ran, error) {
	q, err := r.query()
	if err != nil {
		return nil, err
	}
	return records(q.Where("batch", ">=", "1").
		OrderBy("batch", "desc").OrderBy("migration", "desc").Limit(steps).Get(ctx))
}

// GetMigrationsByBatch returns the migrations of batch, newest first.
func (r *Repository) GetMigrationsByBatch(ctx context.Context, batch int) ([]Ran, error) {
	q, err := r.query()
	if err != nil {
		return nil, err
	}
	return records(q.Where("batch", batch).OrderBy("migration", "desc").Get(ctx))
}

// GetLast returns the migrations of the last batch, newest first.
func (r *Repository) GetLast(ctx context.Context) ([]Ran, error) {
	last, err := r.GetLastBatchNumber(ctx)
	if err != nil {
		return nil, err
	}
	q, err := r.query()
	if err != nil {
		return nil, err
	}
	return records(q.Where("batch", last).OrderBy("migration", "desc").Get(ctx))
}

// GetMigrationBatches returns the batch of each migration that ran.
func (r *Repository) GetMigrationBatches(ctx context.Context) (map[string]int, error) {
	q, err := r.query()
	if err != nil {
		return nil, err
	}
	rows, err := records(q.OrderBy("batch", "asc").OrderBy("migration", "asc").Get(ctx, "migration", "batch"))
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.Migration] = row.Batch
	}
	return out, nil
}

// Log records that migration ran in batch.
func (r *Repository) Log(ctx context.Context, migration string, batch int) error {
	q, err := r.query()
	if err != nil {
		return err
	}
	return q.Insert(ctx, map[string]any{"migration": migration, "batch": batch})
}

// Delete removes the record of migration.
func (r *Repository) Delete(ctx context.Context, migration string) error {
	q, err := r.query()
	if err != nil {
		return err
	}
	_, err = q.Where("migration", migration).Delete(ctx)
	return err
}

// GetNextBatchNumber returns the last batch number plus one.
func (r *Repository) GetNextBatchNumber(ctx context.Context) (int, error) {
	n, err := r.GetLastBatchNumber(ctx)
	return n + 1, err
}

// GetLastBatchNumber returns the highest batch number, 0 when none ran.
func (r *Repository) GetLastBatchNumber(ctx context.Context) (int, error) {
	q, err := r.query()
	if err != nil {
		return 0, err
	}
	v, err := q.Max(ctx, "batch")
	if err != nil {
		return 0, err
	}
	return toInt(v), nil
}

// CreateRepository creates the migrations table.
func (r *Repository) CreateRepository(ctx context.Context) error {
	s, err := r.schema()
	if err != nil {
		return err
	}
	return s.Create(ctx, r.table, func(t *schema.Blueprint) {
		// The table keeps which migrations ran and in which batch.
		t.Increments("id")
		t.String("migration")
		t.Integer("batch")
	})
}

// RepositoryExists reports whether the migrations table exists.
func (r *Repository) RepositoryExists(ctx context.Context) (bool, error) {
	s, err := r.schema()
	if err != nil {
		return false, err
	}
	return s.HasTable(ctx, r.table)
}

// DeleteRepository drops the migrations table.
func (r *Repository) DeleteRepository(ctx context.Context) error {
	s, err := r.schema()
	if err != nil {
		return err
	}
	return s.Drop(ctx, r.table)
}

func records(rows []database.Record, err error) ([]Ran, error) {
	if err != nil {
		return nil, err
	}
	out := make([]Ran, len(rows))
	for i, row := range rows {
		out[i] = Ran{Migration: toString(row.Value("migration")), Batch: toInt(row.Value("batch"))}
	}
	return out, nil
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func toInt(v any) int {
	switch x := v.(type) {
	case int64:
		return int(x)
	case int:
		return x
	case int32:
		return int(x)
	case uint64:
		return int(x)
	case float64:
		return int(x)
	case string, []byte:
		n, _ := strconv.Atoi(toString(x))
		return n
	}
	return 0
}
