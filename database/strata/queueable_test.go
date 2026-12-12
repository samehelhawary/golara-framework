package strata

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/queue"
)

func useQueueModels(t *testing.T) {
	t.Helper()
	queue.UseModels(QueueModels())
	t.Cleanup(func() { queue.UseModels(nil) })
}

func TestQueueableCollectionImplementation(t *testing.T) {
	// Source: DatabaseEloquentCollectionTest::testQueueableCollectionImplementation;
	// DatabaseEloquentCollectionQueueableTest::testSerializesModelEntitiesById
	if got := QueueableClass[*rlUser](); got != "strata.rlUser" {
		t.Errorf("class %q", got)
	}
	users := []*rlUser{{IDModel: IDModel{ID: 3}}, {IDModel: IDModel{ID: 1}}}
	if ids := QueueableIDMany(users); !slices.Equal(ids, []any{int64(3), int64(1)}) {
		t.Errorf("ids %#v", ids)
	}
	if id := QueueableID(users[0]); id != int64(3) {
		t.Errorf("id %#v", id)
	}
	// testQueueableCollectionImplementationThrowsExceptionOnMultipleModelTypes:
	// a []T holds one model type by construction; the store refuses
	// anything else.
	if _, _, _, _, err := QueueModels().IdentifyAll(metaKey[*rlUser](), []*rlPost{{}}); err == nil {
		t.Error("posts identified as users")
	}
	if _, _, _, _, err := QueueModels().Identify(metaKey[*rlUser](), &rlPost{}); err == nil {
		t.Error("a post identified as a user")
	}
}

func TestJSONSerializationOfQueueableIDs(t *testing.T) {
	// Source: DatabaseEloquentCollectionQueueableTest::testJsonSerializationOfCollectionQueueableIdsWorks,
	// testSerializesPivotsEntitiesId (string keys serialize as they are)
	useQueueModels(t)
	setup(t)
	b, err := json.Marshal(queue.Models([]*testTag{{Slug: "go"}, {Slug: "php"}}))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"class":"strata.testTag","id":["go","php"],"relations":[],"connection":"sqlite","collectionClass":null}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestQueueableRelationshipsReturnsOnlyRelationsCommonToAllModels(t *testing.T) {
	// Source: DatabaseEloquentCollectionTest::testQueueableRelationshipsReturnsOnlyRelationsCommonToAllModels,
	// testQueueableRelationshipsIgnoreCollectionKeys
	var a, b rlUser
	post := rlPost{}
	must(t, RelSet(rlPostRel.Comments, &post))
	must(t, RelSet(rlUserRel.Posts, &a, &post))
	must(t, RelSet(rlUserRel.Profile, &a, &rlProfile{}))
	must(t, RelSet(rlUserRel.Posts, &b))
	if got := QueueableRelations(&a); !slices.Equal(got, []string{"posts", "posts.comments", "profile"}) {
		t.Errorf("relations of a %q", got)
	}
	if got := QueueableRelationsAll([]*rlUser{&a, &b}); !slices.Equal(got, []string{"posts"}) {
		t.Errorf("common %q", got)
	}
	if got := QueueableRelationsAll([]*rlUser{{}, {}}); got == nil || len(got) != 0 {
		t.Errorf("none %#v", got)
	}
	if got := QueueableRelationsAll[*rlUser](nil); got == nil || len(got) != 0 {
		t.Errorf("empty %#v", got)
	}
	if QueueableRelations(&unregistered{}) != nil || QueueableRelationsAll([]*unregistered{{}}) != nil {
		t.Error("relations of an unregistered type")
	}
}

