package factory_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/factory"
)

func TestMakeDoesNotSave(t *testing.T) {
	ctx, conn := setup(t)
	u, err := userFactory.MakeOne(ctx)
	must(t, err)
	if u.Name == "" || u.Email == "" || u.ID != 0 {
		t.Fatalf("made %+v", u)
	}
	us, err := userFactory.Count(3).Make(ctx)
	must(t, err)
	if len(us) != 3 {
		t.Fatalf("made %d", len(us))
	}
	none, err := userFactory.Count(0).Make(ctx)
	must(t, err)
	if len(none) != 0 {
		t.Fatalf("count 0 made %d", len(none))
	}
	one, err := userFactory.Make(ctx)
	must(t, err)
	if len(one) != 1 {
		t.Fatalf("uncounted made %d", len(one))
	}
	if n := count(t, conn, "select count(*) from f_users"); n != 0 {
		t.Fatalf("make saved %d users", n)
	}
}

func TestCreateSaves(t *testing.T) {
	ctx, conn := setup(t)
	u, err := userFactory.CreateOne(ctx, map[string]any{"name": "Taylor"})
	must(t, err)
	if u.ID == 0 || u.Name != "Taylor" || u.CreatedAt.IsZero() || !strata.Exists(u) {
		t.Fatalf("created %+v", u)
	}
	us, err := userFactory.Count(4).Create(ctx)
	must(t, err)
	if len(us) != 4 || count(t, conn, "select count(*) from f_users") != 5 {
		t.Fatalf("created %d", len(us))
	}
	many, err := userFactory.CreateMany(ctx, map[string]any{"name": "a"}, func(u *fUser) { u.Name = "b" })
	must(t, err)
	if len(many) != 2 || many[0].Name != "a" || many[1].Name != "b" {
		t.Fatalf("createMany %+v", many)
	}
	dflt, err := userFactory.Count(2).CreateMany(ctx)
	must(t, err)
	if len(dflt) != 2 {
		t.Fatalf("createMany without records made %d", len(dflt))
	}
	made, err := userFactory.MakeMany(ctx, map[string]any{"name": "x"})
	must(t, err)
	if len(made) != 1 || made[0].ID != 0 {
		t.Fatalf("makeMany %+v", made)
	}
	mm, err := userFactory.Count(2).MakeMany(ctx)
	must(t, err)
	if len(mm) != 2 {
		t.Fatalf("makeMany default %d", len(mm))
	}
	lazy := userFactory.Lazy(map[string]any{"name": "lazy"})
	if count(t, conn, "select count(*) from f_users where name = 'lazy'") != 0 {
		t.Fatal("lazy created early")
	}
	_, err = lazy(ctx)
	must(t, err)
	if count(t, conn, "select count(*) from f_users where name = 'lazy'") != 1 {
		t.Fatal("lazy did not create")
	}
}

