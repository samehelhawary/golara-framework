package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// DBResolver resolves database connections; *database.Manager is one.
type DBResolver interface {
	Connection(name ...string) (*database.Connection, error)
}

// DatabaseOptions configure a database store.
type DatabaseOptions struct {
	Connection string // "" for the default connection
	Prefix     string // of the tables' names, "workflow_" by default
}

// Database is a Store in tables (see CreateTables) shared by every
// process of the application: the "database" store.
type Database struct {
	db   DBResolver
	opts DatabaseOptions
}

var _ Store = (*Database)(nil)

// NewDatabase returns a database store.
func NewDatabase(db DBResolver, opts DatabaseOptions) *Database {
	if opts.Prefix == "" {
		opts.Prefix = "workflow_"
	}
	return &Database{db: db, opts: opts}
}

// The tables of the database store, after the prefix.
const (
	tableRuns    = "runs"
	tableSteps   = "steps"
	tableKeys    = "keys"
	tableResumes = "resumes"
	tableAttrs   = "attributes"
)

// CreateTables creates the database store's tables with prefix
// ("workflow_" when empty), as the migration make:workflow-tables
// writes does.
func CreateTables(ctx context.Context, s *schema.Builder, prefix string) error {
	if prefix == "" {
		prefix = "workflow_"
	}
	if err := s.Create(ctx, prefix+tableRuns, func(t *schema.Blueprint) {
		t.String("id", 36).Primary()
		t.String("name")
		t.String("status", 20)
		t.LongText("input")
		t.LongText("output").Nullable()
		t.Text("error").Nullable()
		t.String("connection").Nullable()
		t.String("queue").Nullable()
		t.String("once_key").Nullable()
		t.Boolean("purge_when_completed").Default(false)
		t.String("lease_owner", 36).Nullable()
		t.BigInteger("lease_until").Nullable()
		t.BigInteger("wake_at").Nullable()
		t.BigInteger("created_at")
		t.BigInteger("updated_at")
		t.BigInteger("finished_at").Nullable()
		t.Index([]string{"status", "wake_at"})
		t.Index([]string{"name", "created_at"})
	}); err != nil {
		return err
	}
	if err := s.Create(ctx, prefix+tableSteps, func(t *schema.Blueprint) {
		t.String("run_id", 36)
		t.Integer("seq")
		t.String("name")
		t.String("kind", 20)
		t.String("status", 20)
		t.Integer("tries")
		t.LongText("result").Nullable()
		t.Text("error").Nullable()
		t.BigInteger("wake_at").Nullable()
		t.BigInteger("started_at").Nullable()
		t.BigInteger("finished_at").Nullable()
		t.Primary([]string{"run_id", "seq"})
	}); err != nil {
		return err
	}
	if err := s.Create(ctx, prefix+tableKeys, func(t *schema.Blueprint) {
		t.String("once_key").Primary()
		t.String("run_id", 36).Index()
	}); err != nil {
		return err
	}
	if err := s.Create(ctx, prefix+tableResumes, func(t *schema.Blueprint) {
		t.String("run_id", 36)
		t.String("wait_name")
		t.LongText("payload")
		t.BigInteger("created_at")
		t.Primary([]string{"run_id", "wait_name"})
	}); err != nil {
		return err
	}
	return s.Create(ctx, prefix+tableAttrs, func(t *schema.Blueprint) {
		t.String("run_id", 36)
		t.String("attr_key")
		t.String("attr_value")
		t.Primary([]string{"run_id", "attr_key"})
		t.Index([]string{"attr_key", "attr_value"})
	})
}

// DropTables drops the database store's tables.
func DropTables(ctx context.Context, s *schema.Builder, prefix string) error {
	if prefix == "" {
		prefix = "workflow_"
	}
	for _, t := range []string{tableAttrs, tableResumes, tableKeys, tableSteps, tableRuns} {
		if err := s.DropIfExists(ctx, prefix+t); err != nil {
			return err
		}
	}
	return nil
}

func (s *Database) conn() (*database.Connection, error) {
	if s.opts.Connection == "" {
		return s.db.Connection()
	}
	return s.db.Connection(s.opts.Connection)
}

func (s *Database) table(c *database.Connection, name string) *query.Builder {
	return query.Table(c, s.opts.Prefix+name).UseWriteConnection()
}

