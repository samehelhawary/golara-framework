package dbsession

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/session"
	"github.com/samehelhawary/golara-framework/support/chrono"

	"github.com/samehelhawary/golara-framework/internal/dbtest"
)

func sqliteManager(t *testing.T) *database.Manager {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	return newManager(t, map[string]database.ConnectionConfig{"sqlite": cfg}, "sqlite")
}

func newManager(t *testing.T, conns map[string]database.ConnectionConfig, def string) *database.Manager {
	t.Helper()
	m := database.NewManager(database.Config{Default: def, Connections: conns})
	t.Cleanup(func() { _ = m.Close() })
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := schema.For(conn)
	if err := s.DropIfExists(ctx, "sessions"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "sessions", Columns); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DropIfExists(context.Background(), "sessions") })
	return m
}

func count(t *testing.T, m *database.Manager) int64 {
	t.Helper()
	conn, _ := m.Connection()
	n, err := query.Table(conn, "sessions").Count(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func first(t *testing.T, m *database.Manager) database.Record {
	t.Helper()
	conn, _ := m.Connection()
	rec, ok, err := query.Table(conn, "sessions").First(context.Background())
	if err != nil || !ok {
		t.Fatalf("first = %v %v", ok, err)
	}
	return rec
}

// request is a request context with an IP address and user agent.
type request struct {
	context.Context
	ip, agent string
}

func (r request) IP() string        { return r.ip }
func (r request) UserAgent() string { return r.agent }

func jsonOf(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("payload %q: %v", b, err)
	}
	return m
}

// Source: Integration\Session\DatabaseSessionHandlerTest::test_basic_read_write_functionality
func basicReadWrite(t *testing.T, m *database.Manager) {
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	ctx := request{Context: chrono.WithClock(context.Background(), clock), ip: "203.0.113.9", agent: "Golara-Test"}
	h := New(m, "", "sessions", 1, WithUserResolver(func(context.Context) any { return 42 }))

	// read non-existing session id:
	if data, err := h.Read(ctx, "invalid_session_id"); err != nil || data != nil {
		t.Fatalf("missing = %q %v", data, err)
	}
	// write and read:
	if err := h.Write(ctx, "valid_session_id_2425", []byte(`{"foo":"bar"}`)); err != nil {
		t.Fatal(err)
	}
	data, err := h.Read(ctx, "valid_session_id_2425")
	if err != nil || !reflect.DeepEqual(jsonOf(t, data), map[string]any{"foo": "bar"}) || count(t, m) != 1 {
		t.Fatalf("read = %q %v", data, err)
	}
	rec := first(t, m)
	if rec.Value("user_agent") != "Golara-Test" || rec.Value("ip_address") != "203.0.113.9" {
		t.Errorf("request info = %v", rec.Map())
	}
	if id, ok := toInt64(rec.Value("user_id")); !ok || id != 42 {
		t.Errorf("user_id = %#v", rec.Value("user_id"))
	}
	// re-write and read, also within the same second (MySQL reports no
	// affected rows for an update that changes nothing):
	for range 2 {
		if err := h.Write(ctx, "valid_session_id_2425", []byte(`{"over":"ride"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if data, _ = h.Read(ctx, "valid_session_id_2425"); !reflect.DeepEqual(jsonOf(t, data), map[string]any{"over": "ride"}) || count(t, m) != 1 {
		t.Fatalf("rewrite = %q", data)
	}
	// another id is another row (the handler is shared across requests):
	if err := h.Write(ctx, "other_id", []byte("data")); err != nil || count(t, m) != 2 {
		t.Fatalf("other = %v", err)
	}
	// read expired:
	clock.Travel(2 * time.Minute)
	if data, _ = h.Read(ctx, "valid_session_id_2425"); data != nil {
		t.Fatalf("expired = %q", data)
	}
	// rewriting an expired session id makes it live:
	if err := h.Write(ctx, "valid_session_id_2425", []byte(`{"come":"alive"}`)); err != nil {
		t.Fatal(err)
	}
	if data, _ = h.Read(ctx, "valid_session_id_2425"); !reflect.DeepEqual(jsonOf(t, data), map[string]any{"come": "alive"}) {
		t.Fatalf("revived = %q", data)
	}
}

// Source: Integration\Session\DatabaseSessionHandlerTest::test_garbage_collector
func garbageCollector(t *testing.T, m *database.Manager) {
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)
	h := New(m, "", "sessions", 1)
	if err := h.Write(ctx, "simple_id_1", []byte("abcd")); err != nil {
		t.Fatal(err)
	}
	if n, err := h.GC(ctx, time.Second); err != nil || n != 0 {
		t.Fatalf("gc = %d %v", n, err)
	}
	clock.Travel(2 * time.Second)
	if err := h.Write(ctx, "simple_id_2", []byte("abcd")); err != nil {
		t.Fatal(err)
	}
	if n, err := h.GC(ctx, 2*time.Second); err != nil || n != 1 || count(t, m) != 1 {
		t.Fatalf("gc = %d %v", n, err)
	}
	clock.Travel(2 * time.Second)
	if n, err := h.GC(ctx, time.Second); err != nil || n != 1 || count(t, m) != 0 {
		t.Fatalf("gc = %d %v", n, err)
	}
}

// Source: Integration\Session\DatabaseSessionHandlerTest::test_destroy
func destroy(t *testing.T, m *database.Manager) {
	ctx := context.Background()
	h := New(m, "", "sessions", 1)
	_ = h.Write(ctx, "id_1", []byte("some data"))
	_ = h.Write(ctx, "id_2", []byte("some data"))
	if err := h.Destroy(ctx, "invalid_session_id"); err != nil || count(t, m) != 2 {
		t.Fatalf("destroy invalid = %v", err)
	}
	if err := h.Destroy(ctx, "id_1"); err != nil || count(t, m) != 1 {
		t.Fatalf("destroy = %v", err)
	}
	if data, _ := h.Read(ctx, "id_2"); string(data) != "some data" {
		t.Errorf("survivor = %q", data)
	}
}

// Source: Integration\Session\DatabaseSessionHandlerTest::test_it_can_work_without_container
func withoutRequest(t *testing.T, m *database.Manager) {
	ctx := context.Background()
	h := New(m, "", "sessions", 1)
	if err := h.Write(ctx, "session_id", []byte("some data")); err != nil {
		t.Fatal(err)
	}
	if data, _ := h.Read(ctx, "session_id"); string(data) != "some data" || count(t, m) != 1 {
		t.Fatalf("read = %q", data)
	}
	rec := first(t, m)
	if rec.Value("user_agent") != nil || rec.Value("ip_address") != nil || rec.Value("user_id") != nil {
		t.Errorf("row = %v", rec.Map())
	}
}

var scenarios = map[string]func(*testing.T, *database.Manager){
	"basic":   basicReadWrite,
	"gc":      garbageCollector,
	"destroy": destroy,
	"bare":    withoutRequest,
}

func TestSQLite(t *testing.T) {
	for name, fn := range scenarios {
		t.Run(name, func(t *testing.T) { fn(t, sqliteManager(t)) })
	}
}

// The integration tests run against the docker compose services with
// GOLARA_DB_INTEGRATION=1 (see the database package).
func TestIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	urls := map[string]string{
		"pgsql":   dbtest.URL("pgsql", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"),
		"mysql":   dbtest.URL("mysql", "mysql://root@127.0.0.1:3306/golara"),
		"mariadb": dbtest.URL("mariadb", "mariadb://root@127.0.0.1:3307/golara"),
	}
	for driver, url := range urls {
		t.Run(driver, func(t *testing.T) {
			for name, fn := range scenarios {
				t.Run(name, func(t *testing.T) {
					cfg, err := database.ParseConnectionConfig(driver, map[string]any{"url": url})
					if err != nil {
						t.Fatal(err)
					}
					fn(t, newManager(t, map[string]database.ConnectionConfig{driver: cfg}, driver))
				})
			}
		})
	}
}

func TestRegisterAndErrors(t *testing.T) {
	m := sqliteManager(t)
	r := config.New(map[string]any{"session": map[string]any{"driver": "database", "table": "sessions", "lifetime": 5}})
	sm := session.NewManager(session.ConfigFromRepository(r), nil)
	Register(sm, m)
	h, err := sm.Handler()
	if err != nil {
		t.Fatal(err)
	}
	dh := h.(*Handler)
	if dh.Table() != "sessions" || dh.lifetime != 5*time.Minute {
		t.Errorf("handler = %+v", dh)
	}
	// A whole request cycle through a store.
	st, err := sm.NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.Start(ctx); err != nil {
		t.Fatal(err)
	}
	st.Put("name", "Taylor")
	if err := st.Save(ctx); err != nil {
		t.Fatal(err)
	}
	st2, _ := sm.NewStore(st.ID())
	if err := st2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := st2.Get("name"); v != "Taylor" {
		t.Fatalf("reloaded = %v", v)
	}

	if New(m, "", "", 1).Table() != "sessions" {
		t.Error("default table")
	}
	if data, err := dh.Read(ctx, ""); data != nil || err != nil {
		t.Error("empty id")
	}
	// An unknown connection is an error everywhere.
	bad := New(m, "nope", "sessions", 1)
	if _, err := bad.Read(ctx, "x"); err == nil {
		t.Error("read")
	}
	if err := bad.Write(ctx, "x", nil); err == nil {
		t.Error("write")
	}
	if err := bad.Destroy(ctx, "x"); err == nil {
		t.Error("destroy")
	}
	if _, err := bad.GC(ctx, time.Second); err == nil {
		t.Error("gc")
	}
	// A missing table is a query error.
	missing := New(m, "sqlite", "missing", 1)
	var qe *database.QueryError
	if err := missing.Write(ctx, "x", nil); !errors.As(err, &qe) {
		t.Errorf("write missing = %v", err)
	}
	// A corrupt payload reads as an empty session.
	conn, _ := m.Connection()
	_ = query.Table(conn, "sessions").Insert(ctx, map[string]any{"id": "bad", "payload": "%%%", "last_activity": time.Now().Unix()})
	if data, err := dh.Read(ctx, "bad"); data != nil || err != nil {
		t.Errorf("corrupt = %q %v", data, err)
	}
}

func TestHelpers(t *testing.T) {
	long := strings.Repeat("é", 600)
	if got := truncateAgent(long); len([]rune(got)) != 500 {
		t.Errorf("truncate = %d runes", len([]rune(got)))
	}
	if got := truncateAgent("ok\xff"); got != "ok?" {
		t.Errorf("invalid utf8 = %q", got)
	}
	if got, ok := toInt64([]byte("7")); !ok || got != 7 {
		t.Errorf("toInt64([]byte) = %d %v", got, ok)
	}
	for in, want := range map[any]int64{int64(1): 1, 2: 2, int32(3): 3, uint64(4): 4, 5.0: 5, "6": 6} {
		if got, ok := toInt64(in); !ok || got != want {
			t.Errorf("toInt64(%#v) = %d %v", in, got, ok)
		}
	}
	for _, in := range []any{"", "x1", nil} {
		if _, ok := toInt64(in); ok {
			t.Errorf("toInt64(%#v) ok", in)
		}
	}
	if toString([]byte("a")) != "a" || toString(1) != "" {
		t.Error("toString")
	}
}
