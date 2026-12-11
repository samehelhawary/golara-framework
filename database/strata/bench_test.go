package strata

import (
	"context"
	"testing"
	"time"
)

func seedBench(b *testing.B) context.Context {
	conn := setup(b)
	ctx := context.Background()
	must(b, conn.Statement(ctx, "create table bench (id integer primary key, name text, email text, votes integer, bio text, active boolean, score real, created_at datetime)"))
	must(b, conn.Statement(ctx, `with recursive n(i) as (select 1 union all select i+1 from n where i < 10000)
		insert into bench select i, 'user'||i, 'u'||i||'@x', i, case when i % 2 = 0 then 'bio' end, i % 2, i * 0.5, '2026-01-02 03:04:05' from n`))
	return ctx
}

type benchRow struct {
	Model
	ID        int64
	Name      string
	Email     string
	Votes     int64
	Bio       *string
	Active    bool
	Score     float64
	CreatedAt time.Time
}

func init() {
	Register(&Meta[*benchRow]{
		Name: "Bench", Table: "bench", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id", "name", "email", "votes", "bio", "active", "score", "created_at"},
		Ptr: func(m *benchRow, i int) any {
			switch i {
			case 0:
				return &m.ID
			case 1:
				return &m.Name
			case 2:
				return &m.Email
			case 3:
				return &m.Votes
			case 4:
				return &m.Bio
			case 5:
				return &m.Active
			case 6:
				return &m.Score
			case 7:
				return &m.CreatedAt
			}
			return nil
		},
		Value: func(m *benchRow, i int) any {
			switch i {
			case 0:
				return m.ID
			case 1:
				return m.Name
			case 2:
				return m.Email
			case 3:
				return m.Votes
			case 4:
				return m.Bio
			case 5:
				return m.Active
			case 6:
				return m.Score
			case 7:
				return m.CreatedAt
			}
			return nil
		},
		State: func(m *benchRow) *State { return m.StrataState() },
	})
}

// BenchmarkScan10k reads 10,000 rows of 8 mixed columns through Strata.
func BenchmarkScan10k(b *testing.B) {
	ctx := seedBench(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rows, err := Query[*benchRow](ctx).Get(ctx)
		if err != nil || len(rows) != 10000 {
			b.Fatal(err, len(rows))
		}
	}
}

// BenchmarkScan10kRaw is the hand-written database/sql baseline.
func BenchmarkScan10kRaw(b *testing.B) {
	ctx := seedBench(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		c := Query[*benchRow](ctx).Connection()
		rows, err := c.Query(ctx, `select * from "bench"`)
		if err != nil {
			b.Fatal(err)
		}
		var out []*benchRow
		for rows.Next() {
			var m benchRow
			if err := rows.Scan(&m.ID, &m.Name, &m.Email, &m.Votes, &m.Bio, &m.Active, &m.Score, &m.CreatedAt); err != nil {
				b.Fatal(err)
			}
			out = append(out, &m)
		}
		_ = rows.Close()
		if len(out) != 10000 {
			b.Fatal(len(out))
		}
	}
}

// trackedBenchRow is benchRow with dirty tracking on, the generator's
// default: every row also captures its original values.
type trackedBenchRow struct{ benchRow }

func init() {
	base, _ := MetaOf[*benchRow]()
	Register(&Meta[*trackedBenchRow]{
		Name: "TrackedBench", Table: "bench", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: base.Columns, Track: true,
		Ptr:   func(m *trackedBenchRow, i int) any { return base.Ptr(&m.benchRow, i) },
		Value: func(m *trackedBenchRow, i int) any { return base.Value(&m.benchRow, i) },
		State: func(m *trackedBenchRow) *State { return m.StrataState() },
	})
}

// BenchmarkScan10kTracked is BenchmarkScan10k with dirty tracking on.
func BenchmarkScan10kTracked(b *testing.B) {
	ctx := seedBench(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rows, err := Query[*trackedBenchRow](ctx).Get(ctx)
		if err != nil || len(rows) != 10000 {
			b.Fatal(err, len(rows))
		}
	}
}