// CreateRun implements Store.
func (s *Database) CreateRun(ctx context.Context, run RunRecord, key string) (string, bool, error) {
	c, err := s.conn()
	if err != nil {
		return "", false, err
	}
	insert := func(ctx context.Context) error {
		return s.table(c, tableRuns).Insert(ctx, map[string]any{
			"id": run.ID, "name": run.Name, "status": run.Status, "input": string(run.Input),
			"output": nil, "error": nil, "connection": nullable(run.Connection), "queue": nullable(run.Queue),
			"once_key": nullable(key), "purge_when_completed": run.PurgeWhenCompleted,
			"lease_owner": nil, "lease_until": nil, "wake_at": millis(run.WakeAt),
			"created_at": run.CreatedAt.UnixMilli(), "updated_at": run.UpdatedAt.UnixMilli(), "finished_at": nil,
		})
	}
	if key == "" {
		return run.ID, true, insert(ctx)
	}
	id, created := run.ID, true
	err = c.Transaction(ctx, func(ctx context.Context) error {
		n, err := s.table(c, tableKeys).InsertOrIgnore(ctx, map[string]any{"once_key": key, "run_id": run.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			r, ok, err := s.table(c, tableKeys).Where("once_key", key).First(ctx, "run_id")
			if err != nil {
				return err
			}
			if ok {
				id, created = asString(r.Value("run_id")), false
				return nil
			}
			return fmt.Errorf("workflow: the key %q is taken by a run that is gone", key)
		}
		return insert(ctx)
	})
	if err != nil {
		return "", false, err
	}
	return id, created, nil
}

// Run implements Store.
func (s *Database) Run(ctx context.Context, id string) (RunRecord, bool, error) {
	c, err := s.conn()
	if err != nil {
		return RunRecord{}, false, err
	}
	r, ok, err := s.table(c, tableRuns).Where("id", id).First(ctx)
	if err != nil || !ok {
		return RunRecord{}, false, err
	}
	return runFrom(r), true, nil
}

func runFrom(r database.Record) RunRecord {
	return RunRecord{
		ID:                 asString(r.Value("id")),
		Name:               asString(r.Value("name")),
		Status:             asString(r.Value("status")),
		Input:              asRaw(r.Value("input")),
		Output:             asRaw(r.Value("output")),
		Error:              asString(r.Value("error")),
		Connection:         asString(r.Value("connection")),
		Queue:              asString(r.Value("queue")),
		Key:                asString(r.Value("once_key")),
		PurgeWhenCompleted: asInt(r.Value("purge_when_completed")) != 0,
		WakeAt:             asTime(r.Value("wake_at")),
		LeaseUntil:         asTime(r.Value("lease_until")),
		CreatedAt:          asTime(r.Value("created_at")),
		UpdatedAt:          asTime(r.Value("updated_at")),
		FinishedAt:         asTime(r.Value("finished_at")),
	}
}

// Claim implements Store.
func (s *Database) Claim(ctx context.Context, id, owner string, now, until time.Time) (bool, error) {
	c, err := s.conn()
	if err != nil {
		return false, err
	}
	n, err := s.table(c, tableRuns).
		Where("id", id).
		WhereNotIn("status", finishedStatuses).
		WhereNested(func(q *query.Builder) {
			q.WhereNull("lease_until").OrWhere("lease_until", "<", now.UnixMilli())
		}).
		Update(ctx, map[string]any{
			"lease_owner": owner, "lease_until": until.UnixMilli(),
			"status": StatusRunning, "updated_at": now.UnixMilli(),
		})
	return n > 0, err
}

// Renew implements Store.
func (s *Database) Renew(ctx context.Context, id, owner string, until time.Time) (bool, error) {
	c, err := s.conn()
	if err != nil {
		return false, err
	}
	n, err := s.table(c, tableRuns).Where("id", id).Where("lease_owner", owner).
		Update(ctx, map[string]any{"lease_until": until.UnixMilli()})
	if err != nil || n > 0 {
		return n > 0, err
	}
	// Some databases count only changed rows: check the owner.
	ok, err := s.table(c, tableRuns).Where("id", id).Where("lease_owner", owner).Exists(ctx)
	return ok, err
}

// Release implements Store.
func (s *Database) Release(ctx context.Context, id, owner string, u RunUpdate) (bool, error) {
	c, err := s.conn()
	if err != nil {
		return false, err
	}
	values := map[string]any{
		"lease_owner": nil, "lease_until": nil, "status": u.Status, "error": nullable(u.Error),
		"wake_at": millis(u.WakeAt), "updated_at": u.Now.UnixMilli(),
	}
	if u.Output != nil {
		values["output"] = string(u.Output)
	}
	finished := Finished(u.Status)
	if finished {
		values["finished_at"] = u.Now.UnixMilli()
	}
	var released bool
	err = c.Transaction(ctx, func(ctx context.Context) error {
		n, err := s.table(c, tableRuns).Where("id", id).Where("lease_owner", owner).Update(ctx, values)
		if err != nil || n == 0 {
			return err
		}
		released = true
		if !finished {
			return nil
		}
		_, err = s.table(c, tableKeys).Where("run_id", id).Delete(ctx)
		return err
	})
	return released, err
}

// Steps implements Store.
func (s *Database) Steps(ctx context.Context, id string) ([]StepRecord, error) {
	c, err := s.conn()
	if err != nil {
		return nil, err
	}
	rows, err := s.table(c, tableSteps).Where("run_id", id).OrderBy("seq").Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]StepRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, StepRecord{
			Seq:        int(asInt(r.Value("seq"))),
			Name:       asString(r.Value("name")),
			Kind:       asString(r.Value("kind")),
			Status:     asString(r.Value("status")),
			Tries:      int(asInt(r.Value("tries"))),
			Result:     asRaw(r.Value("result")),
			Error:      asString(r.Value("error")),
			WakeAt:     asTime(r.Value("wake_at")),
			StartedAt:  asTime(r.Value("started_at")),
			FinishedAt: asTime(r.Value("finished_at")),
		})
	}
	return out, nil
}

