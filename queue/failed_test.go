package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	golaraerrors "github.com/samehelhawary/golara-framework/errors"

	"github.com/samehelhawary/golara-framework/internal/dbtest"
)

// failedStore is a provider under test with its clock.
type failedStore struct {
	repo  FailedJobRepository
	clock *fakeClock
	uuids bool // ids are the payloads' uuids
}

type storeMaker func(t *testing.T) failedStore

func failedPayload(uuid string) []byte {
	return []byte(`{"uuid":"` + uuid + `","displayName":"App.Job","job":"golara","data":{"commandName":"App.Job","command":{}}}`)
}

func mustCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func logJob(t *testing.T, s failedStore, uuid, conn, queue string) string {
	t.Helper()
	id, err := s.repo.Log(context.Background(), conn, queue, failedPayload(uuid), errors.New("boom "+uuid))
	mustCheck(t, err)
	if s.uuids && id != uuid {
		t.Fatalf("id %q, want the uuid %q", id, uuid)
	}
	return id
}

// runFailedScenarios ports the shared cases of the source framework's
// DatabaseFailedJobProviderTest, DatabaseUuidFailedJobProviderTest and
// FileFailedJobProviderTest.
func runFailedScenarios(t *testing.T, mk storeMaker) {
	ctx := context.Background()

	// Source: FileFailedJobProviderTest::testEmptyFailedJobsByDefault
	t.Run("empty", func(t *testing.T) {
		s := mk(t)
		all, err := s.repo.All(ctx)
		mustCheck(t, err)
		ids, err := s.repo.IDs(ctx, "")
		mustCheck(t, err)
		if len(all) != 0 || len(ids) != 0 {
			t.Errorf("all %v ids %v", all, ids)
		}
		// Source: FileFailedJobProviderTest::testNullIsReturnedIfJobNotFound
		j, err := s.repo.Find(ctx, "missing")
		if err != nil || j != nil {
			t.Errorf("find %v %v", j, err)
		}
	})

	// Source: testCanGetAllFailedJobIds, testCanGetAllFailedJobs,
	// testCanRetrieveFailedJobsById, testCanProperlyLogFailedJob
	t.Run("log, list and find", func(t *testing.T) {
		s := mk(t)
		a := logJob(t, s, "uuid-a", "database", "default")
		s.clock.now = s.clock.now.Add(time.Second)
		b := logJob(t, s, "uuid-b", "redis", "emails")
		ids, err := s.repo.IDs(ctx, "")
		mustCheck(t, err)
		if !slices.Equal(ids, []string{b, a}) {
			t.Errorf("ids %v, want newest first %v", ids, []string{b, a})
		}
		ids, err = s.repo.IDs(ctx, "emails")
		mustCheck(t, err)
		if !slices.Equal(ids, []string{b}) {
			t.Errorf("queue ids %v", ids)
		}
		all, err := s.repo.All(ctx)
		mustCheck(t, err)
		if len(all) != 2 || all[0].ID != b || all[1].ID != a {
			t.Fatalf("all %+v", all)
		}
		j, err := s.repo.Find(ctx, a)
		mustCheck(t, err)
		if j == nil || j.ID != a || j.Connection != "database" || j.Queue != "default" ||
			string(j.Payload) != string(failedPayload("uuid-a")) || !strings.Contains(j.Exception, "boom uuid-a") {
			t.Fatalf("find %+v", j)
		}
		if !j.FailedAt.Equal(time.Unix(1_700_000_000, 0)) {
			t.Errorf("failed at %v", j.FailedAt)
		}
	})

	// Source: testCanRemoveFailedJobsById, testCanForgetFailedJobs
	t.Run("forget", func(t *testing.T) {
		s := mk(t)
		a := logJob(t, s, "uuid-a", "c", "q")
		b := logJob(t, s, "uuid-b", "c", "q")
		ok, err := s.repo.Forget(ctx, a)
		mustCheck(t, err)
		if !ok {
			t.Error("forget reported missing")
		}
		ok, err = s.repo.Forget(ctx, a)
		mustCheck(t, err)
		if ok {
			t.Error("forget twice reported found")
		}
		ids, _ := s.repo.IDs(ctx, "")
		if !slices.Equal(ids, []string{b}) {
			t.Errorf("ids %v", ids)
		}
	})

	// Source: testCanFlushFailedJobs, testCanFlushFailedJobsForASingleQueue,
	// testCanFlushFailedJobsForASingleQueueByHours
	t.Run("flush", func(t *testing.T) {
		s := mk(t)
		logJob(t, s, "old-default", "c", "default")
		logJob(t, s, "old-other", "c", "other")
		s.clock.now = s.clock.now.Add(2 * time.Hour)
		logJob(t, s, "new-default", "c", "default")
		logJob(t, s, "new-other", "c", "other")
		s.clock.now = s.clock.now.Add(time.Minute)

		mustCheck(t, s.repo.Flush(ctx, 1, "default"))
		ids, _ := s.repo.IDs(ctx, "")
		if len(ids) != 3 || slices.ContainsFunc(ids, func(id string) bool { return id == "old-default" }) && s.uuids {
			t.Errorf("after flush of old default jobs: %v", ids)
		}
		mustCheck(t, s.repo.Flush(ctx, 0, "other"))
		ids, _ = s.repo.IDs(ctx, "")
		if len(ids) != 1 {
			t.Errorf("after flush of the other queue: %v", ids)
		}
		mustCheck(t, s.repo.Flush(ctx, 0, ""))
		ids, _ = s.repo.IDs(ctx, "")
		if len(ids) != 0 {
			t.Errorf("after flush: %v", ids)
		}
	})

	// Source: testCanPruneFailedJobs, testCanPruneFailedJobsWithRelativeHours(AndMinutes)
	t.Run("prune", func(t *testing.T) {
		s := mk(t)
		p := s.repo.(PrunableFailedJobProvider)
		logJob(t, s, "a", "c", "q")
		s.clock.now = s.clock.now.Add(3 * time.Hour)
		logJob(t, s, "b", "c", "q")
		n, err := p.Prune(ctx, s.clock.now.Add(-2*time.Hour))
		mustCheck(t, err)
		if n != 1 {
			t.Errorf("pruned %d, want 1", n)
		}
		n, err = p.Prune(ctx, s.clock.now.Add(time.Hour))
		mustCheck(t, err)
		if n != 1 {
			t.Errorf("pruned %d, want 1", n)
		}
	})

	// Source: testJobsCanBeCounted, testJobsCanBeCountedByConnection,
	// testJobsCanBeCountedByQueue, testJobsCanBeCountedByQueueAndConnection
	t.Run("count", func(t *testing.T) {
		s := mk(t)
		c := s.repo.(CountableFailedJobProvider)
		n, err := c.Count(ctx, "", "")
		mustCheck(t, err)
		if n != 0 {
			t.Errorf("count %d", n)
		}
		logJob(t, s, "a", "database", "default")
		logJob(t, s, "b", "database", "alpha")
		logJob(t, s, "c", "redis", "alpha")
		for _, tc := range []struct {
			conn, queue string
			want        int64
		}{{"", "", 3}, {"database", "", 2}, {"", "alpha", 2}, {"redis", "alpha", 1}, {"redis", "default", 0}} {
			n, err := c.Count(ctx, tc.conn, tc.queue)
			mustCheck(t, err)
			if n != tc.want {
				t.Errorf("count(%q, %q) = %d, want %d", tc.conn, tc.queue, n, tc.want)
			}
		}
	})
}

