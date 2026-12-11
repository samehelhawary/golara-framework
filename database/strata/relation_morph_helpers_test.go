package strata

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// The morph fixtures: posts and videos (aliases "post" and "video") have
// comments (morphMany), an image (morphOne) and tags (morphToMany through
// "taggables"); comments point back with a morphTo; tags list their posts
// and videos (morphedByMany). mpOrphan has no alias.

type mpUser struct {
	IDModel
	Name string
}

type mpPost struct {
	IDModel
	UserID   int64
	Title    string
	Author   *mpUser
	Comments []*mpComment
	Image    *mpImage
	Tags     []*mpTag
}

type mpVideo struct {
	IDModel
	Title    string
	Comments []*mpComment
	Tags     []*mpTag
}

type mpComment struct {
	IDModel
	Body            string
	CommentableType string
	CommentableID   int64
	Commentable     *Morph
}

type mpImage struct {
	IDModel
	URL           string
	ImageableType string
	ImageableID   int64
}

type mpTag struct {
	IDModel
	Name   string
	Posts  []*mpPost
	Videos []*mpVideo
}

// mpNote points at posts with a text id and a nullable type: by key
// (Subject) and by title (Titled, an owner key).
type mpNote struct {
	IDModel
	SubjectType *string
	SubjectID   string
	Subject     *Morph
	Titled      *Morph
}

type mpOrphan struct {
	IDModel
	Name     string
	Comments []*mpComment
}

var (
	mpPostAuthor   = &Relation[*mpPost, *mpUser]{Name: "author", Kind: BelongsTo, ForeignKey: "user_id", One: func(m *mpPost) **mpUser { return &m.Author }}
	mpPostComments = &Relation[*mpPost, *mpComment]{Name: "comments", Kind: MorphMany, MorphName: "commentable", Many: func(m *mpPost) *[]*mpComment { return &m.Comments }}
	mpPostImage    = &Relation[*mpPost, *mpImage]{Name: "image", Kind: MorphOne, MorphName: "imageable", One: func(m *mpPost) **mpImage { return &m.Image }}
	mpPostTags     = &Relation[*mpPost, *mpTag]{
		Name: "tags", Kind: MorphToMany, MorphName: "taggable", PivotTimestamps: true,
		Many: func(m *mpPost) *[]*mpTag { return &m.Tags },
	}
	mpVideoComments = &Relation[*mpVideo, *mpComment]{Name: "comments", Kind: MorphMany, MorphName: "commentable", Many: func(m *mpVideo) *[]*mpComment { return &m.Comments }}
	mpVideoTags     = &Relation[*mpVideo, *mpTag]{
		Name: "tags", Kind: MorphToMany, MorphName: "taggable", PivotTimestamps: true,
		Many: func(m *mpVideo) *[]*mpTag { return &m.Tags },
	}
	mpCommentable = &Relation[*mpComment, *Morph]{Name: "commentable", Kind: MorphTo, Touch: true, One: func(m *mpComment) **Morph { return &m.Commentable }}
	mpTagPosts    = &Relation[*mpTag, *mpPost]{Name: "posts", Kind: MorphedByMany, MorphName: "taggable", Many: func(m *mpTag) *[]*mpPost { return &m.Posts }}
	mpTagVideos   = &Relation[*mpTag, *mpVideo]{Name: "videos", Kind: MorphedByMany, MorphName: "taggable", Many: func(m *mpTag) *[]*mpVideo { return &m.Videos }}
	mpSubject     = &Relation[*mpNote, *Morph]{Name: "subject", Kind: MorphTo, One: func(m *mpNote) **Morph { return &m.Subject }}
	mpNoteTitled  = &Relation[*mpNote, *Morph]{Name: "titled", Kind: MorphTo, MorphName: "subject", OwnerKey: "title", One: func(m *mpNote) **Morph { return &m.Titled }}
	mpOrphanNotes = &Relation[*mpOrphan, *mpComment]{Name: "comments", Kind: MorphMany, MorphName: "commentable", Many: func(m *mpOrphan) *[]*mpComment { return &m.Comments }}
)

// idMeta returns the Meta of a model with an id, the given columns and
// the two timestamps.
func idMeta[T any](name, table string, cols []string, ptr func(T) []any, val func(T) []any, state func(T) *State, rels []Relationship[T]) *Meta[T] {
	all := append(append([]string{"id"}, cols...), "created_at", "updated_at")
	return &Meta[T]{
		Name: name, Table: table, PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns:   all,
		Ptr:       func(m T, i int) any { return ptr(m)[i] },
		Value:     func(m T, i int) any { return val(m)[i] },
		State:     state,
		Relations: rels,
		Guarded:   []string{},
	}
}

