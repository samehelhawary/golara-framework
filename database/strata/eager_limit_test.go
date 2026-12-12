package strata

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// The eager-limit tests port EloquentEagerLoadingLimitTest: two users
// with three posts each (one comment per post) and three roles each,
// loaded with a limit per user.

type elUser struct {
	Model
	ID       int64
	Posts    []*elPost
	Latest   *elPost
	Roles    []*elRole
	Comments []*elComment
}

type elPost struct {
	Model
	ID        int64
	UserID    int64
	CreatedAt time.Time
}

type elComment struct {
	Model
	ID        int64
	PostID    int64
	CreatedAt time.Time
}

type elRole struct {
	Model
	ID        int64
	CreatedAt time.Time
}

var elUserRel = struct {
	Posts    *Relation[*elUser, *elPost]
	Latest   *Relation[*elUser, *elPost]
	Roles    *Relation[*elUser, *elRole]
	Comments *Relation[*elUser, *elComment]
}{
	Posts:  &Relation[*elUser, *elPost]{Name: "posts", Kind: HasMany, Many: func(m *elUser) *[]*elPost { return &m.Posts }},
	Latest: &Relation[*elUser, *elPost]{Name: "latest", Kind: HasOne, One: func(m *elUser) **elPost { return &m.Latest }},
	Roles: &Relation[*elUser, *elRole]{Name: "roles", Kind: BelongsToMany, Table: "el_role_user",
		Many: func(m *elUser) *[]*elRole { return &m.Roles }},
	Comments: &Relation[*elUser, *elComment]{Name: "comments", Kind: HasManyThrough, Through: ThroughOf[*elPost](),
		Many: func(m *elUser) *[]*elComment { return &m.Comments }},
}

func init() {
	Register(&Meta[*elUser]{
		Name: "User", Table: "el_users", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns:   []string{"id"},
		Relations: []Relationship[*elUser]{elUserRel.Posts, elUserRel.Latest, elUserRel.Roles, elUserRel.Comments},
		Ptr:       func(m *elUser, _ int) any { return &m.ID },
		Value:     func(m *elUser, _ int) any { return m.ID },
		State:     func(m *elUser) *State { return m.StrataState() },
	})
	Register(&Meta[*elPost]{
		Name: "Post", Table: "el_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "user_id", "created_at"},
		Ptr:     func(m *elPost, i int) any { return []any{&m.ID, &m.UserID, &m.CreatedAt}[i] },
		Value:   func(m *elPost, i int) any { return []any{m.ID, m.UserID, m.CreatedAt}[i] },
		State:   func(m *elPost) *State { return m.StrataState() },
	})
	Register(&Meta[*elComment]{
		Name: "Comment", Table: "el_comments", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "post_id", "created_at"},
		Ptr:     func(m *elComment, i int) any { return []any{&m.ID, &m.PostID, &m.CreatedAt}[i] },
		Value:   func(m *elComment, i int) any { return []any{m.ID, m.PostID, m.CreatedAt}[i] },
		State:   func(m *elComment) *State { return m.StrataState() },
	})
	Register(&Meta[*elRole]{
		Name: "Role", Table: "el_roles", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "created_at"},
		Ptr:     func(m *elRole, i int) any { return []any{&m.ID, &m.CreatedAt}[i] },
		Value:   func(m *elRole, i int) any { return []any{m.ID, m.CreatedAt}[i] },
		State:   func(m *elRole) *State { return m.StrataState() },
	})
}

