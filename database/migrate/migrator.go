package migrate

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// EventKind names a migration event.
type EventKind int

// The migration events, the source framework's Database\Events\Migration*.
const (
	// MigrationsStarted fires before a batch of migrations runs.
	MigrationsStarted EventKind = iota + 1
	// MigrationsEnded fires after a batch of migrations ran.
	MigrationsEnded
	// MigrationStarted fires before one migration step runs.
	MigrationStarted
	// MigrationEnded fires after one migration step ran.
	MigrationEnded
	// MigrationFailed fires when a migration step fails.
	MigrationFailed
	// MigrationSkipped fires for a migration whose ShouldRun is false.
	MigrationSkipped
	// NoPendingMigrations fires when there is nothing to run or roll back.
	NoPendingMigrations
)

// Event is a migration event. The migrator passes events to the
// callbacks registered with Listen; they do not go through the events
// dispatcher.
type Event struct {
	Kind EventKind
	// Method is "up" or "down".
	Method string
	// Migration is the migration's name; empty for MigrationsStarted,
	// MigrationsEnded and NoPendingMigrations.
	Migration string
	// Duration is set for MigrationEnded.
	Duration time.Duration
	// Err is set for MigrationFailed.
	Err error
	// Pretend and Step are the options of the run, for MigrationsStarted
	// and MigrationsEnded.
	Pretend, Step bool
}

// RunOptions configures Migrator.Run.
type RunOptions struct {
	// Paths selects the migrations; empty selects all (see
	// Migration.MatchesPath).
	Paths []string
	// Pretend writes the SQL each migration would run instead of running it.
	Pretend bool
	// Step records every migration in its own batch, so they can be rolled
	// back one by one.
	Step bool
}

// RollbackOptions configures Migrator.Rollback.
type RollbackOptions struct {
	// Paths selects the migrations that can be rolled back.
	Paths []string
	// Pretend writes the SQL instead of running it.
	Pretend bool
	// Step rolls back the last Step migrations instead of the last batch.
	Step int
	// Batch rolls back the migrations of that batch instead of the last one.
	Batch int
}

// ResetOptions configure Migrator.Reset.
type ResetOptions struct {
	// Paths selects the migrations that can be rolled back.
	Paths []string
	// Pretend writes the SQL instead of running it.
	Pretend bool
}

// MigrationStatus is one line of migrate:status.
type MigrationStatus struct {
	Name string
	// Ran reports whether the migration ran; Batch is its batch then.
	Ran   bool
	Batch int
	// Skipped reports a migration whose ShouldRun is false, evaluated only
	// for migrations before the first pending one.
	Skipped bool
	// Pending reports a migration that will run.
	Pending bool
}

// Migrator runs migrations, the source framework's Migrator.
type Migrator struct {
	registry *Registry
	repo     *Repository
	resolver Resolver

	mu         sync.RWMutex
	connection string
	output     Output
	listeners  []func(ctx context.Context, e Event)
	without    []string
}

// New returns a migrator running the migrations of registry, recording
// them in repo, on the connections of resolver.
func New(registry *Registry, repo *Repository, resolver Resolver) *Migrator {
	return &Migrator{registry: registry, repo: repo, resolver: resolver}
}

// Registry returns the migrator's registry.
func (m *Migrator) Registry() *Registry { return m.registry }

// Repository returns the migrator's repository.
func (m *Migrator) Repository() *Repository { return m.repo }

// SetOutput sets where progress is written; nil writes nothing.
func (m *Migrator) SetOutput(o Output) *Migrator {
	m.mu.Lock()
	m.output = o
	m.mu.Unlock()
	return m
}

func (m *Migrator) out() Output {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.output
}

// Listen registers a callback for the migration events.
func (m *Migrator) Listen(fn func(ctx context.Context, e Event)) {
	m.mu.Lock()
	m.listeners = append(m.listeners, fn)
	m.mu.Unlock()
}

func (m *Migrator) fire(ctx context.Context, e Event) {
	m.mu.RLock()
	ls := slices.Clone(m.listeners)
	m.mu.RUnlock()
	for _, fn := range ls {
		fn(ctx, e)
	}
}

