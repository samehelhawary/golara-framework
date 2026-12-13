package strata

import (
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database/query"
)

// With a location set, time bindings of Strata queries are converted to
// it, so on SQLite (times stored as text) a time in another zone
// compares with the stored ones by instant.
func TestTimeBindingsInLocation(t *testing.T) {
	ctx := setupMembers(t)
	prev := SetLocation(time.UTC)
	t.Cleanup(func() { SetLocation(prev) })

	at := time.Date(2026, 3, 9, 22, 30, 0, 0, time.UTC)
	conn, err := meta0(t).conn(ctx)
	must(t, err)
	must(t, conn.Statement(ctx, "insert into members (name, seen, created_at) values (?, ?, ?)", "late", at, at))

	ams := time.FixedZone("CET", 3600)
	since := time.Date(2026, 3, 9, 23, 0, 0, 0, ams) // 22:00 UTC
	n, err := Query[*testMember](ctx).Where("created_at", ">=", since).Count(ctx)
	must(t, err)
	if n != 1 {
		t.Fatalf("where time: %d rows", n)
	}
	n, err = Query[*testMember](ctx).Where("seen", ">=", &since).Count(ctx)
	must(t, err)
	if n != 1 {
		t.Fatalf("where *time.Time: %d rows", n)
	}
	n, err = Query[*testMember](ctx).Where(func(b *query.Builder) {
		b.Where("created_at", ">=", since)
	}).Count(ctx)
	must(t, err)
	if n != 1 {
		t.Fatalf("nested where: %d rows", n)
	}
	until := time.Date(2026, 3, 9, 23, 45, 0, 0, ams) // 22:45 UTC
	got, err := Query[*testMember](ctx).WhereBetween("created_at", []any{since, until}).Get(ctx)
	must(t, err)
	if len(got) != 1 {
		t.Fatalf("between: %d rows", len(got))
	}
	if b := Query[*testMember](ctx).Where("created_at", ">=", since).Bindings(); len(b) != 1 || b[0].(time.Time).Location() != time.UTC {
		t.Fatalf("bindings: %v", b)
	}

	// Without a location the binding keeps its zone.
	SetLocation(nil)
	if b := Query[*testMember](ctx).Where("created_at", ">=", since).Bindings(); b[0].(time.Time).Location() != ams {
		t.Fatalf("bindings without a location: %v", b)
	}
}
