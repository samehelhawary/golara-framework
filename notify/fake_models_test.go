package notify

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database/strata"
)

// fakeAccount is a model notifiable, registered the way generated code
// registers a model.
type fakeAccount struct {
	strata.Model
	ID   int64
	Name string
}

func init() {
	strata.Register(&strata.Meta[*fakeAccount]{
		Name: "Account", Table: "accounts", PrimaryKey: "id", KeyType: strata.KeyInt, Incrementing: true,
		Columns: []string{"id", "name"},
		Ptr: func(m *fakeAccount, i int) any {
			if i == 0 {
				return &m.ID
			}
			return &m.Name
		},
		Value: func(m *fakeAccount, i int) any {
			if i == 0 {
				return m.ID
			}
			return m.Name
		},
		Model: func(m *fakeAccount) *strata.Model { return &m.Model },
	})
}

// The fake matches a model notifiable by type and key, so a copy of the
// row loaded again after the notification was sent matches; other
// notifiables still match by identity.
func TestFakeMatchesModelsByKey(t *testing.T) {
	newEnv(t)
	f := Fake(t, nil)
	ctx := context.Background()
	sent := &fakeAccount{ID: 7, Name: "as sent"}
	check(t, Send(ctx, sent, invoicePaid{Channels: []string{Mail}}))

	again := &fakeAccount{ID: 7, Name: "loaded again"}
	AssertSentTo[invoicePaid](t, f, again)
	AssertSentToTimes[invoicePaid](t, f, again, 1)
	AssertNotSentTo[invoicePaid](t, f, &fakeAccount{ID: 8})
	AssertNothingSentTo(t, f, &fakeAccount{ID: 8})
	AssertNothingSentTo(t, f, &fakeAccount{}) // no key: never the same row

	ft := &fakeT{}
	AssertNotSentTo[invoicePaid](ft, f, again)
	AssertNothingSentTo(ft, f, again)
	if ft.errors != 2 {
		t.Errorf("failed assertions = %d, want 2", ft.errors)
	}

	// A notifiable that is not a model is compared by identity.
	plain := &testUser{ID: 1}
	check(t, Send(ctx, plain, invoicePaid{Channels: []string{Mail}}))
	AssertSentTo[invoicePaid](t, f, plain)
	AssertNotSentTo[invoicePaid](t, f, &testUser{ID: 1})
}

// A generated model's times are stamped in, and loaded into, the zone set
// with strata.SetLocation (the application timezone).
func TestGeneratedModelTimesFollowLocation(t *testing.T) {
	newEnv(t)
	sqliteDB(t)
	loc := time.FixedZone("app", -7*3600)
	prev := strata.SetLocation(loc)
	t.Cleanup(func() { strata.SetLocation(prev) })
	ctx := context.Background()
	n := &DatabaseNotification{Type: "x", NotifiableType: "users", NotifiableID: "1", Data: strata.NewJSON(map[string]any{})}
	check(t, strata.Create(ctx, n))
	if n.CreatedAt.Location() != loc {
		t.Fatalf("stamped in %v", n.CreatedAt.Location())
	}
	read := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	n.ReadAt = &read
	check(t, strata.Save(ctx, n))
	got, err := strata.FindOrFail[*DatabaseNotification](ctx, n.ID)
	check(t, err)
	if got.CreatedAt.Location() != loc || !got.CreatedAt.Equal(n.CreatedAt) {
		t.Fatalf("created_at loaded as %v, want %v", got.CreatedAt, n.CreatedAt)
	}
	if got.ReadAt == nil || got.ReadAt.Location() != loc || !got.ReadAt.Equal(read) {
		t.Fatalf("read_at loaded as %v", got.ReadAt)
	}
}