func newFileStore(t *testing.T) failedStore {
	clk := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	p := NewFileFailedJobProvider(filepath.Join(t.TempDir(), "sub", "failed-jobs.json"), 0).WithClock(clk.Now)
	return failedStore{repo: p, clock: clk, uuids: true}
}

func TestFileFailedJobProvider(t *testing.T) {
	runFailedScenarios(t, newFileStore)
	runFailedScenarios(t, func(t *testing.T) failedStore {
		s := newFileStore(t)
		s.repo.(*FileFailedJobProvider).WithLocks(func() cache.LockProvider { return cache.NewMemory() })
		return s
	})
}

// The file keeps the source framework's format and the latest limit jobs.
// Source: FileFailedJobProviderTest::testCanLogFailedJobs
func TestFileFailedJobProviderFormat(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "failed.json")
	clk := &fakeClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	p := NewFileFailedJobProvider(path, 2).WithClock(clk.Now)
	if p.Path() != path {
		t.Error(p.Path())
	}
	for _, id := range []string{"a", "b", "c"} {
		if _, err := p.Log(ctx, "conn", "q", failedPayload(id), errors.New("x")); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	mustCheck(t, err)
	var raw []map[string]any
	mustCheck(t, json.Unmarshal(b, &raw))
	if len(raw) != 2 || raw[0]["id"] != "c" || raw[1]["id"] != "b" {
		t.Fatalf("file %s", b)
	}
	if raw[0]["failed_at"] != "2026-01-02 03:04:05" || raw[0]["failed_at_timestamp"] != float64(clk.now.Unix()) {
		t.Errorf("dates %v %v", raw[0]["failed_at"], raw[0]["failed_at_timestamp"])
	}
	if !strings.HasPrefix(string(b), "[\n    {") {
		t.Errorf("not pretty printed with four spaces: %s", b)
	}

	// A file written by the source framework (escaped slashes, no
	// timestamp) is read.
	php := `[{"id":"p","connection":"redis","queue":"default","payload":"{\"uuid\":\"p\",\"job\":\"Illuminate\\\/Queue\\\/CallQueuedHandler@call\"}","exception":"Exception: x in \/app\/Job.php:12","failed_at":"2026-01-02 03:04:05"}]`
	mustCheck(t, os.WriteFile(path, []byte(php), 0o600))
	all, err := p.All(ctx)
	mustCheck(t, err)
	if len(all) != 1 || all[0].Exception != "Exception: x in /app/Job.php:12" || all[0].FailedAt.IsZero() ||
		JobName(all[0].Payload) != "Illuminate/Queue/CallQueuedHandler@call" {
		t.Errorf("php file read as %+v", all)
	}

	// Empty, blank and non-list files hold no jobs.
	for _, content := range []string{"", "  \n", `{"a":1}`} {
		mustCheck(t, os.WriteFile(path, []byte(content), 0o600))
		all, err := p.All(ctx)
		if err != nil || len(all) != 0 {
			t.Errorf("%q: %v %v", content, all, err)
		}
	}
	// An unreadable path fails.
	bad := NewFileFailedJobProvider(t.TempDir(), 0)
	if _, err := bad.All(ctx); err == nil {
		t.Error("a directory was read as a file")
	}
	if _, err := bad.Log(ctx, "c", "q", failedPayload("x"), nil); err == nil {
		t.Error("a directory was written as a file")
	}
	for name, fn := range map[string]func() error{
		"ids":    func() error { _, err := bad.IDs(ctx, ""); return err },
		"find":   func() error { _, err := bad.Find(ctx, "x"); return err },
		"forget": func() error { _, err := bad.Forget(ctx, "x"); return err },
		"count":  func() error { _, err := bad.Count(ctx, "", ""); return err },
	} {
		if fn() == nil {
			t.Errorf("%s on a directory succeeded", name)
		}
	}
}

