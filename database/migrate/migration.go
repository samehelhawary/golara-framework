package migrate

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/database/schema"
)

// Func is the up or down step of a migration. s is the schema builder of
// the migration's connection; ctx carries that connection's name (see
// database.WithConnection) and, when the migration runs in a transaction,
// the transaction.
type Func func(ctx context.Context, s *schema.Builder) error

// Migration is one registered migration, the source framework's Migration
// class.
type Migration struct {
	// Name is the migration's name, such as
	// "2026_12_09_000000_create_posts_table". Migrations run in name order.
	Name string
	// Up applies the migration; Down reverses it. A nil step does nothing.
	Up, Down Func
	// Connection is the connection the migration runs on; empty means the
	// migrator's connection.
	Connection string
	// WithinTransaction runs each step in a transaction when the schema
	// grammar supports transactional DDL. Default true.
	WithinTransaction bool
	// ShouldRun reports whether the migration should run; a migration that
	// should not run is skipped and not recorded. Nil means always.
	ShouldRun func(ctx context.Context, s *schema.Builder) bool
	// Path is the file that registered the migration: the Go source file of
	// Register's caller, or the SQL file's path for SQL migrations.
	Path string
}

// Option configures a registered migration.
type Option func(*Migration)

// Connection runs the migration on the named connection, the source
// framework's $connection property.
func Connection(name string) Option { return func(m *Migration) { m.Connection = name } }

// WithinTransaction sets whether the migration's steps run in a
// transaction, the source framework's $withinTransaction property.
func WithinTransaction(within bool) Option {
	return func(m *Migration) { m.WithinTransaction = within }
}

// ShouldRun sets the migration's shouldRun check.
func ShouldRun(fn func(ctx context.Context, s *schema.Builder) bool) Option {
	return func(m *Migration) { m.ShouldRun = fn }
}

// Path overrides the file the migration is recorded as registered from.
func Path(p string) Option { return func(m *Migration) { m.Path = p } }

// MatchesPath reports whether the migration is selected by p, the
// equivalent of the source framework's --path: p selects the migration when
// it names the migration's file (with or without its extension), the
// migration's name, or the directory directly containing the file. A
// relative p also matches a file path ending in p, so a path relative to
// the project root works wherever the binary was built.
func (m *Migration) MatchesPath(p string) bool {
	p = filepath.ToSlash(filepath.Clean(p))
	if p == "." || p == "" {
		return false
	}
	if trimExt(path.Base(p)) == m.Name {
		return true
	}
	file := filepath.ToSlash(m.Path)
	if file == "" {
		return false
	}
	dir := path.Dir(file)
	return sameOrSuffix(dir, p) || sameOrSuffix(file, p) || sameOrSuffix(trimExt(file), p)
}

func sameOrSuffix(s, p string) bool {
	return s == p || (!path.IsAbs(p) && strings.HasSuffix(s, "/"+p))
}

// trimExt removes the migration file extensions .go, .php, .sql, .up.sql
// and .down.sql.
func trimExt(name string) string {
	for _, ext := range []string{".up.sql", ".down.sql", ".sql", ".go", ".php"} {
		if s, ok := strings.CutSuffix(name, ext); ok {
			return s
		}
	}
	return name
}

// Name returns the migration name of a file path: its base name without
// the extension, the source framework's getMigrationName.
func Name(file string) string { return trimExt(path.Base(filepath.ToSlash(file))) }

// Registry holds registered migrations. It is safe for concurrent use.
type Registry struct {
	mu         sync.RWMutex
	migrations map[string]*Migration
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{migrations: map[string]*Migration{}} }

// Default returns the registry Register, RegisterSQL and FS add to, and
// the one the application's migrator uses.
func Default() *Registry { return defaultRegistry }

var defaultRegistry = NewRegistry()

// Register adds a Go migration to the default registry. It panics when the
// name is empty or already registered, so a mistake fails at startup.
func Register(name string, up, down Func, opts ...Option) {
	defaultRegistry.add(newMigration(name, up, down, callerFile(), opts))
}

// RegisterSQL adds a migration whose steps run SQL text to the default
// registry.
func RegisterSQL(name, up, down string, opts ...Option) {
	defaultRegistry.add(newMigration(name, sqlStep(up), sqlStep(down), callerFile(), opts))
}

// FS adds the SQL migrations of dir in fsys to the default registry.
func FS(fsys fs.FS, dir string, opts ...Option) error { return defaultRegistry.FS(fsys, dir, opts...) }