func init() {
	Register(idMeta("MpUser", "mp_users", []string{"name"},
		func(m *mpUser) []any { return []any{&m.ID, &m.Name, &m.CreatedAt, &m.UpdatedAt} },
		func(m *mpUser) []any { return []any{m.ID, m.Name, m.CreatedAt, m.UpdatedAt} },
		func(m *mpUser) *State { return m.StrataState() }, nil))
	Register(idMeta("MpPost", "mp_posts", []string{"user_id", "title"},
		func(m *mpPost) []any { return []any{&m.ID, &m.UserID, &m.Title, &m.CreatedAt, &m.UpdatedAt} },
		func(m *mpPost) []any { return []any{m.ID, m.UserID, m.Title, m.CreatedAt, m.UpdatedAt} },
		func(m *mpPost) *State { return m.StrataState() },
		[]Relationship[*mpPost]{mpPostAuthor, mpPostComments, mpPostImage, mpPostTags}))
	Register(idMeta("MpVideo", "mp_videos", []string{"title"},
		func(m *mpVideo) []any { return []any{&m.ID, &m.Title, &m.CreatedAt, &m.UpdatedAt} },
		func(m *mpVideo) []any { return []any{m.ID, m.Title, m.CreatedAt, m.UpdatedAt} },
		func(m *mpVideo) *State { return m.StrataState() },
		[]Relationship[*mpVideo]{mpVideoComments, mpVideoTags}))
	Register(idMeta("MpComment", "mp_comments", []string{"body", "commentable_type", "commentable_id"},
		func(m *mpComment) []any {
			return []any{&m.ID, &m.Body, &m.CommentableType, &m.CommentableID, &m.CreatedAt, &m.UpdatedAt}
		},
		func(m *mpComment) []any {
			return []any{m.ID, m.Body, m.CommentableType, m.CommentableID, m.CreatedAt, m.UpdatedAt}
		},
		func(m *mpComment) *State { return m.StrataState() },
		[]Relationship[*mpComment]{mpCommentable}))
	Register(idMeta("MpImage", "mp_images", []string{"url", "imageable_type", "imageable_id"},
		func(m *mpImage) []any {
			return []any{&m.ID, &m.URL, &m.ImageableType, &m.ImageableID, &m.CreatedAt, &m.UpdatedAt}
		},
		func(m *mpImage) []any {
			return []any{m.ID, m.URL, m.ImageableType, m.ImageableID, m.CreatedAt, m.UpdatedAt}
		},
		func(m *mpImage) *State { return m.StrataState() }, nil))
	Register(idMeta("MpTag", "mp_tags", []string{"name"},
		func(m *mpTag) []any { return []any{&m.ID, &m.Name, &m.CreatedAt, &m.UpdatedAt} },
		func(m *mpTag) []any { return []any{m.ID, m.Name, m.CreatedAt, m.UpdatedAt} },
		func(m *mpTag) *State { return m.StrataState() },
		[]Relationship[*mpTag]{mpTagPosts, mpTagVideos}))
	Register(idMeta("MpOrphan", "mp_orphans", []string{"name"},
		func(m *mpOrphan) []any { return []any{&m.ID, &m.Name, &m.CreatedAt, &m.UpdatedAt} },
		func(m *mpOrphan) []any { return []any{m.ID, m.Name, m.CreatedAt, m.UpdatedAt} },
		func(m *mpOrphan) *State { return m.StrataState() },
		[]Relationship[*mpOrphan]{mpOrphanNotes}))

	Register(idMeta("MpNote", "mp_notes", []string{"subject_type", "subject_id"},
		func(m *mpNote) []any { return []any{&m.ID, &m.SubjectType, &m.SubjectID, &m.CreatedAt, &m.UpdatedAt} },
		func(m *mpNote) []any { return []any{m.ID, m.SubjectType, m.SubjectID, m.CreatedAt, m.UpdatedAt} },
		func(m *mpNote) *State { return m.StrataState() },
		[]Relationship[*mpNote]{mpSubject, mpNoteTitled}))

	MorphAlias[*mpPost]("post")
	MorphAlias[*mpVideo]("video")
	MorphAlias[*mpUser]("mp_user")
}