func failedDB(t *testing.T, driver, url string, uuids bool) *database.Manager {
	t.Helper()
	raw := map[string]any{"url": url}
	if driver == "sqlite" {
		raw = map[string]any{"driver": "sqlite", "database": ":memory:"}
	}
	cfg, err := database.ParseConnectionConfig(driver, raw)
	mustCheck(t, err)
	m := database.NewManager(database.Config{Default: driver, Connections: map[string]database.ConnectionConfig{driver: cfg}})
	t.Cleanup(func() { _ = m.Close() })
	conn, err := m.Connection()
	mustCheck(t, err)
	ctx := context.Background()
	s := schema.For(conn)
	mustCheck(t, s.DropIfExists(ctx, "failed_jobs"))
	cols := FailedJobsColumns
	if !uuids {
		// The database provider's table, from before the uuid column.
		cols = func(t *schema.Blueprint) {
			t.ID()
			t.Text("connection")
			t.Text("queue")
			t.LongText("payload")
			t.LongText("exception")
			t.Timestamp("failed_at").UseCurrent()
		}
	}
	mustCheck(t, s.Create(ctx, "failed_jobs", cols))
	t.Cleanup(func() { _ = s.DropIfExists(context.Background(), "failed_jobs") })
	return m
}

func dbStores(driver, url string) map[string]storeMaker {
	return map[string]storeMaker{
		"database": func(t *testing.T) failedStore {
			clk := &fakeClock{now: time.Unix(1_700_000_000, 0)}
			p := NewDatabaseFailedJobProvider(failedDB(t, driver, url, false), "", "failed_jobs").WithClock(clk.Now)
			return failedStore{repo: p, clock: clk}
		},
		"database-uuids": func(t *testing.T) failedStore {
			clk := &fakeClock{now: time.Unix(1_700_000_000, 0)}
			p := NewDatabaseUUIDFailedJobProvider(failedDB(t, driver, url, true), driver, "failed_jobs").WithClock(clk.Now)
			return failedStore{repo: p, clock: clk, uuids: true}
		},
	}
}