// WithoutMigrations makes Run skip the named migrations (file names with
// an extension are accepted), the source framework's withoutMigrations.
func (m *Migrator) WithoutMigrations(names ...string) {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = Name(n)
	}
	m.mu.Lock()
	m.without = out
	m.mu.Unlock()
}

// SetConnection sets the connection migrations run on (unless a migration
// names its own) and the repository records them on; empty is the default.
func (m *Migrator) SetConnection(name string) {
	m.mu.Lock()
	m.connection = name
	m.mu.Unlock()
	m.repo.SetSource(name)
}

// Connection returns the connection set with SetConnection.
func (m *Migrator) Connection() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.connection
}

// UsingConnection runs fn with the migrator on the named connection, then
// restores the previous one.
func (m *Migrator) UsingConnection(name string, fn func() error) error {
	prev := m.Connection()
	m.SetConnection(name)
	defer m.SetConnection(prev)
	return fn()
}

// ResolveConnection returns the named connection, or the migrator's
// connection when name is empty.
func (m *Migrator) ResolveConnection(name string) (*database.Connection, error) {
	if name == "" {
		name = m.Connection()
	}
	if name == "" {
		return m.resolver.Connection()
	}
	return m.resolver.Connection(name)
}

// RepositoryExists reports whether the migrations table exists.
func (m *Migrator) RepositoryExists(ctx context.Context) (bool, error) {
	return m.repo.RepositoryExists(ctx)
}

// HasRunAnyMigrations reports whether the migrations table exists and
// records at least one migration.
func (m *Migrator) HasRunAnyMigrations(ctx context.Context) (bool, error) {
	ok, err := m.repo.RepositoryExists(ctx)
	if err != nil || !ok {
		return false, err
	}
	ran, err := m.repo.GetRan(ctx)
	return len(ran) > 0, err
}

// DeleteRepository drops the migrations table.
func (m *Migrator) DeleteRepository(ctx context.Context) error {
	return m.repo.DeleteRepository(ctx)
}

// Run runs the pending migrations selected by opts.Paths in name order and
// returns their names.
func (m *Migrator) Run(ctx context.Context, opts RunOptions) ([]string, error) {
	ran, err := m.repo.GetRan(ctx)
	if err != nil {
		return nil, err
	}
	pending := m.pendingMigrations(m.registry.Select(opts.Paths...), ran)
	names := make([]string, len(pending))
	for i, mg := range pending {
		names[i] = mg.Name
	}
	return names, m.RunPending(ctx, pending, opts)
}

func (m *Migrator) pendingMigrations(all []*Migration, ran []string) []*Migration {
	m.mu.RLock()
	skip := m.without
	m.mu.RUnlock()
	out := all[:0:0]
	for _, mg := range all {
		if !slices.Contains(ran, mg.Name) && !slices.Contains(skip, mg.Name) {
			out = append(out, mg)
		}
	}
	return out
}

// RunPending runs the given migrations "up" in one batch, or one batch per
// migration with opts.Step.
func (m *Migrator) RunPending(ctx context.Context, migrations []*Migration, opts RunOptions) error {
	out := m.out()
	if len(migrations) == 0 {
		m.fire(ctx, Event{Kind: NoPendingMigrations, Method: "up"})
		if out != nil {
			out.Info("Nothing to migrate")
		}
		return nil
	}
	batch, err := m.repo.GetNextBatchNumber(ctx)
	if err != nil {
		return err
	}
	m.fire(ctx, Event{Kind: MigrationsStarted, Method: "up", Pretend: opts.Pretend, Step: opts.Step})
	if out != nil {
		out.Info("Running migrations.")
	}
	for _, mg := range migrations {
		if err := m.runUp(ctx, mg, batch, opts.Pretend); err != nil {
			return err
		}
		if opts.Step {
			batch++
		}
	}
	m.fire(ctx, Event{Kind: MigrationsEnded, Method: "up", Pretend: opts.Pretend, Step: opts.Step})
	if out != nil {
		out.NewLine()
	}
	return nil
}