// SaveStep implements Store.
func (s *Database) SaveStep(ctx context.Context, id string, st StepRecord) error {
	c, err := s.conn()
	if err != nil {
		return err
	}
	var result any
	if st.Result != nil {
		result = string(st.Result)
	}
	_, err = s.table(c, tableSteps).Upsert(ctx, []map[string]any{{
		"run_id": id, "seq": st.Seq, "name": st.Name, "kind": st.Kind, "status": st.Status,
		"tries": st.Tries, "result": result, "error": nullable(st.Error),
		"wake_at": millis(st.WakeAt), "started_at": millis(st.StartedAt), "finished_at": millis(st.FinishedAt),
	}}, []string{"run_id", "seq"}, []any{"name", "kind", "status", "tries", "result", "error", "wake_at", "started_at", "finished_at"})
	return err
}

// AddResume implements Store.
func (s *Database) AddResume(ctx context.Context, id, name string, payload json.RawMessage, now time.Time) (bool, error) {
	c, err := s.conn()
	if err != nil {
		return false, err
	}
	n, err := s.table(c, tableResumes).InsertOrIgnore(ctx, map[string]any{
		"run_id": id, "wait_name": name, "payload": string(payload), "created_at": now.UnixMilli(),
	})
	return n > 0, err
}

// Resume implements Store.
func (s *Database) Resume(ctx context.Context, id, name string) (json.RawMessage, bool, error) {
	c, err := s.conn()
	if err != nil {
		return nil, false, err
	}
	r, ok, err := s.table(c, tableResumes).Where("run_id", id).Where("wait_name", name).First(ctx, "payload")
	if err != nil || !ok {
		return nil, false, err
	}
	p := asRaw(r.Value("payload"))
	if p == nil {
		p = json.RawMessage("null")
	}
	return p, true, nil
}

// Cancel implements Store.
func (s *Database) Cancel(ctx context.Context, id string, now time.Time) (bool, error) {
	c, err := s.conn()
	if err != nil {
		return false, err
	}
	var done bool
	err = c.Transaction(ctx, func(ctx context.Context) error {
		n, err := s.table(c, tableRuns).Where("id", id).WhereNotIn("status", finishedStatuses).Update(ctx, map[string]any{
			"status": StatusCancelled, "lease_owner": nil, "lease_until": nil, "wake_at": nil,
			"updated_at": now.UnixMilli(), "finished_at": now.UnixMilli(),
		})
		if err != nil || n == 0 {
			return err
		}
		done = true
		_, err = s.table(c, tableKeys).Where("run_id", id).Delete(ctx)
		return err
	})
	return done, err
}

var finishedStatuses = []string{StatusCompleted, StatusFailed, StatusCancelled}

// Reopen implements Store.
func (s *Database) Reopen(ctx context.Context, id string, now time.Time) (bool, error) {
	c, err := s.conn()
	if err != nil {
		return false, err
	}
	var done bool
	err = c.Transaction(ctx, func(ctx context.Context) error {
		r, ok, err := s.table(c, tableRuns).Where("id", id).Where("status", StatusFailed).First(ctx, "once_key")
		if err != nil || !ok {
			return err
		}
		if key := asString(r.Value("once_key")); key != "" {
			n, err := s.table(c, tableKeys).InsertOrIgnore(ctx, map[string]any{"once_key": key, "run_id": id})
			if err != nil {
				return err
			}
			if n == 0 {
				k, _, err := s.table(c, tableKeys).Where("once_key", key).First(ctx, "run_id")
				if err != nil {
					return err
				}
				if other := asString(k.Value("run_id")); other != id {
					return fmt.Errorf("%w: %q (run %s)", ErrKeyTaken, key, other)
				}
			}
		}
		n, err := s.table(c, tableRuns).Where("id", id).Where("status", StatusFailed).Update(ctx, map[string]any{
			"status": StatusRunning, "error": nil, "output": nil, "wake_at": nil,
			"updated_at": now.UnixMilli(), "finished_at": nil,
		})
		if err != nil || n == 0 {
			return err
		}
		done = true
		_, err = s.table(c, tableSteps).Where("run_id", id).Where("status", StepFailed).Update(ctx, map[string]any{
			"status": StepRetrying, "tries": 0, "wake_at": nil, "finished_at": nil,
		})
		return err
	})
	return done, err
}