func TestDatabaseFailedJobProviderSQLite(t *testing.T) {
	for name, mk := range dbStores("sqlite", "") {
		t.Run(name, func(t *testing.T) { runFailedScenarios(t, mk) })
	}
}

// The integration tests run against the docker compose services with
// GOLARA_DB_INTEGRATION=1 (see the database package).
func TestDatabaseFailedJobProviderIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	urls := map[string]string{
		"pgsql":   dbtest.URL("pgsql", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"),
		"mysql":   dbtest.URL("mysql", "mysql://root@127.0.0.1:3306/golara"),
		"mariadb": dbtest.URL("mariadb", "mariadb://root@127.0.0.1:3307/golara"),
	}
	for driver, url := range urls {
		for name, mk := range dbStores(driver, url) {
			t.Run(driver+"/"+name, func(t *testing.T) { runFailedScenarios(t, mk) })
		}
	}
}

// The rows carry the source framework's columns; the row-id provider
// returns string ids.
// Source: DatabaseFailedJobProviderTest::testNonIntegerFailedJobIdsAreCastToStrings,
// DatabaseUuidFailedJobProviderTest::testGettingAllFailedJobs
func TestDatabaseFailedJobProviderRows(t *testing.T) {
	ctx := context.Background()
	m := failedDB(t, "sqlite", "", true)
	clk := &fakeClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)}
	p := NewDatabaseUUIDFailedJobProvider(m, "", "failed_jobs").WithClock(clk.Now)
	_, err := p.Log(ctx, "conn", "q", failedPayload("u-1"), errors.New("bad"))
	mustCheck(t, err)
	conn, _ := m.Connection()
	rec, ok, err := query.Table(conn, "failed_jobs").First(ctx)
	mustCheck(t, err)
	if !ok || rec.Value("uuid") != "u-1" || rec.Value("connection") != "conn" || dbString(rec.Value("failed_at")) != "2026-01-02 03:04:05" ||
		!strings.HasPrefix(dbString(rec.Value("exception")), "*errors.errorString: bad") {
		t.Errorf("row %v", rec.Map())
	}

	plain := NewDatabaseFailedJobProvider(failedDB(t, "sqlite", "", false), "", "failed_jobs")
	id, err := plain.Log(ctx, "c", "q", failedPayload("x"), nil)
	mustCheck(t, err)
	if id != "1" {
		t.Errorf("id %q", id)
	}
	if j, err := plain.Find(ctx, "not-a-number"); err != nil || j != nil {
		t.Errorf("find %v %v", j, err)
	}
	if j, _ := plain.Find(ctx, "1"); j == nil || !strings.Contains(j.Exception, "marked as failed") {
		t.Errorf("find %+v", j)
	}

	// A missing connection fails every call.
	broken := NewDatabaseFailedJobProvider(m, "missing", "failed_jobs")
	for name, fn := range map[string]func() error{
		"log":    func() error { _, err := broken.Log(ctx, "c", "q", nil, nil); return err },
		"ids":    func() error { _, err := broken.IDs(ctx, ""); return err },
		"all":    func() error { _, err := broken.All(ctx); return err },
		"find":   func() error { _, err := broken.Find(ctx, "1"); return err },
		"forget": func() error { _, err := broken.Forget(ctx, "1"); return err },
		"flush":  func() error { return broken.Flush(ctx, 0, "") },
		"prune":  func() error { _, err := broken.Prune(ctx, time.Now()); return err },
		"count":  func() error { _, err := broken.Count(ctx, "", ""); return err },
	} {
		if fn() == nil {
			t.Errorf("%s on a missing connection succeeded", name)
		}
	}
	// A missing table fails to log.
	missing := NewDatabaseUUIDFailedJobProvider(m, "", "nope")
	if _, err := missing.Log(ctx, "c", "q", failedPayload("y"), nil); err == nil {
		t.Error("logged into a missing table")
	}
	if _, err := NewDatabaseFailedJobProvider(m, "", "nope").Log(ctx, "c", "q", nil, nil); err == nil {
		t.Error("logged into a missing table")
	}
}

