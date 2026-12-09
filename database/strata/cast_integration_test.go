package strata

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// intCast is castModel on its own table for the integration tests.
type intCast castModel

// registerIntCast is called by cast_test.go's init, after castModel's.
func registerIntCast() {
	cm, _ := MetaOf[castModel]()
	Register(&Meta[intCast]{
		Name: "Cast", Table: "strata_casts", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: cm.Columns,
		Ptr:     func(m *intCast, i int) any { return cm.Ptr((*castModel)(m), i) },
		Value:   func(m *intCast, i int) any { return cm.Value((*castModel)(m), i) },
		State:   func(m *intCast) *State { return m.StrataState() },
	})
}

// Source: EloquentModelJsonCastingTest, EloquentModelEncryptedCastingTest,
// EloquentModelDecimalCastingTest, EloquentModelDateCastingTest (on
// PostgreSQL jsonb and MySQL json, which normalize the stored JSON).
func TestIntegrationCasts(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			withEncrypter(t, testEncrypter())
			create := `create table strata_casts (id bigserial primary key, options jsonb, tags json, secret text, secrets text,
				price numeric(10,2), born date, link text, title text, ref bytea, emb text, roles jsonb, seen bigint, "where" text)`
			if driver == "mysql" {
				create = "create table strata_casts (id bigint unsigned auto_increment primary key, options json, tags json, secret text, secrets text," +
					" price decimal(10,2), born date, link text, title text, ref binary(16), emb text, roles json, seen bigint, `where` text)"
			}
			bg := context.Background()
			must(t, conn.Statement(bg, "drop table if exists strata_casts"))
			must(t, conn.Statement(bg, create))
			t.Cleanup(func() { _ = conn.Statement(context.Background(), "drop table if exists strata_casts") })

			m := intCast(fullCast(t))
			must(t, Create(bg, &m))
			var empty intCast
			must(t, Create(bg, &empty))

			got, err := FindOrFail[intCast](bg, m.ID)
			must(t, err)
			if got.Options.V["a"] != 1.0 || got.Secret.V != "s3cret" || got.Secrets.V["pin"] != "1234" || got.Price.String() != "12.35" {
				t.Errorf("got %+v", got)
			}
			if got.Born.Format("2006-01-02") != "1990-05-06" || got.Ref.String() != "0190d6a4-5a3b-7c2e-9f00-0123456789ab" || got.Emb[1] != 2.5 || got.Roles.V[1] != "editor" {
				t.Errorf("born %v ref %v emb %v roles %v", got.Born, got.Ref, got.Emb, got.Roles)
			}
			// The database reformats the JSON (key order, spaces): still clean.
			if IsDirty(&got) {
				t.Errorf("loaded model is dirty: %v", GetDirty(&got))
			}
			got.Options.V["a"] = 2.0
			got.Born = DateOf(time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC))
			must(t, Save(bg, &got))
			again, err := FindOrFail[intCast](bg, m.ID)
			must(t, err)
			if again.Options.V["a"] != 2.0 || again.Born.Year() != 2000 || IsDirty(&again) {
				t.Errorf("after save %+v dirty %v", again, GetDirty(&again))
			}

			null, err := FindOrFail[intCast](bg, empty.ID)
			must(t, err)
			if null.Options.V != nil || null.Price.Valid || !null.Born.IsZero() || null.Ref.String() != "00000000-0000-0000-0000-000000000000" || IsDirty(&null) {
				t.Errorf("null row %+v dirty %v", null, GetDirty(&null))
			}
			if n, err := Query[intCast](bg).WhereNull("options").Count(bg); err != nil || n != 1 {
				t.Errorf("null options rows = %d, %v", n, err)
			}
		})
	}
}

// vecRow is a model with a MariaDB VECTOR column.
type vecRow struct {
	Model
	ID  int64
	Emb MariaDBVector
}

func init() {
	Register(&Meta[vecRow]{
		Name: "Vec", Table: "strata_vectors", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "emb"},
		Ptr:     func(m *vecRow, i int) any { return []any{&m.ID, &m.Emb}[i] },
		Value:   func(m *vecRow, i int) any { return []any{m.ID, m.Emb}[i] },
		State:   func(m *vecRow) *State { return m.StrataState() },
	})
}