// Source: ModelSerializationTest / SerializesModels: the worker loads the
// model again with its relations, from the write connection, without
// global scopes; collections keep the order of their ids and leave out
// deleted models.
func TestQueueModelsLoad(t *testing.T) {
	useQueueModels(t)
	ctx, _, log := rlSetup(t)
	users := rlSeed(ctx, t, 3, 2, 1)
	u, err := Query[*rlUser](ctx).With("posts.comments").WhereKey(users[1].ID).FirstOrFail(ctx)
	must(t, err)
	b, err := json.Marshal(queue.Model(u))
	must(t, err)
	if string(b) != `{"class":"strata.rlUser","id":2,"relations":["posts","posts.comments"],"connection":"sqlite","collectionClass":null}` {
		t.Fatalf("reference %s", b)
	}
	var ref queue.ModelRef[*rlUser]
	must(t, json.Unmarshal(b, &ref))
	log.reset()
	got, err := ref.Get(ctx)
	must(t, err)
	if got.Name != "u2" || len(got.Posts) != 2 || len(got.Posts[0].Comments) != 1 || log.count() != 3 {
		t.Errorf("loaded %+v after %d queries", got, log.count())
	}

	// A collection: its order, a deleted model left out.
	refs := queue.Models([]*rlUser{users[2], users[0], users[1]})
	b, err = json.Marshal(refs)
	must(t, err)
	_, err = Query[*rlUser](ctx).WhereKey(users[0].ID).Delete(ctx)
	must(t, err)
	var many queue.ModelsRef[*rlUser]
	must(t, json.Unmarshal(b, &many))
	list, err := many.Get(ctx)
	must(t, err)
	if len(list) != 2 || list[0].Name != "u3" || list[1].Name != "u2" {
		t.Errorf("collection %+v", list)
	}

	// A deleted model.
	var gone queue.ModelRef[*rlUser]
	must(t, json.Unmarshal([]byte(`{"class":"strata.rlUser","id":1,"relations":["posts"],"connection":"sqlite"}`), &gone))
	if _, err := gone.Get(ctx); !errors.Is(err, queue.ErrModelMissing) {
		t.Errorf("deleted: %v", err)
	}

	// A collection with relations loads them on the models found.
	var withRels queue.ModelsRef[*rlUser]
	must(t, json.Unmarshal([]byte(`{"class":"strata.rlUser","id":[3,2],"relations":["posts"],"connection":"sqlite"}`), &withRels))
	list, err = withRels.Get(ctx)
	must(t, err)
	if len(list) != 2 || len(list[0].Posts) != 2 {
		t.Errorf("with relations %+v", list)
	}
	var none queue.ModelsRef[*rlUser]
	must(t, json.Unmarshal([]byte(`{"class":"strata.rlUser","id":[]}`), &none))
	if list, err := none.Get(ctx); err != nil || len(list) != 0 {
		t.Errorf("no ids %v %v", list, err)
	}
	// Another connection name falls back to the model's default query.
	var other queue.ModelRef[*rlUser]
	must(t, json.Unmarshal([]byte(`{"class":"strata.rlUser","id":2,"connection":"missing"}`), &other))
	if m, err := other.Get(ctx); err != nil || m.Name != "u2" {
		t.Errorf("other connection %v %v", m, err)
	}
}

func TestQueueModelsUnregistered(t *testing.T) {
	s := QueueModels()
	ctx := context.Background()
	key := metaKey[*unregistered]()
	if _, _, _, _, err := s.Identify(key, &unregistered{}); !errors.Is(err, ErrNotModel) {
		t.Errorf("Identify: %v", err)
	}
	if _, _, _, _, err := s.IdentifyAll(key, []*unregistered{}); !errors.Is(err, ErrNotModel) {
		t.Errorf("IdentifyAll: %v", err)
	}
	if _, _, err := s.Load(ctx, key, 1, nil, ""); !errors.Is(err, ErrNotModel) {
		t.Errorf("Load: %v", err)
	}
	if _, err := s.LoadAll(ctx, key, []any{1}, nil, ""); !errors.Is(err, ErrNotModel) {
		t.Errorf("LoadAll: %v", err)
	}
}

// Source: ModelSerializationTest on PostgreSQL and MySQL: references load
// again in order, with their relations, without deleted rows.
func TestIntegrationQueueModels(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			useQueueModels(t)
			ctx := context.Background()
			id, ts := "id bigserial primary key", "created_at timestamp null, updated_at timestamp null"
			if driver == "mysql" {
				id = "id bigint unsigned auto_increment primary key"
			}
			tables := map[string]string{
				"rl_users":    id + ", name varchar(100) not null, " + ts,
				"rl_posts":    id + ", user_id bigint null, title varchar(100) not null, published boolean not null default false, " + ts,
				"rl_comments": id + ", post_id bigint null, body varchar(100) not null, " + ts,
			}
			for name, cols := range tables {
				must(t, conn.Statement(ctx, "drop table if exists "+name))
				must(t, conn.Statement(ctx, "create table "+name+" ("+cols+")"))
			}
			t.Cleanup(func() {
				for name := range tables {
					_ = conn.Statement(context.Background(), "drop table if exists "+name)
				}
			})
			users := rlSeed(ctx, t, 3, 2, 1)
			loaded, err := Query[*rlUser](ctx).With("posts.comments").OrderByDesc("id").Get(ctx)
			must(t, err)
			b, err := json.Marshal(queue.Models(loaded))
			must(t, err)
			_, err = Query[*rlUser](ctx).WhereKey(users[1].ID).Delete(ctx)
			must(t, err)
			var refs queue.ModelsRef[*rlUser]
			must(t, json.Unmarshal(b, &refs))
			list, err := refs.Get(ctx)
			must(t, err)
			if len(list) != 2 || list[0].Name != "u3" || list[1].Name != "u1" || len(list[0].Posts) != 2 || len(list[0].Posts[1].Comments) != 1 {
				t.Errorf("loaded %+v", list)
			}
			b, err = json.Marshal(queue.Model(loaded[0]))
			must(t, err)
			var ref queue.ModelRef[*rlUser]
			must(t, json.Unmarshal(b, &ref))
			if u, err := ref.Get(ctx); err != nil || u.Name != "u3" || len(u.Posts) != 2 {
				t.Errorf("model %+v %v", u, err)
			}
		})
	}
}