// elSchema creates and seeds the tables on conn (SQLite, PostgreSQL or
// MySQL/MariaDB) and logs the queries it runs afterwards.
func elSchema(t *testing.T, conn *database.Connection) (context.Context, *queryLog) {
	t.Helper()
	ctx := context.Background()
	id := "integer primary key autoincrement"
	switch conn.DriverName() {
	case "pgsql":
		id = "bigserial primary key"
	case "mysql", "mariadb":
		id = "bigint unsigned auto_increment primary key"
	}
	tables := []string{"el_users", "el_posts", "el_comments", "el_roles", "el_role_user"}
	drop := func() {
		for _, tb := range tables {
			_ = conn.Statement(context.Background(), "drop table if exists "+tb)
		}
	}
	drop()
	t.Cleanup(drop)
	for _, s := range []string{
		"create table el_users (id " + id + ")",
		"create table el_posts (id " + id + ", user_id bigint not null, created_at timestamp null)",
		"create table el_comments (id " + id + ", post_id bigint not null, created_at timestamp null)",
		"create table el_roles (id " + id + ", created_at timestamp null)",
		"create table el_role_user (role_id bigint not null, user_id bigint not null)",
	} {
		must(t, conn.Statement(ctx, s))
	}
	at := func(sec int) time.Time { return time.Date(2024, 1, 1, 0, 0, sec, 0, time.UTC) }
	for range 2 {
		must(t, Create(ctx, &elUser{}))
	}
	for i := 1; i <= 6; i++ {
		user := int64(1)
		if i > 3 {
			user = 2
		}
		must(t, Create(ctx, &elPost{UserID: user, CreatedAt: at(i)}))
		must(t, Create(ctx, &elComment{PostID: int64(i), CreatedAt: at(i)}))
		must(t, Create(ctx, &elRole{CreatedAt: at(i)}))
		must(t, query.Table(conn, "el_role_user").Insert(ctx, map[string]any{"role_id": i, "user_id": user}))
	}
	log := &queryLog{}
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log.sql = append(log.sql, e.SQL) })
	return ctx, log
}

func elIDs[T any](models []T) []int64 {
	meta, _ := MetaOf[T]()
	out := make([]int64, len(models))
	for i := range models {
		out[i], _ = meta.Value(models[i], 0).(int64)
	}
	return out
}

func eqIDs(t *testing.T, what string, got []int64, want ...int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %v, want %v", what, got, want)
		return
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s = %v, want %v", what, got, want)
			return
		}
	}
}

// runEagerLimits runs the source's six scenarios on conn.
func runEagerLimits(t *testing.T, conn *database.Connection) {
	ctx, log := elSchema(t, conn)
	cases := []struct {
		name   string
		with   any
		ids    func(u *elUser) []int64
		u1, u2 []int64
	}{
		{"belongsToMany", elUserRel.Roles.Constrain(func(q *Q[*elRole]) { q.Latest("created_at").Limit(2) }),
			func(u *elUser) []int64 { return elIDs(u.Roles) }, []int64{3, 2}, []int64{6, 5}},
		{"belongsToManyWithOffset", elUserRel.Roles.Constrain(func(q *Q[*elRole]) { q.Latest("created_at").Limit(2).Offset(1) }),
			func(u *elUser) []int64 { return elIDs(u.Roles) }, []int64{2, 1}, []int64{5, 4}},
		{"hasMany", elUserRel.Posts.Constrain(func(q *Q[*elPost]) { q.Latest("created_at").Limit(2) }),
			func(u *elUser) []int64 { return elIDs(u.Posts) }, []int64{3, 2}, []int64{6, 5}},
		{"hasManyWithOffset", elUserRel.Posts.Constrain(func(q *Q[*elPost]) { q.Latest("created_at").Limit(2).Offset(1) }),
			func(u *elUser) []int64 { return elIDs(u.Posts) }, []int64{2, 1}, []int64{5, 4}},
		{"hasManyThrough", elUserRel.Comments.Constrain(func(q *Q[*elComment]) { q.Latest("el_comments.created_at").Limit(2) }),
			func(u *elUser) []int64 { return elIDs(u.Comments) }, []int64{3, 2}, []int64{6, 5}},
		{"hasManyThroughWithOffset", elUserRel.Comments.Constrain(func(q *Q[*elComment]) { q.Latest("el_comments.created_at").Limit(2).Offset(1) }),
			func(u *elUser) []int64 { return elIDs(u.Comments) }, []int64{2, 1}, []int64{5, 4}},
		{"hasOne", elUserRel.Latest.Constrain(func(q *Q[*elPost]) { q.Latest("created_at").Limit(1) }),
			func(u *elUser) []int64 {
				if u.Latest == nil {
					return nil
				}
				return []int64{u.Latest.ID}
			}, []int64{3}, []int64{6}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			log.reset()
			users, err := Query[*elUser](ctx).With(c.with).OrderBy("id").Get(ctx)
			must(t, err)
			if len(users) != 2 {
				t.Fatalf("users = %d", len(users))
			}
			eqIDs(t, "user 1", c.ids(users[0]), c.u1...)
			eqIDs(t, "user 2", c.ids(users[1]), c.u2...)
			if log.count() != 2 || !strings.Contains(log.sql[1], "laravel_row") {
				t.Errorf("queries = %q", log.sql)
			}
		})
	}
}