// Source: AsVector on MariaDB (VECTOR columns hold packed float32).
func TestIntegrationMariaDBVector(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	url := "mysql://root@127.0.0.1:3307/golara"
	if u := os.Getenv("GOLARA_DB_MARIADB_URL"); u != "" {
		url = u
	}
	cfg, err := database.ParseConnectionConfig("mariadb", map[string]any{"url": url, "driver": "mariadb"})
	must(t, err)
	m := database.NewManager(database.Config{Default: "mariadb", Connections: map[string]database.ConnectionConfig{"mariadb": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	must(t, err)
	bg := context.Background()
	must(t, conn.Statement(bg, "drop table if exists strata_vectors"))
	if err := conn.Statement(bg, "create table strata_vectors (id bigint unsigned auto_increment primary key, emb vector(3) not null)"); err != nil {
		t.Skipf("no VECTOR support: %v", err)
	}
	t.Cleanup(func() { _ = conn.Statement(context.Background(), "drop table if exists strata_vectors") })

	v := vecRow{Emb: MariaDBVector{1, 2.5, -3}}
	must(t, Create(bg, &v))
	got, err := FindOrFail[vecRow](bg, v.ID)
	must(t, err)
	if len(got.Emb) != 3 || got.Emb[1] != 2.5 || IsDirty(&got) {
		t.Errorf("emb = %v", got.Emb)
	}
	text, err := conn.Scalar(bg, "select vec_totext(emb) from strata_vectors")
	must(t, err)
	if s, _ := textOf(text); s != "[1,2.5,-3]" {
		t.Errorf("vec_totext = %v", text)
	}
}

// pgVecRow is a model with pgvector columns.
type pgVecRow struct {
	Model
	ID   int64
	Emb  Vector
	Opt  Vector
	Name string
}

func init() {
	Register(&Meta[pgVecRow]{
		Name: "PgVec", Table: "strata_pgvectors", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "emb", "opt", "name"},
		Ptr:     func(m *pgVecRow, i int) any { return []any{&m.ID, &m.Emb, &m.Opt, &m.Name}[i] },
		Value:   func(m *pgVecRow, i int) any { return []any{m.ID, m.Emb, m.Opt, m.Name}[i] },
		State:   func(m *pgVecRow) *State { return m.StrataState() },
	})
}

// Source: AsVector on PostgreSQL (pgvector "vector" columns).
func TestIntegrationPgVector(t *testing.T) {
	conn := integrationManager(t, "pgsql")
	bg := context.Background()
	if err := conn.Statement(bg, "create extension if not exists vector"); err != nil {
		t.Skipf("no pgvector extension: %v", err)
	}
	must(t, conn.Statement(bg, "drop table if exists strata_pgvectors"))
	must(t, conn.Statement(bg, "create table strata_pgvectors (id bigserial primary key, emb vector(3) not null, opt vector(3), name text not null)"))
	t.Cleanup(func() { _ = conn.Statement(context.Background(), "drop table if exists strata_pgvectors") })

	a := pgVecRow{Emb: Vector{1, 2.5, -3}, Name: "a"}
	b := pgVecRow{Emb: Vector{10, 10, 10}, Opt: Vector{0.5, 0, 1}, Name: "b"}
	must(t, Create(bg, &a))
	must(t, Create(bg, &b))

	got, err := FindOrFail[pgVecRow](bg, a.ID)
	must(t, err)
	if len(got.Emb) != 3 || got.Emb[0] != 1 || got.Emb[1] != 2.5 || got.Emb[2] != -3 || got.Opt != nil || IsDirty(&got) {
		t.Errorf("a = %+v dirty %v", got, GetDirty(&got))
	}
	text, err := conn.Scalar(bg, "select emb::text from strata_pgvectors where id = ?", a.ID)
	must(t, err)
	if s, _ := textOf(text); s != "[1,2.5,-3]" {
		t.Errorf("emb::text = %v", text)
	}

	// Changing the vector marks it dirty and saves only that column.
	got.Opt = Vector{1, 1, 1}
	if !IsDirty(&got, "opt") || IsDirty(&got, "emb") {
		t.Errorf("dirty = %v", GetDirty(&got))
	}
	must(t, Save(bg, &got))
	again, err := FindOrFail[pgVecRow](bg, a.ID)
	must(t, err)
	if len(again.Opt) != 3 || again.Opt[2] != 1 || IsDirty(&again) {
		t.Errorf("after save %+v", again)
	}

	// Nearest neighbour by L2 distance, with the vector as a binding.
	q := Query[pgVecRow](bg)
	q.Builder().OrderByRaw("emb <-> ?::vector", Vector{9, 9, 9})
	near, ok, err := q.First(bg)
	must(t, err)
	if !ok || near.Name != "b" {
		t.Errorf("nearest = %+v (ok %v)", near, ok)
	}
}