func TestStates(t *testing.T) {
	ctx, _ := setup(t)
	u, err := userFactory.State("admin").MakeOne(ctx)
	must(t, err)
	if u.Role != "admin" {
		t.Fatalf("named state: %q", u.Role)
	}
	u, err = userFactory.
		State(func(u *fUser) { u.Name = "a" }, func(f *factory.F, u *fUser) { u.Email = "e@x" }).
		Set("role", "guest").
		PrependState(func(u *fUser) { u.Name = "first" }).
		MakeOne(ctx, nil)
	must(t, err)
	if u.Name != "a" || u.Email != "e@x" || u.Role != "guest" {
		t.Fatalf("states: %+v", u)
	}
	boom := errors.New("boom")
	_, err = userFactory.State(func(*factory.F, *fUser) error { return boom }).MakeOne(ctx)
	if !errors.Is(err, boom) {
		t.Fatalf("state error: %v", err)
	}
	_, err = userFactory.MakeOne(ctx, func(*factory.F, *fUser) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("call state error: %v", err)
	}
	for _, f := range []*factory.Factory[*fUser]{
		userFactory.State("nope"),
		userFactory.State(42),
		userFactory.PrependState(42),
		userFactory.Define("x", 42),
		userFactory.Sequence(42),
		userFactory.CrossJoinSequence([]any{42}),
	} {
		if _, err := f.MakeOne(ctx); err == nil || !strings.HasPrefix(err.Error(), "factory: ") {
			t.Fatalf("bad state: %v", err)
		}
	}
	if _, err := userFactory.MakeOne(ctx, "nope"); err == nil {
		t.Fatal("undefined call state")
	}
	if _, err := userFactory.State("nope").Create(ctx); err == nil {
		t.Fatal("create with bad state")
	}
	if _, err := userFactory.State("nope").CreateOne(ctx); err == nil {
		t.Fatal("createOne with bad state")
	}
	if _, err := userFactory.State("nope").CreateMany(ctx, nil); err == nil {
		t.Fatal("createMany with bad state")
	}
	if _, err := userFactory.State("nope").RawOne(ctx); err == nil {
		t.Fatal("raw with bad state")
	}
	if _, err := factory.New[*fUser](nil).MakeOne(ctx); err == nil {
		t.Fatal("no definition")
	}
	// Builders do not change their receiver.
	base := userFactory.Count(2)
	_ = base.State("admin").Count(5)
	us, err := base.Make(ctx)
	must(t, err)
	if len(us) != 2 || us[0].Role != "member" {
		t.Fatalf("receiver changed: %d %q", len(us), us[0].Role)
	}
}

type probeKey struct{}

func TestFakerInfo(t *testing.T) {
	ctx, _ := setup(t)
	var seen []string
	f := factory.New(func(f *factory.F) *fUser {
		if f.Context() == nil || f.Context().Value(probeKey{}) != "yes" {
			seen = append(seen, "ctx")
		}
		return &fUser{Name: strings.Repeat("x", f.Index+1), Email: f.Email()}
	}).State(func(f *factory.F, u *fUser) {
		if f.Count != 3 || f.Parent != nil {
			seen = append(seen, "info")
		}
	})
	us, err := f.Count(3).Make(context.WithValue(ctx, probeKey{}, "yes"))
	must(t, err)
	if us[2].Name != "xxx" || len(seen) != 0 {
		t.Fatalf("index %q, %v", us[2].Name, seen)
	}
}

func TestSeedIsReproducible(t *testing.T) {
	ctx, _ := setup(t)
	factory.Seed(42)
	a, err := userFactory.Count(3).Make(ctx)
	must(t, err)
	factory.Seed(42)
	b, err := userFactory.Count(3).Make(ctx)
	must(t, err)
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Email != b[i].Email {
			t.Fatalf("seed 42: %v / %v", a[i].Name, b[i].Name)
		}
	}
	c, err := userFactory.Count(3).Make(ctx)
	must(t, err)
	if c[0].Email == a[0].Email && c[1].Email == a[1].Email {
		t.Fatal("next call repeats the data")
	}
}

type fakeTB struct {
	failed   bool
	cleanups []func()
	logs     []string
}

func (f *fakeTB) Helper()                         {}
func (f *fakeTB) Cleanup(fn func())               { f.cleanups = append(f.cleanups, fn) }
func (f *fakeTB) Failed() bool                    { return f.failed }
func (f *fakeTB) Logf(format string, args ...any) { f.logs = append(f.logs, format) }

func TestSeedT(t *testing.T) {
	t.Setenv(factory.SeedEnv, "1234")
	tb := &fakeTB{}
	if s := factory.SeedT(tb); s != 1234 {
		t.Fatalf("seed %d", s)
	}
	tb.cleanups[0]()
	if len(tb.logs) != 0 {
		t.Fatal("logged on success")
	}
	tb.failed = true
	tb.cleanups[0]()
	if len(tb.logs) != 1 {
		t.Fatal("no log on failure")
	}
	t.Setenv(factory.SeedEnv, "bad")
	if s := factory.SeedT(&fakeTB{}); s == 1234 {
		t.Fatal("bad env value used")
	}
}