// List implements Store.
func (s *Database) List(ctx context.Context, q Query) ([]RunRecord, error) {
	c, err := s.conn()
	if err != nil {
		return nil, err
	}
	b := s.table(c, tableRuns)
	if q.Status != "" {
		b.Where("status", q.Status)
	}
	if q.Name != "" {
		b.Where("name", q.Name)
	}
	for k, v := range q.Attributes {
		b.WhereIn("id", func(sub *query.Builder) {
			sub.From(s.opts.Prefix+tableAttrs).Select("run_id").Where("attr_key", k).Where("attr_value", v)
		})
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	rows, err := b.OrderByDesc("id").Limit(limit).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RunRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, runFrom(r))
	}
	return out, nil
}

// Stalled implements Store.
func (s *Database) Stalled(ctx context.Context, overdue time.Time, limit int) ([]RunRecord, error) {
	c, err := s.conn()
	if err != nil {
		return nil, err
	}
	ms := overdue.UnixMilli()
	b := s.table(c, tableRuns).
		WhereNotIn("status", finishedStatuses).
		WhereNested(func(q *query.Builder) {
			q.WhereNull("lease_until").OrWhere("lease_until", "<", ms)
		}).
		WhereNested(func(q *query.Builder) {
			q.WhereNested(func(q *query.Builder) {
				q.WhereIn("status", []string{StatusPending, StatusRunning}).Where("updated_at", "<", ms).
					WhereNested(func(q *query.Builder) { q.WhereNull("wake_at").OrWhere("wake_at", "<", ms) })
			}).WhereNested(func(q *query.Builder) {
				q.WhereIn("status", []string{StatusSleeping, StatusWaiting}).WhereNotNull("wake_at").Where("wake_at", "<", ms)
			}, "or")
		}).
		OrderBy("id")
	if limit > 0 {
		b.Limit(limit)
	}
	rows, err := b.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RunRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, runFrom(r))
	}
	return out, nil
}

// Delete implements Store.
func (s *Database) Delete(ctx context.Context, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	c, err := s.conn()
	if err != nil {
		return err
	}
	return c.Transaction(ctx, func(ctx context.Context) error {
		for _, t := range []string{tableAttrs, tableResumes, tableKeys, tableSteps} {
			if _, err := s.table(c, t).WhereIn("run_id", ids).Delete(ctx); err != nil {
				return err
			}
		}
		_, err := s.table(c, tableRuns).WhereIn("id", ids).Delete(ctx)
		return err
	})
}

// Prune implements Store.
func (s *Database) Prune(ctx context.Context, before time.Time, limit int) (int, error) {
	c, err := s.conn()
	if err != nil {
		return 0, err
	}
	b := s.table(c, tableRuns).WhereIn("status", finishedStatuses).Where("finished_at", "<=", before.UnixMilli()).OrderBy("id")
	if limit > 0 {
		b.Limit(limit)
	}
	ids, err := b.Pluck(ctx, "id")
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = asString(id)
	}
	return len(list), s.Delete(ctx, list...)
}

// SetAttributes implements Store.
func (s *Database) SetAttributes(ctx context.Context, id string, attrs map[string]string) error {
	if len(attrs) == 0 {
		return nil
	}
	c, err := s.conn()
	if err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(attrs))
	for k, v := range attrs {
		rows = append(rows, map[string]any{"run_id": id, "attr_key": k, "attr_value": v})
	}
	_, err = s.table(c, tableAttrs).Upsert(ctx, rows, []string{"run_id", "attr_key"}, []any{"attr_value"})
	return err
}

// Attributes implements Store.
func (s *Database) Attributes(ctx context.Context, id string) (map[string]string, error) {
	c, err := s.conn()
	if err != nil {
		return nil, err
	}
	rows, err := s.table(c, tableAttrs).Where("run_id", id).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[asString(r.Value("attr_key"))] = asString(r.Value("attr_value"))
	}
	return out, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func millis(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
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
	return fmt.Sprint(v)
}

func asRaw(v any) json.RawMessage {
	s := asString(v)
	if s == "" {
		return nil
	}
	return json.RawMessage(s)
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case bool:
		if x {
			return 1
		}
		return 0
	case int64:
		return x
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case uint64:
		return int64(x) //nolint:gosec // times and counters fit
	case uint32:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

func asTime(v any) time.Time {
	if v == nil {
		return time.Time{}
	}
	if ms := asInt(v); ms != 0 {
		return time.UnixMilli(ms)
	}
	return time.Time{}
}