// Source: EloquentEagerLoadingLimitTest (SQLite).
func TestEagerLoadLimits(t *testing.T) {
	runEagerLimits(t, setup(t))
}

// Source: Builder::groupLimit as the source's relations call it: the SQL
// of the eager queries, partitioned by the relation's compare key.
func TestEagerLimitSQL(t *testing.T) {
	ctx, log := elSchema(t, setup(t))
	for _, c := range []struct {
		with any
		sql  string
	}{
		{elUserRel.Posts.Constrain(func(q *Q[*elPost]) { q.Latest("created_at").Limit(2) }),
			`select * from (select *, row_number() over (partition by "el_posts"."user_id" order by "created_at" desc) as "laravel_row" from "el_posts" where "el_posts"."user_id" in (?, ?)) as "laravel_table" where "laravel_row" <= 2 order by "laravel_row"`},
		{elUserRel.Posts.Constrain(func(q *Q[*elPost]) { q.Limit(2).Offset(1) }),
			`select * from (select *, row_number() over (partition by "el_posts"."user_id") as "laravel_row" from "el_posts" where "el_posts"."user_id" in (?, ?)) as "laravel_table" where "laravel_row" <= 3 and "laravel_row" > 1 order by "laravel_row"`},
		{elUserRel.Roles.Constrain(func(q *Q[*elRole]) { q.Limit(1) }),
			`row_number() over (partition by "el_role_user"."user_id") as "laravel_row"`},
		{elUserRel.Comments.Constrain(func(q *Q[*elComment]) { q.Limit(1) }),
			`row_number() over (partition by "el_posts"."user_id") as "laravel_row"`},
	} {
		log.reset()
		_, err := Query[*elUser](ctx).With(c.with).Get(ctx)
		must(t, err)
		if log.count() != 2 || !strings.Contains(log.sql[1], c.sql) {
			t.Errorf("eager SQL = %q\nwant %q", log.sql, c.sql)
		}
	}
	// An offset alone stays a plain offset, as in the source.
	rq := Query[*elPost](ctx).Offset(1)
	relEagerLimit(elUserRel.Posts, rq)
	if cl := rq.Builder().Clauses(); cl.GroupLimit != nil || !cl.HasOffset {
		t.Errorf("offset alone: group limit %v, offset %v", cl.GroupLimit, cl.HasOffset)
	}
	// A limit on a relation query for one parent stays a plain limit.
	u, err := FindOrFail[*elUser](ctx, 1)
	must(t, err)
	sqlText, err := elUserRel.Posts.Query(ctx, u).Limit(2).ToSQL()
	must(t, err)
	if strings.Contains(sqlText, "laravel_row") || !strings.HasSuffix(sqlText, "limit 2") {
		t.Errorf("single-parent SQL = %s", sqlText)
	}
}

// legacyConn is a connection reporting a MySQL server older than 8.0.11.
type legacyConn struct{ *database.Connection }

func (legacyConn) ServerVersion() string { return "5.7.44" }