func TestSequence(t *testing.T) {
	ctx, _ := setup(t)
	f := userFactory.Count(5).Sequence(
		map[string]any{"role": "a"},
		func(s factory.Seq, u *fUser) { u.Role = "b" + string(rune('0'+s.Index)) + string(rune('0'+s.Count)) },
		func(f *factory.F, s factory.Seq, u *fUser) error { u.Role = "c"; return nil },
	)
	us, err := f.Make(ctx)
	must(t, err)
	got := []string{}
	for _, u := range us {
		got = append(got, u.Role)
	}
	if strings.Join(got, ",") != "a,b13,c,a,b43" {
		t.Fatalf("sequence %v", got)
	}
	if userFactory.Sequence() != userFactory {
		t.Fatal("empty sequence")
	}
	fe, err := userFactory.ForEachSequence(map[string]any{"name": "x"}, map[string]any{"name": "y"}).Make(ctx)
	must(t, err)
	if len(fe) != 2 || fe[0].Name != "x" || fe[1].Name != "y" {
		t.Fatalf("forEachSequence %+v", fe)
	}
	cj, err := userFactory.Count(4).CrossJoinSequence(
		[]any{map[string]any{"name": "a"}, map[string]any{"name": "b"}},
		[]any{map[string]any{"role": "1"}, func(u *fUser) { u.Role = "2" }},
	).Make(ctx)
	must(t, err)
	got = got[:0]
	for _, u := range cj {
		got = append(got, u.Name+u.Role)
	}
	if strings.Join(got, ",") != "a1,a2,b1,b2" {
		t.Fatalf("crossJoin %v", got)
	}
	boom := errors.New("boom")
	_, err = userFactory.CrossJoinSequence([]any{func(*factory.F, *fUser) error { return boom }}).MakeOne(ctx)
	if !errors.Is(err, boom) {
		t.Fatalf("crossJoin error %v", err)
	}
}

func TestAfterHooks(t *testing.T) {
	ctx, _ := setup(t)
	var made, created int
	f := userFactory.
		AfterMaking(func(_ context.Context, u *fUser) error {
			made++
			if u.ID != 0 {
				t.Error("afterMaking after save")
			}
			return nil
		}).
		AfterCreating(func(ctx context.Context, u *fUser) error {
			created++
			if u.ID == 0 || factory.ParentOf(ctx) != nil {
				t.Error("afterCreating before save")
			}
			return nil
		})
	_, err := f.Count(2).Make(ctx)
	must(t, err)
	if made != 2 || created != 0 {
		t.Fatalf("make: %d %d", made, created)
	}
	_, err = f.Count(2).Create(ctx)
	must(t, err)
	if made != 4 || created != 2 {
		t.Fatalf("create: %d %d", made, created)
	}
	_, err = f.WithoutAfterMaking().WithoutAfterCreating().Create(ctx)
	must(t, err)
	if made != 4 || created != 2 {
		t.Fatalf("without: %d %d", made, created)
	}
	boom := errors.New("boom")
	_, err = userFactory.AfterCreating(func(context.Context, *fUser) error { return boom }).Create(ctx)
	if !errors.Is(err, boom) {
		t.Fatalf("afterCreating error %v", err)
	}
}