func TestDBValues(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	for _, v := range []any{time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "2026-01-02 03:04:05", []byte("2026-01-02 03:04:05"), "2026-01-02T03:04:05"} {
		if got := dbTime(v, time.Local); !got.Equal(at) {
			t.Errorf("dbTime(%v) = %v", v, got)
		}
	}
	if !dbTime(int64(5), time.UTC).Equal(time.Unix(5, 0)) || !dbTime(nil, time.UTC).IsZero() || !dbTime("junk", time.UTC).IsZero() {
		t.Error("dbTime")
	}
	for v, want := range map[any]string{nil: "", "a": "a", int64(7): "7", 2.5: "2.5"} {
		if got := dbString(v); got != want {
			t.Errorf("dbString(%v) = %q", v, got)
		}
	}
	if dbString([]byte("b")) != "b" || dbString(at) != "2026-01-02 03:04:05" {
		t.Error("dbString")
	}
}

func TestNullAndErrorFailedJobProviders(t *testing.T) {
	ctx := context.Background()
	var n NullFailedJobProvider
	if id, err := n.Log(ctx, "", "", nil, nil); id != "" || err != nil {
		t.Error("log")
	}
	ids, _ := n.IDs(ctx, "")
	all, _ := n.All(ctx)
	j, _ := n.Find(ctx, "1")
	ok, _ := n.Forget(ctx, "1")
	c, _ := n.Count(ctx, "", "")
	if ids != nil || all != nil || j != nil || !ok || c != 0 || n.Flush(ctx, 0, "") != nil {
		t.Error("null provider")
	}
	e := FailedJobsError{Err: errors.New("bad driver")}
	if _, err := e.Log(ctx, "", "", nil, nil); err == nil {
		t.Error("log")
	}
	_, err1 := e.IDs(ctx, "")
	_, err2 := e.All(ctx)
	_, err3 := e.Find(ctx, "")
	_, err4 := e.Forget(ctx, "")
	if err1 == nil || err2 == nil || err3 == nil || err4 == nil || e.Flush(ctx, 0, "") == nil {
		t.Error("error provider")
	}
}