// mpTables returns the DDL of the fixtures for a driver.
func mpTables(driver string) []string {
	id, ts, text := "integer primary key autoincrement", "datetime", "text"
	switch driver {
	case "pgsql":
		id, ts, text = "bigserial primary key", "timestamp", "varchar(191)"
	case "mysql":
		id, ts, text = "bigint unsigned auto_increment primary key", "datetime", "varchar(191)"
	}
	stamps := "created_at " + ts + " null, updated_at " + ts + " null"
	return []string{
		"create table mp_users (id " + id + ", name " + text + " not null, " + stamps + ")",
		"create table mp_posts (id " + id + ", user_id bigint not null default 0, title " + text + " not null, " + stamps + ")",
		"create table mp_videos (id " + id + ", title " + text + " not null, " + stamps + ")",
		"create table mp_comments (id " + id + ", body " + text + " not null, commentable_type " + text + " null, commentable_id bigint null, " + stamps + ")",
		"create table mp_images (id " + id + ", url " + text + " not null, imageable_type " + text + " not null, imageable_id bigint not null, " + stamps + ")",
		"create table mp_tags (id " + id + ", name " + text + " not null, " + stamps + ")",
		"create table taggables (mp_tag_id bigint not null, taggable_id bigint not null, taggable_type " + text + " not null, " + stamps + ")",
		"create table mp_notes (id " + id + ", subject_type " + text + " null, subject_id " + text + " not null, " + stamps + ")",
		"create table mp_orphans (id " + id + ", name " + text + " not null, " + stamps + ")",
	}
}

var mpTableNames = []string{"mp_users", "mp_posts", "mp_videos", "mp_comments", "mp_images", "mp_tags", "taggables", "mp_notes", "mp_orphans"}

// mpSetup creates the fixtures on an in-memory SQLite connection with a
// fake clock and a query log.
func mpSetup(t testing.TB) (context.Context, *chrono.Fake, *queryLog) {
	t.Helper()
	conn := setup(t)
	return mpPrepare(t, conn, "sqlite")
}

func mpPrepare(t testing.TB, conn *database.Connection, driver string) (context.Context, *chrono.Fake, *queryLog) {
	t.Helper()
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)
	for _, name := range mpTableNames {
		must(t, conn.Statement(ctx, "drop table if exists "+name))
	}
	for _, s := range mpTables(driver) {
		must(t, conn.Statement(ctx, s))
	}
	t.Cleanup(func() {
		for _, name := range mpTableNames {
			_ = conn.Statement(context.Background(), "drop table if exists "+name)
		}
	})
	log := &queryLog{}
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log.sql = append(log.sql, e.SQL) })
	return ctx, clock, log
}

// mpWorld is the seeded fixture data.
type mpWorld struct {
	user           mpUser
	post1, post2   mpPost
	video1, video2 mpVideo
	tags           []*mpTag
}

// mpSeed creates two posts and two videos (so post 1 and video 1 share
// id 1), two comments on each post and video, an image on post 1, three
// tags, and a comment with no commentable.
func mpSeed(ctx context.Context, t testing.TB) mpWorld {
	t.Helper()
	var w mpWorld
	w.user = mpUser{Name: "taylor"}
	must(t, Create(ctx, &w.user))
	w.post1 = mpPost{Title: "p1", UserID: w.user.ID}
	w.post2 = mpPost{Title: "p2", UserID: w.user.ID}
	w.video1 = mpVideo{Title: "v1"}
	w.video2 = mpVideo{Title: "v2"}
	for _, m := range []*mpPost{&w.post1, &w.post2} {
		must(t, Create(ctx, m))
	}
	for _, m := range []*mpVideo{&w.video1, &w.video2} {
		must(t, Create(ctx, m))
	}
	comment := func(typ string, id int64, body string) {
		c := mpComment{Body: body, CommentableType: typ, CommentableID: id}
		must(t, Create(ctx, &c))
	}
	comment("post", w.post1.ID, "p1-a")
	comment("video", w.video1.ID, "v1-a")
	comment("post", w.post1.ID, "p1-b")
	comment("post", w.post2.ID, "p2-a")
	comment("video", w.video2.ID, "v2-a")
	comment("video", w.video1.ID, "v1-b")
	comment("", 0, "orphan")
	img := mpImage{URL: "p1.png", ImageableType: "post", ImageableID: w.post1.ID}
	must(t, Create(ctx, &img))
	// An image of video 1 shares the id of post 1.
	img = mpImage{URL: "v1.png", ImageableType: "video", ImageableID: w.video1.ID}
	must(t, Create(ctx, &img))
	for _, name := range []string{"go", "php", "sql"} {
		tag := mpTag{Name: name}
		must(t, Create(ctx, &tag))
		w.tags = append(w.tags, &tag)
	}
	return w
}

func commentBodies(cs []*mpComment) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Body
	}
	return out
}

func tagNames(ts []*mpTag) []string {
	out := make([]string, len(ts))
	for i, tg := range ts {
		out[i] = tg.Name
	}
	return out
}