func TestCreateQuietly(t *testing.T) {
	ctx, _ := setup(t)
	var fired int
	strata.On[*fUser](strata.Created, func(context.Context, *fUser) error { fired++; return nil })
	t.Cleanup(strata.FlushEventListeners[*fUser])
	_, err := userFactory.Create(ctx)
	must(t, err)
	_, err = userFactory.Count(2).CreateQuietly(ctx)
	must(t, err)
	_, err = userFactory.CreateOneQuietly(ctx)
	must(t, err)
	_, err = userFactory.CreateManyQuietly(ctx, nil, nil)
	must(t, err)
	if fired != 1 {
		t.Fatalf("events fired %d times", fired)
	}
	boom := errors.New("boom")
	strata.On[*fUser](strata.Creating, func(context.Context, *fUser) error { return boom })
	if _, err := userFactory.CreateOne(ctx); !errors.Is(err, boom) {
		t.Fatalf("save error %v", err)
	}
	if _, err := userFactory.CreateMany(ctx, nil); !errors.Is(err, boom) {
		t.Fatalf("createMany error %v", err)
	}
	if _, err := userFactory.MakeMany(ctx, "nope"); err == nil {
		t.Fatal("makeMany bad record")
	}
}

func TestRawAndTrashed(t *testing.T) {
	ctx, conn := setup(t)
	row, err := userFactory.RawOne(ctx, map[string]any{"name": "r"})
	must(t, err)
	if row["name"] != "r" || row["id"] != int64(0) {
		t.Fatalf("raw %v", row)
	}
	rows, err := userFactory.Count(3).Raw(ctx)
	must(t, err)
	if len(rows) != 3 {
		t.Fatalf("raw %d", len(rows))
	}
	if _, err := factory.New(func(*factory.F) *struct{} { return &struct{}{} }).Raw(ctx); err == nil {
		t.Fatal("raw without Meta")
	}

	owner, err := userFactory.CreateOne(ctx)
	must(t, err)
	p, err := postFactory.For(factory.Parent(fPostRel.Author, owner)).Trashed().CreateOne(ctx)
	must(t, err)
	if !strata.IsTrashed(p) || p.DeletedAt.IsZero() {
		t.Fatalf("not trashed: %+v", p.DeletedAt)
	}
	if n := count(t, conn, "select count(*) from f_posts where deleted_at is not null"); n != 1 {
		t.Fatalf("trashed rows %d", n)
	}
	at := p.DeletedAt.Add(-48 * 3600e9)
	p2, err := postFactory.For(factory.Parent(fPostRel.Author, owner)).Trashed(at).MakeOne(ctx)
	must(t, err)
	if !p2.DeletedAt.Equal(at) {
		t.Fatalf("trashed at %v", p2.DeletedAt)
	}
	if _, err := userFactory.Trashed().MakeOne(ctx); err == nil {
		t.Fatal("trashed on a model without soft deletes")
	}
	if _, err := factory.New(func(*factory.F) *struct{} { return &struct{}{} }).Trashed().MakeOne(ctx); err == nil {
		t.Fatal("trashed without Meta")
	}
}

func TestInsert(t *testing.T) {
	ctx, conn := setup(t)
	must(t, userFactory.Count(3).Insert(ctx))
	if n := count(t, conn, "select count(*) from f_users where created_at is not null"); n != 3 {
		t.Fatalf("inserted %d", n)
	}
	tickets := factory.New(func(f *factory.F) *fTicket { return &fTicket{Title: f.Word(), Seen: 9} })
	must(t, tickets.Count(2).Insert(ctx))
	if n := count(t, conn, "select count(*) from f_tickets where length(id) = 26 and seen = 0"); n != 2 {
		t.Fatalf("tickets %d", n)
	}
	must(t, userFactory.Count(0).Insert(ctx))
	if err := userFactory.State("nope").Insert(ctx); err == nil {
		t.Fatal("insert with bad state")
	}
	if err := factory.New(func(*factory.F) *struct{} { return &struct{}{} }).Insert(ctx); err == nil {
		t.Fatal("insert without Meta")
	}
}

func TestAfterMakingError(t *testing.T) {
	ctx, _ := setup(t)
	boom := errors.New("boom")
	f := userFactory.AfterMaking(func(context.Context, *fUser) error { return boom })
	if _, err := f.Make(ctx); !errors.Is(err, boom) {
		t.Errorf("Make err = %v", err)
	}
	if _, err := f.Create(ctx); !errors.Is(err, boom) {
		t.Errorf("Create err = %v", err)
	}
}