// The configuration selects the provider as the source framework's
// QueueServiceProvider does.
func TestNewFailedJobProvider(t *testing.T) {
	m := failedDB(t, "sqlite", "", true)
	for _, tc := range []struct {
		cfg  FailedConfig
		want string
	}{
		{FailedConfig{Driver: "null"}, "queue.NullFailedJobProvider"},
		{FailedConfig{Driver: "file", Path: "x"}, "*queue.FileFailedJobProvider"},
		{FailedConfig{Driver: "database-uuids"}, "*queue.DatabaseFailedJobProvider"},
		{FailedConfig{Driver: "database", Table: "t"}, "*queue.DatabaseFailedJobProvider"},
		{FailedConfig{Table: "t"}, "*queue.DatabaseFailedJobProvider"},
		{FailedConfig{}, "queue.NullFailedJobProvider"},
	} {
		p, err := NewFailedJobProvider(tc.cfg, m, func() cache.LockProvider { return cache.NewMemory() })
		if err != nil || fmt.Sprintf("%T", p) != tc.want {
			t.Errorf("%+v: %T %v", tc.cfg, p, err)
		}
	}
	if d, _ := NewFailedJobProvider(FailedConfig{Driver: "database-uuids"}, m, nil); !d.(*DatabaseFailedJobProvider).uuids || d.(*DatabaseFailedJobProvider).table != "failed_jobs" {
		t.Error("database-uuids defaults")
	}
	if _, err := NewFailedJobProvider(FailedConfig{Driver: "dynamodb"}, m, nil); err == nil {
		t.Error("dynamodb accepted")
	}
}

type wrapErr struct{ err error }

func (w wrapErr) Error() string { return "wrapped: " + w.err.Error() }
func (w wrapErr) Unwrap() error { return w.err }

func TestFormatException(t *testing.T) {
	got := FormatException(wrapErr{errors.New("inner")})
	if got != "queue.wrapErr: wrapped: inner\nCaused by *errors.errorString: inner" {
		t.Errorf("%q", got)
	}
	if !strings.Contains(FormatException(nil), "marked as failed") {
		t.Error("nil error")
	}
	var err error
	func() {
		defer golaraerrors.Recover(&err)
		panic("kaboom")
	}()
	got = FormatException(err)
	if !strings.HasPrefix(got, "*errors.PanicError: panic: kaboom") || !strings.Contains(got, "\nStack trace:\n") {
		t.Errorf("%q", got)
	}
	if got := FormatException(errors.New("bad \xff byte")); !strings.Contains(got, "bad � byte") {
		t.Errorf("invalid UTF-8 kept: %q", got)
	}
}

type retryJob struct {
	N int `json:"n"`
}

var retryUntil = time.Unix(1_800_000_000, 0)

func (retryJob) Handle(context.Context) error { return nil }
func (retryJob) Options() Options             { return Options{RetryUntil: retryUntil} }

func init() { Register[retryJob]("Tests.RetryJob") }

// Source: QueueRetryCommandTest (resetAttempts, refreshRetryUntil)
func TestRetryPayload(t *testing.T) {
	raw := []byte(`{"uuid":"u","displayName":"Tests.RetryJob","job":"golara","maxTries":null,"maxExceptions":null,"failOnTimeout":false,"backoff":null,"timeout":null,"retryUntil":5,"data":{"commandName":"Tests.RetryJob","command":{"n":1}},"attempts":3}`)
	out, err := RetryPayload(raw)
	mustCheck(t, err)
	p, err := DecodePayload(out)
	mustCheck(t, err)
	if p.Attempts == nil || *p.Attempts != 0 || p.RetryUntil == nil || *p.RetryUntil != retryUntil.Unix() {
		t.Errorf("payload %s", out)
	}
	// Without attempts or a registered job, only what applies changes.
	raw = []byte(`{"uuid":"u","displayName":"X","job":"golara","retryUntil":5,"data":{"commandName":"Unknown","command":{}}}`)
	out, err = RetryPayload(raw)
	mustCheck(t, err)
	p, _ = DecodePayload(out)
	if p.Attempts != nil || *p.RetryUntil != 5 {
		t.Errorf("payload %s", out)
	}
	// Other JSON is returned as it is; invalid JSON fails.
	if out, err := RetryPayload([]byte(`[1]`)); err == nil && string(out) != "[1]" {
		t.Errorf("%s", out)
	}
	if _, err := RetryPayload([]byte(`{`)); err == nil {
		t.Error("invalid JSON accepted")
	}
}