// Register adds a Go migration to r; see the package function Register.
func (r *Registry) Register(name string, up, down Func, opts ...Option) {
	r.add(newMigration(name, up, down, callerFile(), opts))
}

// RegisterSQL adds a SQL migration to r; see the package function
// RegisterSQL.
func (r *Registry) RegisterSQL(name, up, down string, opts ...Option) {
	r.add(newMigration(name, sqlStep(up), sqlStep(down), callerFile(), opts))
}

// Add adds a migration to r. It panics when the name is empty or already
// registered.
func (r *Registry) Add(m *Migration) { r.add(m) }

// FS adds the SQL migrations in directory dir of fsys: each
// "<name>.up.sql" file is a migration's up step, and the optional
// "<name>.down.sql" beside it its down step. A ".down.sql" without its
// ".up.sql" is an error. Other files are ignored. The migrations' Path is
// the up file's path in fsys.
func (r *Registry) FS(fsys fs.FS, dir string, opts ...Option) error {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return fmt.Errorf("migrate: read %s: %w", dir, err)
	}
	ups := map[string]string{}
	downs := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		switch {
		case strings.HasSuffix(n, ".up.sql"):
			ups[strings.TrimSuffix(n, ".up.sql")] = path.Join(dir, n)
		case strings.HasSuffix(n, ".down.sql"):
			downs[strings.TrimSuffix(n, ".down.sql")] = path.Join(dir, n)
		}
	}
	for name := range downs {
		if _, ok := ups[name]; !ok {
			return fmt.Errorf("migrate: %s has a down migration but no %s.up.sql", path.Join(dir, name+".down.sql"), name)
		}
	}
	names := make([]string, 0, len(ups))
	for name := range ups {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		up, err := fs.ReadFile(fsys, ups[name])
		if err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
		var down []byte
		if p, ok := downs[name]; ok {
			if down, err = fs.ReadFile(fsys, p); err != nil {
				return fmt.Errorf("migrate: %w", err)
			}
		}
		if err := r.tryAdd(newMigration(name, sqlStep(string(up)), sqlStep(string(down)), ups[name], opts)); err != nil {
			return err
		}
	}
	return nil
}

// Get returns the migration registered under name.
func (r *Registry) Get(name string) (*Migration, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.migrations[name]
	return m, ok
}

// Migrations returns the registered migrations in name order.
func (r *Registry) Migrations() []*Migration {
	r.mu.RLock()
	out := make([]*Migration, 0, len(r.migrations))
	for _, m := range r.migrations {
		out = append(out, m)
	}
	r.mu.RUnlock()
	slices.SortFunc(out, func(a, b *Migration) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Select returns the migrations selected by paths in name order: all of
// them when paths is empty, otherwise those matching any path (see
// Migration.MatchesPath).
func (r *Registry) Select(paths ...string) []*Migration {
	all := r.Migrations()
	if len(paths) == 0 {
		return all
	}
	out := all[:0:0]
	for _, m := range all {
		if slices.ContainsFunc(paths, m.MatchesPath) {
			out = append(out, m)
		}
	}
	return out
}

// Remove deletes the migration registered under name; tests use it.
func (r *Registry) Remove(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.migrations, name)
}

func (r *Registry) add(m *Migration) {
	if err := r.tryAdd(m); err != nil {
		panic(err)
	}
}

func (r *Registry) tryAdd(m *Migration) error {
	if m.Name == "" {
		return fmt.Errorf("migrate: a migration needs a name")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.migrations[m.Name]; dup {
		return fmt.Errorf("migrate: migration %q is already registered", m.Name)
	}
	r.migrations[m.Name] = m
	return nil
}

func newMigration(name string, up, down Func, file string, opts []Option) *Migration {
	m := &Migration{Name: name, Up: up, Down: down, WithinTransaction: true, Path: file}
	for _, o := range opts {
		o(m)
	}
	return m
}

// callerFile returns the source file of the caller of the registering
// function.
func callerFile() string {
	_, file, _, ok := runtime.Caller(2)
	if !ok {
		return ""
	}
	return file
}

// sqlStep returns a step running sql unprepared on the migration's
// connection; blank SQL does nothing.
func sqlStep(sql string) Func {
	if strings.TrimSpace(sql) == "" {
		return nil
	}
	return func(ctx context.Context, s *schema.Builder) error {
		return s.Connection().Unprepared(ctx, sql)
	}
}
