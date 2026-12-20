package strata

import (
	"context"
	"slices"
	"testing"
	"time"
)

// Cursor pages ordered by a time column, on SQLite, which stores times as
// text with a zone: every item appears once, also when times share a
// second or have fractions, in both directions.
func TestCursorPagesByATime(t *testing.T) {
	setup(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 21, 4, 20, 8, 0, time.UTC)
	born := []time.Time{
		base, base, base.Add(500 * time.Millisecond), base.Add(time.Second),
		base.Add(time.Second), base.Add(2*time.Second + 250*time.Microsecond), base.Add(3 * time.Second),
	}
	for i, b := range born {
		must(t, Create(ctx, &testUser{Name: string(rune('a' + i)), Email: string(rune('a'+i)) + "@x", Born: &b}))
	}

	var seen []string
	var last *testUser
	page, err := Query[*testUser](ctx).OrderBy("born").OrderBy("id").CursorPaginate(ctx, 2, nil)
	must(t, err)
	for range 10 { // seven items, two a page: four pages
		for _, u := range page.Items() {
			seen = append(seen, u.Name)
			last = u
		}
		if !page.HasMorePages() {
			break
		}
		page, err = Query[*testUser](ctx).OrderBy("born").OrderBy("id").CursorPaginate(ctx, 2, page.NextCursor())
		must(t, err)
	}
	if want := []string{"a", "b", "c", "d", "e", "f", "g"}; !slices.Equal(seen, want) {
		t.Fatalf("pages = %v, want %v", seen, want)
	}

	// And back: the page before "g" ends with "f".
	prev, err := Query[*testUser](ctx).OrderBy("born").OrderBy("id").CursorPaginate(ctx, 2, page.CursorForItem(last, false))
	must(t, err)
	if got := names(prev.Items()); !slices.Equal(got, []string{"e", "f"}) {
		t.Errorf("previous page = %v, want [e f]", got)
	}
}