// Source: ListFailedCommand::extractJobName
func TestJobName(t *testing.T) {
	for raw, want := range map[string]string{
		`{"displayName":"Shown","job":"golara","data":{"commandName":"Cmd","command":{}}}`: "Shown",
		`{"job":"golara","data":{"commandName":"Cmd","command":{}}}`:                       "Cmd",
		`{"job":"golara","data":{"command":{}}}`:                                           "golara",
		`{"job":"Handler@call","data":{}}`:                                                 "Handler@call",
		`not json`:                                                                         "",
	} {
		if got := JobName([]byte(raw)); got != want {
			t.Errorf("JobName(%s) = %q, want %q", raw, got, want)
		}
	}
}

// Source: QueueClearCommandTest and MonitorCommand's driver sizes.
func TestMemoryDriverClearAndSizes(t *testing.T) {
	ctx := context.Background()
	clk := &fakeClock{now: time.Unix(1_000, 0)}
	d := NewMemoryDriver(clk.Now)
	if _, ok, _ := d.OldestPending(ctx, "q"); ok {
		t.Error("oldest of an empty queue")
	}
	_, _ = d.Push(ctx, "q", []byte(`{"uuid":"a","job":"golara","data":{"commandName":"x","command":{}},"createdAt":900}`), 0)
	_, _ = d.Push(ctx, "q", []byte(`not json`), 0)
	_, _ = d.Push(ctx, "q", []byte(`{}`), time.Minute)
	_, _ = d.Push(ctx, "q", []byte(`{}`), time.Minute)
	if _, err := d.Pop(ctx, "q"); err != nil {
		t.Fatal(err)
	}
	pending, _ := d.PendingSize(ctx, "q")
	delayed, _ := d.DelayedSize(ctx, "q")
	reserved, _ := d.ReservedSize(ctx, "q")
	if pending != 1 || delayed != 2 || reserved != 1 {
		t.Errorf("sizes %d %d %d", pending, delayed, reserved)
	}
	if _, ok, _ := d.OldestPending(ctx, "q"); ok {
		t.Error("a raw payload has a creation time")
	}
	clk.now = clk.now.Add(2 * time.Minute)
	if pending, _ := d.PendingSize(ctx, "q"); pending != 3 {
		t.Errorf("pending %d after the delay", pending)
	}
	n, err := d.Clear(ctx, "q")
	if err != nil || n != 4 {
		t.Errorf("cleared %d %v", n, err)
	}
	if size, _ := d.Size(ctx, "q"); size != 0 {
		t.Errorf("size %d after clear", size)
	}
	_, _ = d.Push(ctx, "q", []byte(`{"uuid":"a","job":"golara","data":{"commandName":"x","command":{}},"createdAt":900}`), 0)
	if at, ok, _ := d.OldestPending(ctx, "q"); !ok || at.Unix() != 900 {
		t.Errorf("oldest %v %v", at, ok)
	}
	if e := (JobRetryRequested{Job: FailedJob{Payload: failedPayload("x")}}); e.RetryPayload() == nil || e.RetryPayload().UUID != "x" {
		t.Error("retry payload")
	}
	if (JobRetryRequested{Job: FailedJob{Payload: []byte("x")}}).RetryPayload() != nil {
		t.Error("invalid payload decoded")
	}
}