func (m *Migrator) runUp(ctx context.Context, mg *Migration, batch int, pretend bool) error {
	if pretend {
		return m.pretendToRun(ctx, mg, "up")
	}
	should, err := m.shouldRun(ctx, mg)
	if err != nil {
		return err
	}
	if !should {
		m.fire(ctx, Event{Kind: MigrationSkipped, Method: "up", Migration: mg.Name})
		if out := m.out(); out != nil {
			_ = out.Task(mg.Name, func() error { return console.ErrSkipped })
		}
		return nil
	}
	if err := m.writeMigrationTask(mg.Name, func() error { return m.runMigration(ctx, mg, "up") }); err != nil {
		return err
	}
	// Record the migration so it does not run again.
	return m.repo.Log(ctx, mg.Name, batch)
}

// Rollback rolls back the last batch (or opts.Step migrations, or batch
// opts.Batch) and returns the names of the migrations it rolled back.
func (m *Migrator) Rollback(ctx context.Context, opts RollbackOptions) ([]string, error) {
	var (
		rows []Ran
		err  error
	)
	switch {
	case opts.Step > 0:
		rows, err = m.repo.GetMigrations(ctx, opts.Step)
	case opts.Batch > 0:
		rows, err = m.repo.GetMigrationsByBatch(ctx, opts.Batch)
	default:
		rows, err = m.repo.GetLast(ctx)
	}
	if err != nil {
		return nil, err
	}
	out := m.out()
	if len(rows) == 0 {
		m.fire(ctx, Event{Kind: NoPendingMigrations, Method: "down"})
		if out != nil {
			out.Info("Nothing to rollback.")
		}
		return nil, nil
	}
	names, err := m.rollbackMigrations(ctx, rows, opts.Paths, opts.Pretend)
	if err == nil && out != nil {
		out.NewLine()
	}
	return names, err
}

// Reset rolls back every migration that ran, newest first, and returns
// their names.
func (m *Migrator) Reset(ctx context.Context, opts ResetOptions) ([]string, error) {
	paths, pretend := opts.Paths, opts.Pretend
	ran, err := m.repo.GetRan(ctx)
	if err != nil {
		return nil, err
	}
	out := m.out()
	if len(ran) == 0 {
		if out != nil {
			out.Info("Nothing to rollback.")
		}
		return nil, nil
	}
	rows := make([]Ran, len(ran))
	for i, name := range ran {
		rows[len(ran)-1-i] = Ran{Migration: name}
	}
	names, err := m.rollbackMigrations(ctx, rows, paths, pretend)
	if err == nil && out != nil {
		out.NewLine()
	}
	return names, err
}

func (m *Migrator) rollbackMigrations(ctx context.Context, rows []Ran, paths []string, pretend bool) ([]string, error) {
	files := map[string]*Migration{}
	for _, mg := range m.registry.Select(paths...) {
		files[mg.Name] = mg
	}
	out := m.out()
	m.fire(ctx, Event{Kind: MigrationsStarted, Method: "down", Pretend: pretend})
	if out != nil {
		out.Info("Rolling back migrations.")
	}
	var rolledBack []string
	for _, row := range rows {
		mg, ok := files[row.Migration]
		if !ok {
			if out != nil {
				out.TwoColumnDetail(row.Migration, "<fg=yellow;options=bold>Migration not found</>")
			}
			continue
		}
		rolledBack = append(rolledBack, mg.Name)
		if err := m.runDown(ctx, mg, pretend); err != nil {
			return rolledBack, err
		}
	}
	m.fire(ctx, Event{Kind: MigrationsEnded, Method: "down", Pretend: pretend})
	return rolledBack, nil
}

func (m *Migrator) runDown(ctx context.Context, mg *Migration, pretend bool) error {
	if pretend {
		return m.pretendToRun(ctx, mg, "down")
	}
	if err := m.writeMigrationTask(mg.Name, func() error { return m.runMigration(ctx, mg, "down") }); err != nil {
		return err
	}
	// Forget the migration so a later run applies it again.
	return m.repo.Delete(ctx, mg.Name)
}

// step returns the up or down step of mg.
func step(mg *Migration, method string) Func {
	if method == "up" {
		return mg.Up
	}
	return mg.Down
}

