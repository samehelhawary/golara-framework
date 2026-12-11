package strata

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The through and one-of-many tests use countries with users (soft
// deleting), users with posts, logins and prices, and posts with
// comments. A country has many posts and one first post through its
// users; a user has its latest, first and top-priced login or price.

type thCountry struct {
	Model
	ID        int64
	Name      string
	Posts     []*thPost
	FirstPost *thPost
	AnyPost   *thPost
}

type thUser struct {
	Model
	SoftDeletes
	ID          int64
	CountryID   int64
	Name        string
	Posts       []*thPost
	LatestLogin *thLogin
	FirstLogin  *thLogin
	TopPrice    *thPrice
	CheapPrice  *thPrice
}

type thPost struct {
	Model
	ID       int64
	UserID   int64
	Title    string
	Comments []*thComment
}

type thComment struct {
	Model
	ID     int64
	PostID int64
	Body   string
}

type thLogin struct {
	Model
	ID     int64
	UserID int64
	At     string
}

type thPrice struct {
	Model
	ID          int64
	UserID      int64
	Price       int64
	PublishedAt string
}

var thCountryRel = struct {
	Posts     *Relation[*thCountry, *thPost]
	FirstPost *Relation[*thCountry, *thPost]
	AnyPost   *Relation[*thCountry, *thPost]
}{
	Posts: &Relation[*thCountry, *thPost]{Name: "posts", Kind: HasManyThrough, Through: ThroughOf[*thUser](),
		Many: func(m *thCountry) *[]*thPost { return &m.Posts }},
	FirstPost: &Relation[*thCountry, *thPost]{Name: "firstPost", Kind: HasOneThrough, Through: ThroughOf[*thUser](),
		FirstKey: "country_id", SecondKey: "user_id", LocalKey: "id", SecondLocalKey: "id",
		One: func(m *thCountry) **thPost { return &m.FirstPost }},
	AnyPost: &Relation[*thCountry, *thPost]{Name: "anyPost", Kind: HasOneThrough, Through: ThroughOf[*thUser](), WithDefault: true,
		One: func(m *thCountry) **thPost { return &m.AnyPost }},
}

var thUserRel = struct {
	Posts       *Relation[*thUser, *thPost]
	LatestLogin *Relation[*thUser, *thLogin]
	FirstLogin  *Relation[*thUser, *thLogin]
	TopPrice    *Relation[*thUser, *thPrice]
	CheapPrice  *Relation[*thUser, *thPrice]
}{
	Posts:       &Relation[*thUser, *thPost]{Name: "posts", Kind: HasMany, Many: func(m *thUser) *[]*thPost { return &m.Posts }},
	LatestLogin: &Relation[*thUser, *thLogin]{Name: "latestLogin", Kind: HasOne, OfMany: "MAX", One: func(m *thUser) **thLogin { return &m.LatestLogin }},
	FirstLogin:  &Relation[*thUser, *thLogin]{Name: "th_logins", Kind: HasOne, OfMany: "min", One: func(m *thUser) **thLogin { return &m.FirstLogin }},
	TopPrice: &Relation[*thUser, *thPrice]{Name: "topPrice", Kind: HasOne, OfMany: "max", OfManyColumn: "price",
		One: func(m *thUser) **thPrice { return &m.TopPrice }},
	CheapPrice: &Relation[*thUser, *thPrice]{Name: "cheapPrice", Kind: HasOne, OfMany: "min", OfManyColumn: "price", WithDefault: true,
		One: func(m *thUser) **thPrice { return &m.CheapPrice }},
}

var thPostRel = struct {
	Comments *Relation[*thPost, *thComment]
}{
	Comments: &Relation[*thPost, *thComment]{Name: "comments", Kind: HasMany, Many: func(m *thPost) *[]*thComment { return &m.Comments }},
}

// thRegister registers a test model whose columns map to fields through
// ptrs (pointers to the fields, in column order).
func thRegister[T any](name, table string, cols []string, ptrs func(T) []any, state func(T) *State, rels []Relationship[T], soft string) {
	Register(&Meta[T]{
		Name: name, Table: table, PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: cols, Relations: rels, SoftDelete: soft, Guarded: []string{},
		Ptr: func(m T, i int) any { return ptrs(m)[i] },
		Value: func(m T, i int) any {
			switch p := ptrs(m)[i].(type) {
			case *int64:
				return *p
			case *string:
				return *p
			case **time.Time:
				return *p
			}
			return nil
		},
		State: state,
	})
}

func init() {
	thRegister("Country", "th_countries", []string{"id", "name"},
		func(m *thCountry) []any { return []any{&m.ID, &m.Name} }, func(m *thCountry) *State { return m.StrataState() },
		[]Relationship[*thCountry]{thCountryRel.Posts, thCountryRel.FirstPost, thCountryRel.AnyPost}, "")
	thRegister("User", "th_users", []string{"id", "country_id", "name", "deleted_at"},
		func(m *thUser) []any { return []any{&m.ID, &m.CountryID, &m.Name, &m.DeletedAt} }, func(m *thUser) *State { return m.StrataState() },
		[]Relationship[*thUser]{thUserRel.Posts, thUserRel.LatestLogin, thUserRel.FirstLogin, thUserRel.TopPrice, thUserRel.CheapPrice}, "deleted_at")
	thRegister("Post", "th_posts", []string{"id", "user_id", "title"},
		func(m *thPost) []any { return []any{&m.ID, &m.UserID, &m.Title} }, func(m *thPost) *State { return m.StrataState() },
		[]Relationship[*thPost]{thPostRel.Comments}, "")
	thRegister("Comment", "th_comments", []string{"id", "post_id", "body"},
		func(m *thComment) []any { return []any{&m.ID, &m.PostID, &m.Body} }, func(m *thComment) *State { return m.StrataState() }, nil, "")
	thRegister("Login", "th_logins", []string{"id", "user_id", "at"},
		func(m *thLogin) []any { return []any{&m.ID, &m.UserID, &m.At} }, func(m *thLogin) *State { return m.StrataState() }, nil, "")
	thRegister("Price", "th_prices", []string{"id", "user_id", "price", "published_at"},
		func(m *thPrice) []any { return []any{&m.ID, &m.UserID, &m.Price, &m.PublishedAt} }, func(m *thPrice) *State { return m.StrataState() }, nil, "")
}

var thTables = []string{
	`create table th_countries (id integer primary key autoincrement, name text not null)`,
	`create table th_users (id integer primary key autoincrement, country_id integer, name text not null, deleted_at datetime)`,
	`create table th_posts (id integer primary key autoincrement, user_id integer, title text not null)`,
	`create table th_comments (id integer primary key autoincrement, post_id integer, body text not null)`,
	`create table th_logins (id integer primary key autoincrement, user_id integer, at text not null)`,
	`create table th_prices (id integer primary key autoincrement, user_id integer, price integer not null, published_at text not null)`,
}

// thSetup creates the tables and seeds:
//
//	country 1 (Egypt):   user 1 (posts 1, 2), user 2 (post 3), user 4 trashed (post 5)
//	country 2 (France):  user 3 (post 4)
//	country 3 (Empty):   no users
//
// posts 1 and 4 have two comments each. User 1 has logins 1..3 and
// prices (10, 30, 30, 20); user 2 has login 4 and price 5.
func thSetup(t testing.TB) (context.Context, *queryLog) {
	t.Helper()
	ctx, _, log := rlSetup(t)
	conn, err := (&Meta[*thUser]{}).conn(ctx)
	must(t, err)
	for _, s := range thTables {
		must(t, conn.Statement(ctx, s))
	}
	for _, s := range thSeed {
		must(t, conn.Statement(ctx, s))
	}
	log.reset()
	return ctx, log
}

// thSeed are the rows of thSetup.
var thSeed = []string{
	`insert into th_countries (name) values ('Egypt'), ('France'), ('Empty')`,
	`insert into th_users (country_id, name, deleted_at) values (1, 'a', null), (1, 'b', null), (2, 'c', null), (1, 'gone', '2026-01-01 00:00:00')`,
	`insert into th_posts (user_id, title) values (1, 'p1'), (1, 'p2'), (2, 'p3'), (3, 'p4'), (4, 'p5')`,
	`insert into th_comments (post_id, body) values (1, 'c1'), (1, 'c2'), (4, 'c3'), (4, 'c4')`,
	`insert into th_logins (user_id, at) values (1, 'mon'), (1, 'tue'), (1, 'wed'), (2, 'thu')`,
	`insert into th_prices (user_id, price, published_at) values (1, 10, 'a'), (1, 30, 'b'), (1, 30, 'c'), (1, 20, 'd'), (2, 5, 'e')`,
}

func thTitles(posts []*thPost) string {
	out := make([]string, len(posts))
	for i, p := range posts {
		out[i] = p.Title
	}
	return strings.Join(out, ",")
}

// Source: DatabaseEloquentHasManyThroughTest::testRelationIsProperlyInitialized
// and the SQL of HasOneOrManyThrough::performJoin/addConstraints.
func TestHasManyThroughQuery(t *testing.T) {
	ctx, _ := thSetup(t)
	c, err := FindOrFail[*thCountry](ctx, 1)
	must(t, err)
	q := thCountryRel.Posts.Query(ctx, c)
	sql, err := q.ToSQL()
	must(t, err)
	want := `select "th_posts".*, "th_users"."country_id" as "laravel_through_key" from "th_posts" inner join "th_users" on "th_users"."id" = "th_posts"."user_id" where "th_users"."country_id" = ? and "th_users"."deleted_at" is null`
	if sql != want {
		t.Errorf("sql =\n%s\nwant\n%s", sql, want)
	}
	if r := thCountryRel.Posts; r.FirstKey != "country_id" || r.SecondKey != "user_id" || r.LocalKey != "id" || r.SecondLocalKey != "id" {
		t.Errorf("defaults %+v", r)
	}
	posts, err := thCountryRel.Posts.Query(ctx, c).OrderBy("th_posts.id").Get(ctx)
	must(t, err)
	if got := thTitles(posts); got != "p1,p2,p3" {
		t.Errorf("posts = %s", got)
	}
	if posts[0].ID != 1 || posts[0].UserID != 1 || IsDirty(posts[0]) || !Exists(posts[0]) {
		t.Errorf("post = %+v", posts[0])
	}
	// Trashed intermediate models are left out unless asked for.
	all, err := thCountryRel.Posts.Query(ctx, c).WithTrashedParents().OrderBy("th_posts.id").Get(ctx)
	must(t, err)
	if got := thTitles(all); got != "p1,p2,p3,p5" {
		t.Errorf("with trashed parents = %s", got)
	}
	n, err := thCountryRel.Posts.Query(ctx, c).Count(ctx)
	if err != nil || n != 3 {
		t.Errorf("count = %d, %v", n, err)
	}
	// A select list keeps the through key out of the way of the columns.
	titles, err := thCountryRel.Posts.Query(ctx, c).Select("th_posts.title").OrderBy("th_posts.id").Get(ctx)
	must(t, err)
	if got := thTitles(titles); got != "p1,p2,p3" {
		t.Errorf("selected = %s", got)
	}
	first, ok, err := thCountryRel.FirstPost.First(ctx, c)
	if err != nil || !ok || first.Title != "p1" {
		t.Errorf("first post = %+v %v %v", first, ok, err)
	}
}

// Source: EloquentHasManyThroughTest eager loading: one query for every
// parent, matched by the through key, nested loads passed on.
func TestHasManyThroughEager(t *testing.T) {
	ctx, log := thSetup(t)
	countries, err := Query[*thCountry](ctx).With("posts.comments", thCountryRel.FirstPost, "anyPost").OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 5 {
		t.Fatalf("%d queries, want 5: %q", log.count(), log.sql)
	}
	if !strings.Contains(log.sql[1], `"th_users"."country_id" in (?, ?, ?)`) {
		t.Errorf("eager sql = %s", log.sql[1])
	}
	if got := thTitles(countries[0].Posts); got != "p1,p2,p3" {
		t.Errorf("egypt posts = %s", got)
	}
	if got := thTitles(countries[1].Posts); got != "p4" {
		t.Errorf("france posts = %s", got)
	}
	if countries[2].Posts == nil || len(countries[2].Posts) != 0 {
		t.Errorf("empty country posts = %#v", countries[2].Posts)
	}
	if len(countries[0].Posts[0].Comments) != 2 || len(countries[1].Posts[0].Comments) != 2 || len(countries[0].Posts[2].Comments) != 0 {
		t.Errorf("nested comments not loaded")
	}
	if countries[0].FirstPost == nil || countries[0].FirstPost.Title != "p1" || countries[1].FirstPost.Title != "p4" || countries[2].FirstPost != nil {
		t.Errorf("first posts = %v %v %v", countries[0].FirstPost, countries[1].FirstPost, countries[2].FirstPost)
	}
	// withDefault gives the country without users a new post.
	if countries[2].AnyPost == nil || countries[2].AnyPost.ID != 0 || Exists(countries[2].AnyPost) {
		t.Errorf("default post = %+v", countries[2].AnyPost)
	}
	if !RelLoaded(thCountryRel.Posts, countries[2]) || !RelationLoaded(countries[0], "firstPost") {
		t.Errorf("not marked loaded")
	}

	// Constrained, column-selected and trashed-parent loads.
	log.reset()
	countries, err = Query[*thCountry](ctx).With(
		thCountryRel.Posts.Constrain(func(q *Q[*thPost]) { q.WithTrashedParents().Where("title", "!=", "p2") }).Select("id", "title"),
	).OrderBy("id").Get(ctx)
	must(t, err)
	if got := thTitles(countries[0].Posts); got != "p1,p3,p5" {
		t.Errorf("constrained = %s (%q)", got, log.sql)
	}
	if countries[0].Posts[0].UserID != 0 {
		t.Errorf("user_id was not selected but is %d", countries[0].Posts[0].UserID)
	}
	if !strings.Contains(log.sql[1], `select "th_posts"."id", "th_posts"."title", "th_users"."country_id" as "laravel_through_key"`) {
		t.Errorf("select = %s", log.sql[1])
	}

	// No parent key: no query.
	log.reset()
	none := []*thCountry{{Name: "new"}}
	must(t, LoadMany(ctx, none, "posts", "anyPost"))
	if log.count() != 0 || none[0].Posts == nil || none[0].AnyPost == nil {
		t.Errorf("unsaved parent: %d queries, %+v", log.count(), none[0])
	}

	// LoadMissing passes nested loads on to loaded through relations.
	c, err := FindOrFail[*thCountry](ctx, 2)
	must(t, err)
	must(t, Load(ctx, c, "posts"))
	log.reset()
	must(t, LoadMissing(ctx, c, "posts.comments"))
	if log.count() != 1 || len(c.Posts[0].Comments) != 2 {
		t.Errorf("load missing: %q, %+v", log.sql, c.Posts)
	}
}

// Text through keys (as some drivers return them) match integer parents.
func TestThroughKeyText(t *testing.T) {
	ctx, _ := thSetup(t)
	must(t, thCountryRel.Posts.Resolve())
	posts := []*thPost{{Title: "x"}, {Title: "y"}, {Title: "z"}}
	thCountryRel.Posts.rm.State(posts[0]).more().throughKey = "1"
	thCountryRel.Posts.rm.State(posts[1]).more().throughKey = "nope"
	_ = (&throughKeyDest{st: thCountryRel.Posts.rm.State(posts[2])}).Scan([]byte("1"))
	parents := []*thCountry{{ID: 1}}
	relMatchThrough(thCountryRel.Posts, parents, posts)
	if got := thTitles(parents[0].Posts); got != "x,z" {
		t.Errorf("matched %s", got)
	}
	if v := thCountryRel.Posts.tscan.Value(posts[0], len(thCountryRel.Posts.tscan.Columns)-1); v != "1" {
		t.Errorf("through key value = %v", v)
	}
	var st State
	if st.throughKeyValue() != nil || relIntParentKeys(thCountryRel.Posts, []*thCountry{{}}) {
		t.Errorf("empty state")
	}
	_ = ctx
}

func TestThroughResolveErrors(t *testing.T) {
	for name, r := range map[string]interface{ Resolve() error }{
		"no through":    &Relation[*thCountry, *thPost]{Name: "x", Kind: HasManyThrough, Many: func(*thCountry) *[]*thPost { return nil }},
		"no many":       &Relation[*thCountry, *thPost]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*thUser]()},
		"no one":        &Relation[*thCountry, *thPost]{Name: "x", Kind: HasOneThrough, Through: ThroughOf[*thUser]()},
		"bad first key": &Relation[*thCountry, *thPost]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*thUser](), FirstKey: "nope", Many: func(*thCountry) *[]*thPost { return nil }},
		"bad local key": &Relation[*thCountry, *thPost]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*thUser](), LocalKey: "nope", Many: func(*thCountry) *[]*thPost { return nil }},
		"bad second":    &Relation[*thCountry, *thPost]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*thUser](), SecondKey: "nope", Many: func(*thCountry) *[]*thPost { return nil }},
		"unregistered":  &Relation[*thCountry, *thPost]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*unregistered](), Many: func(*thCountry) *[]*thPost { return nil }},
		"unreg P":       &Relation[*unregistered, *thPost]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*thUser]()},
		"unreg R":       &Relation[*thCountry, *unregistered]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*thUser]()},
		"of many":       &Relation[*thUser, *thPost]{Name: "x", Kind: HasMany, OfMany: "max", Many: func(*thUser) *[]*thPost { return nil }},
		"bad agg":       &Relation[*thUser, *thLogin]{Name: "x", Kind: HasOne, OfMany: "avg", One: func(*thUser) **thLogin { return nil }},
		"bad column":    &Relation[*thUser, *thLogin]{Name: "x", Kind: HasOne, OfMany: "max", OfManyColumn: "nope", One: func(*thUser) **thLogin { return nil }},
		"column only":   &Relation[*thUser, *thLogin]{Name: "x", Kind: HasOne, OfManyColumn: "at", One: func(*thUser) **thLogin { return nil }},
	} {
		if err := r.Resolve(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// Writes are not supported by through relations.
	ctx, _ := thSetup(t)
	if err := thCountryRel.Posts.Save(ctx, &thCountry{}, &thPost{}); err == nil {
		t.Errorf("through save succeeded")
	}
	// A through relation on a broken query keeps the error.
	if q := relThroughJoin(thCountryRel.Posts, errQ[*thPost](ErrModelNotFound)); q.Err() == nil {
		t.Errorf("error lost")
	}
}

// Source: DatabaseEloquentHasOneOfManyTest::testQualifyingSubSelectColumn
// and testItGuessesRelationName...: the SQL of a latestOfMany relation.
func TestOneOfManyQuery(t *testing.T) {
	ctx, _ := thSetup(t)
	u, err := FindOrFail[*thUser](ctx, 1)
	must(t, err)
	sql, err := thUserRel.LatestLogin.Query(ctx, u).ToSQL()
	must(t, err)
	want := `select "th_logins".* from "th_logins" inner join (select max("th_logins"."id") as "id_aggregate", "th_logins"."user_id" from "th_logins" where "th_logins"."user_id" = ? and "th_logins"."user_id" is not null group by "th_logins"."user_id") as "latestLogin" on "latestLogin"."id_aggregate" = "th_logins"."id" and "latestLogin"."user_id" = "th_logins"."user_id" where "th_logins"."user_id" = ? and "th_logins"."user_id" is not null`
	if sql != want {
		t.Errorf("sql =\n%s\nwant\n%s", sql, want)
	}
	// A relation named like the table gets the _of_many alias.
	sql, err = thUserRel.FirstLogin.Query(ctx, u).ToSQL()
	must(t, err)
	if !strings.Contains(sql, `min("th_logins"."id") as "id_aggregate"`) || !strings.Contains(sql, `as "th_logins_of_many" on`) {
		t.Errorf("oldest sql = %s", sql)
	}
	// A column other than the key breaks ties on the key (source:
	// testItEagerLoadsCorrectModelsWithMultipleColumnsOfMany...).
	sql, err = thUserRel.TopPrice.Query(ctx, u).ToSQL()
	must(t, err)
	want = `select "th_prices".* from "th_prices" inner join (select max("th_prices"."id") as "id_aggregate", min("th_prices"."price") as "price_aggregate", "th_prices"."user_id" from "th_prices" inner join (select max("th_prices"."price") as "price_aggregate", "th_prices"."user_id" from "th_prices" where "th_prices"."user_id" = ? and "th_prices"."user_id" is not null group by "th_prices"."user_id") as "topPrice" on "topPrice"."price_aggregate" = "th_prices"."price" and "topPrice"."user_id" = "th_prices"."user_id" group by "th_prices"."user_id") as "topPrice" on "topPrice"."id_aggregate" = "th_prices"."id" and "topPrice"."price_aggregate" = "th_prices"."price" and "topPrice"."user_id" = "th_prices"."user_id" where "th_prices"."user_id" = ? and "th_prices"."user_id" is not null`
	if sql != want {
		t.Errorf("tie sql =\n%s\nwant\n%s", sql, want)
	}

	for name, c := range map[string]struct {
		got  func() (int64, bool, error)
		want int64
	}{
		"latest": {func() (int64, bool, error) { m, ok, err := thUserRel.LatestLogin.First(ctx, u); return m.ID, ok, err }, 3},
		"oldest": {func() (int64, bool, error) { m, ok, err := thUserRel.FirstLogin.First(ctx, u); return m.ID, ok, err }, 1},
		"top":    {func() (int64, bool, error) { m, ok, err := thUserRel.TopPrice.First(ctx, u); return m.ID, ok, err }, 3},
		"cheap":  {func() (int64, bool, error) { m, ok, err := thUserRel.CheapPrice.First(ctx, u); return m.ID, ok, err }, 1},
	} {
		id, ok, err := c.got()
		if err != nil || !ok || id != c.want {
			t.Errorf("%s: id %d ok %v err %v, want %d", name, id, ok, err, c.want)
		}
	}
	n, err := thUserRel.TopPrice.Query(ctx, u).Count(ctx)
	if err != nil || n != 1 {
		t.Errorf("one of many count = %d, %v", n, err)
	}
}

// Source: EloquentHasOneOfManyTest::testEagerLoadingWithMultipleAggregates
// and friends: one query per relation, the parent constraint in the
// aggregate subquery.
func TestOneOfManyEager(t *testing.T) {
	ctx, log := thSetup(t)
	users, err := Query[*thUser](ctx).With("latestLogin", "th_logins", "topPrice", "cheapPrice").OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 5 {
		t.Fatalf("%d queries: %q", log.count(), log.sql)
	}
	if !strings.Contains(log.sql[1], `where "th_logins"."user_id" in (?, ?, ?) group by`) || strings.Contains(log.sql[1], `) as "latestLogin" on "latestLogin"."id_aggregate" = "th_logins"."id" and "latestLogin"."user_id" = "th_logins"."user_id" where`) {
		t.Errorf("eager sql = %s", log.sql[1])
	}
	if users[0].LatestLogin.ID != 3 || users[1].LatestLogin.ID != 4 || users[2].LatestLogin != nil {
		t.Errorf("latest = %v %v %v", users[0].LatestLogin, users[1].LatestLogin, users[2].LatestLogin)
	}
	if users[0].FirstLogin.ID != 1 || users[0].TopPrice.ID != 3 || users[1].TopPrice.ID != 5 || users[0].CheapPrice.ID != 1 {
		t.Errorf("first %v top %v/%v cheap %v", users[0].FirstLogin, users[0].TopPrice, users[1].TopPrice, users[0].CheapPrice)
	}
	if users[2].CheapPrice == nil || users[2].CheapPrice.UserID != 3 || Exists(users[2].CheapPrice) {
		t.Errorf("default price = %+v", users[2].CheapPrice)
	}
	// An eager constraint applies to the outer query: user 1's latest
	// login is "wed", so constraining to "mon" leaves it out.
	log.reset()
	users, err = Query[*thUser](ctx).With(map[string]any{
		"latestLogin:id,user_id,at": func(q *Q[*thLogin]) { q.Where("at", "mon") },
	}).OrderBy("id").Get(ctx)
	must(t, err)
	if users[0].LatestLogin != nil {
		t.Errorf("constrained latest = %+v (%q)", users[0].LatestLogin, log.sql)
	}
	if !strings.Contains(log.sql[1], `select "th_logins"."id", "th_logins"."user_id", "th_logins"."at" from`) {
		t.Errorf("columns not qualified: %s", log.sql[1])
	}
}

// The aggregate expression wraps with the compiling grammar and prefix.
func TestAggregateColumn(t *testing.T) {
	ctx, _ := thSetup(t)
	conn, err := (&Meta[*thUser]{}).conn(ctx)
	must(t, err)
	a := aggregateColumn{fn: "max", column: "t.id", alias: "id_aggregate", prefix: "p_"}
	if got := a.Value(Query[*thLogin](ctx).Builder().Grammar()); got != `max("p_t"."id") as "id_aggregate"` {
		t.Errorf("value = %s", got)
	}
	// An erroring query passes its error on. applyOneOfMany is internal:
	// resolve the relation as its public callers do.
	must(t, thUserRel.LatestLogin.Resolve())
	if q := relApplyOneOfMany(ctx, thUserRel.LatestLogin, conn, errQ[*thLogin](ErrModelNotFound), []string{"user_id"}, nil); q.Err() == nil {
		t.Errorf("error lost")
	}
	r := &Relation[*thUser, *thLogin]{Name: "y", Kind: HasOne, OfMany: "max", OfManyColumn: "at", One: func(m *thUser) **thLogin { return &m.LatestLogin }}
	must(t, r.Resolve())
	if q := relApplyOneOfMany(ctx, r, conn, Query[*thLogin](ctx), []string{"user_id"}, func(sub *Q[*thLogin]) { sub.err = ErrModelNotFound }); q.Err() == nil {
		t.Errorf("sub error lost")
	}
}

// Is on a HasOneThrough compares the far parent's key with the row's
// through key: a row loaded through the relation answers, one loaded on
// its own (no through key) does not.
func TestHasOneThroughIs(t *testing.T) {
	ctx, _ := thSetup(t)
	countries, err := Query[*thCountry](ctx).With(thCountryRel.FirstPost).OrderBy("id").Get(ctx)
	must(t, err)
	egypt, france := countries[0], countries[1]
	if !RelIs(thCountryRel.FirstPost, egypt, egypt.FirstPost) || RelIs(thCountryRel.FirstPost, france, egypt.FirstPost) {
		t.Errorf("Is on a loaded through row is wrong")
	}
	plain, err := FindOrFail[*thPost](ctx, egypt.FirstPost.ID)
	must(t, err)
	if RelIs(thCountryRel.FirstPost, egypt, plain) {
		t.Errorf("Is on a row without a through key = true")
	}
	if ok, err := RelIsCurrent(ctx, thCountryRel.FirstPost, egypt, plain); err != nil || !ok {
		t.Errorf("IsCurrent = %v, %v", ok, err)
	}
}