// modernConn is a connection reporting MySQL 8 (the SQLite connection
// under it reports its own version, which the MySQL grammar would read as
// an old MySQL).
type modernConn struct{ *database.Connection }

func (modernConn) ServerVersion() string { return "8.4.3" }

// Source: BelongsToMany::limit and HasOneOrManyThrough::limit on MySQL
// before 8.0.11 partition the derived table by the selected alias.
func TestEagerLimitLegacyColumn(t *testing.T) {
	conn := setup(t)
	_, _ = elSchema(t, conn)
	for _, r := range []interface{ Resolve() error }{elUserRel.Posts, elUserRel.Roles, elUserRel.Comments} {
		must(t, r.Resolve())
	}
	for _, legacy := range []bool{false, true} {
		var qc query.Conn = modernConn{conn}
		if legacy {
			qc = legacyConn{conn}
		}
		b := func() *query.Builder { return query.NewBuilder(qc, query.MySQLGrammar{}, nil) }
		posts, _ := relGroupLimitColumn(elUserRel.Posts, &Q[*elPost]{b: b()})
		roles, _ := relGroupLimitColumn(elUserRel.Roles, &Q[*elRole]{b: b()})
		comments, _ := relGroupLimitColumn(elUserRel.Comments, &Q[*elComment]{b: b()})
		got := posts + "," + roles + "," + comments
		want := "el_posts.user_id,el_role_user.user_id,el_posts.user_id"
		if legacy {
			want = "el_posts.user_id,pivot_user_id,laravel_through_key"
		}
		if got != want {
			t.Errorf("legacy=%v: columns = %s, want %s", legacy, got, want)
		}
	}
	// Kinds without a per-parent limit keep the plain limit.
	bt := &Relation[*elPost, *elUser]{Name: "user", Kind: BelongsTo, One: func(*elPost) **elUser { return nil }}
	must(t, bt.Resolve())
	if _, ok := relGroupLimitColumn(bt, &Q[*elUser]{b: query.NewBuilder(conn, query.SQLiteGrammar{}, nil)}); ok {
		t.Error("belongsTo has a group limit column")
	}
}

// Source: MorphOneOrMany and MorphToMany inherit the limits of
// HasOneOrMany and BelongsToMany: the morph id, or the pivot's foreign
// key, partitions the rows.
func TestEagerLimitMorph(t *testing.T) {
	ctx, _, log := mpSetup(t)
	mpSeed(ctx, t)
	log.reset()
	posts, err := Query[*mpPost](ctx).With(
		mpPostComments.Constrain(func(q *Q[*mpComment]) { q.OrderByDesc("id").Limit(1) }),
		mpPostTags.Constrain(func(q *Q[*mpTag]) { q.OrderBy("mp_tags.id").Limit(1) }),
	).OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 3 ||
		!strings.Contains(log.sql[1], `row_number() over (partition by "mp_comments"."commentable_id" order by "id" desc)`) ||
		!strings.Contains(log.sql[2], `row_number() over (partition by "taggables"."taggable_id" order by "mp_tags"."id" asc)`) {
		t.Fatalf("queries = %q", log.sql)
	}
	for _, p := range posts {
		if len(p.Comments) > 1 || len(p.Tags) > 1 {
			t.Errorf("post %d: %d comments, %d tags", p.ID, len(p.Comments), len(p.Tags))
		}
	}
}

// Source: BelongsTo has no per-parent limit; its eager query keeps a
// plain limit.
func TestEagerLimitBelongsTo(t *testing.T) {
	ctx, _, log := rlSetup(t)
	rlSeed(ctx, t, 2, 2, 0)
	log.reset()
	_, err := Query[*rlPost](ctx).With(rlPostRel.Author.Constrain(func(q *Q[*rlUser]) { q.Limit(1) })).Get(ctx)
	must(t, err)
	if log.count() != 2 || strings.Contains(log.sql[1], "laravel_row") || !strings.HasSuffix(log.sql[1], "limit 1") {
		t.Errorf("queries = %q", log.sql)
	}
}