func (m *Migrator) runMigration(ctx context.Context, mg *Migration, method string) error {
	conn, err := m.ResolveConnection(mg.Connection)
	if err != nil {
		return err
	}
	s := schema.For(conn)
	fn := step(mg, method)
	callback := func(ctx context.Context) error {
		if fn == nil {
			return nil
		}
		if err := s.Err(); err != nil {
			return err
		}
		m.fire(ctx, Event{Kind: MigrationStarted, Method: method, Migration: mg.Name})
		start := time.Now()
		if err := fn(database.WithConnection(ctx, conn.Name()), s); err != nil {
			return err
		}
		m.fire(ctx, Event{Kind: MigrationEnded, Method: method, Migration: mg.Name, Duration: time.Since(start)})
		return nil
	}
	if mg.WithinTransaction && s.Grammar().SupportsSchemaTransactions() {
		err = conn.Transaction(ctx, callback)
	} else {
		err = callback(ctx)
	}
	if err != nil {
		m.fire(ctx, Event{Kind: MigrationFailed, Method: method, Migration: mg.Name, Err: err})
	}
	return err
}

// pretendToRun writes the migration's name and the SQL its step would run.
func (m *Migrator) pretendToRun(ctx context.Context, mg *Migration, method string) error {
	queries, err := m.Queries(ctx, mg, method)
	if err != nil {
		return err
	}
	if out := m.out(); out != nil {
		out.TwoColumnDetail(mg.Name, "")
		sqls := make([]string, len(queries))
		for i, q := range queries {
			sqls[i] = q.SQL
		}
		out.BulletList(sqls...)
	}
	return nil
}

// Queries returns the queries the up or down step of mg would run,
// collected with the connection's pretend mode.
func (m *Migrator) Queries(ctx context.Context, mg *Migration, method string) ([]database.LoggedQuery, error) {
	conn, err := m.ResolveConnection(mg.Connection)
	if err != nil {
		return nil, err
	}
	s := schema.For(conn)
	if err := s.Err(); err != nil {
		return nil, err
	}
	// Resolve the server version first, so the grammar's version query is
	// not reported as part of the migration.
	s.ServerVersion(ctx)
	fn := step(mg, method)
	return conn.Pretend(ctx, func(ctx context.Context) error {
		if fn == nil {
			return nil
		}
		return fn(database.WithConnection(ctx, conn.Name()), s)
	})
}

func (m *Migrator) shouldRun(ctx context.Context, mg *Migration) (bool, error) {
	if mg.ShouldRun == nil {
		return true, nil
	}
	conn, err := m.ResolveConnection(mg.Connection)
	if err != nil {
		return false, err
	}
	return mg.ShouldRun(database.WithConnection(ctx, conn.Name()), schema.For(conn)), nil
}

// ShouldSkip reports whether the migration's ShouldRun is false.
func (m *Migrator) ShouldSkip(ctx context.Context, mg *Migration) (bool, error) {
	should, err := m.shouldRun(ctx, mg)
	return !should, err
}

// Status returns the status of each migration selected by paths, the data
// of migrate:status.
func (m *Migrator) Status(ctx context.Context, paths ...string) ([]MigrationStatus, error) {
	batches, err := m.repo.GetMigrationBatches(ctx)
	if err != nil {
		return nil, err
	}
	var out []MigrationStatus
	hasPending := false
	for _, mg := range m.registry.Select(paths...) {
		st := MigrationStatus{Name: mg.Name}
		if b, ok := batches[mg.Name]; ok {
			st.Ran, st.Batch = true, b
		} else {
			skip := false
			if !hasPending {
				if skip, err = m.ShouldSkip(ctx, mg); err != nil {
					return nil, err
				}
			}
			if skip {
				st.Skipped = true
			} else {
				hasPending = true
				st.Pending = true
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// writeMigrationTask runs task as a Task component, or with RUNNING and
// DONE/FAIL lines in verbose mode, like the source framework.
func (m *Migrator) writeMigrationTask(name string, task func() error) error {
	out := m.out()
	if out == nil {
		return task()
	}
	if !out.Verbose() {
		return out.Task(name, task)
	}
	out.TwoColumnDetail(name, "<fg=yellow;options=bold>RUNNING</>")
	start := time.Now()
	err := task()
	result := "<fg=green;options=bold>DONE</>"
	if err != nil {
		result = "<fg=red;options=bold>FAIL</>"
	}
	out.TwoColumnDetail(name, "<fg=gray>"+runTimeForHumans(time.Since(start))+"</> "+result)
	return err
}
