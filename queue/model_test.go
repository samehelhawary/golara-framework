package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/events"
)

// fakeUser is a model for the model reference tests; fakeModels is a
// ModelStore over an in-memory table of them.
type fakeUser struct {
	ID   int64
	Name string
	Rels []string // the relations loaded
}

type fakeModels struct {
	mu    sync.Mutex
	rows  map[int64]string
	loads int
}

func (s *fakeModels) Identify(key, model any) (string, any, []string, string, error) {
	u, ok := model.(*fakeUser)
	if !ok || key != modelKey[*fakeUser]() {
		return "", nil, nil, "", fmt.Errorf("not a fake user: %T", model)
	}
	return "tests.User", u.ID, u.Rels, "testing", nil
}

func (s *fakeModels) IdentifyAll(key, models any) (string, []any, []string, string, error) {
	us, ok := models.([]*fakeUser)
	if !ok {
		return "", nil, nil, "", fmt.Errorf("not fake users: %T", models)
	}
	ids := make([]any, len(us))
	for i, u := range us {
		ids[i] = u.ID
	}
	return "tests.User", ids, []string{"posts"}, "testing", nil
}

func (s *fakeModels) Load(_ context.Context, key, id any, rels []string, conn string) (any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loads++
	n, _ := id.(int64)
	if n == 500 {
		return nil, false, errors.New("database down")
	}
	name, ok := s.rows[n]
	if !ok {
		return nil, false, nil
	}
	return &fakeUser{ID: n, Name: name, Rels: rels}, true, nil
}

func (s *fakeModels) LoadAll(_ context.Context, key any, ids []any, rels []string, conn string) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loads++
	var out []*fakeUser
	for _, id := range ids {
		n, _ := id.(int64)
		if name, ok := s.rows[n]; ok {
			out = append(out, &fakeUser{ID: n, Name: name, Rels: rels})
		}
	}
	if out == nil {
		out = []*fakeUser{}
	}
	return out, nil
}

func useFakeModels(t *testing.T) *fakeModels {
	t.Helper()
	s := &fakeModels{rows: map[int64]string{1: "Tim", 2: "Ada", 3: "Bob"}}
	UseModels(s)
	t.Cleanup(func() { UseModels(nil) })
	return s
}

func TestModelRefJSON(t *testing.T) {
	// Source: SerializesModels / ModelIdentifier (class, id, relations,
	// connection, collectionClass)
	useFakeModels(t)
	b, err := json.Marshal(Model(&fakeUser{ID: 1, Rels: []string{"posts", "posts.comments"}}))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"class":"tests.User","id":1,"relations":["posts","posts.comments"],"connection":"testing","collectionClass":null}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
	b, err = json.Marshal(Models([]*fakeUser{{ID: 2}, {ID: 1}}))
	if err != nil || string(b) != `{"class":"tests.User","id":[2,1],"relations":["posts"],"connection":"testing","collectionClass":null}` {
		t.Errorf("collection %s %v", b, err)
	}
	b, _ = json.Marshal(Models[*fakeUser](nil))
	if string(b) != `{"class":"tests.User","id":[],"relations":["posts"],"connection":"testing","collectionClass":null}` {
		t.Errorf("empty collection %s", b)
	}
	var id ModelIdentifier
	if err := json.Unmarshal([]byte(`{"class":"c","id":[1,"x",2.5],"relations":null,"connection":null,"collectionClass":"C"}`), &id); err != nil {
		t.Fatal(err)
	}
	if !id.IsCollection() || id.CollectionClass != "C" || id.Connection != "" {
		t.Errorf("decoded %+v", id)
	}
	if ids := id.ID.([]any); ids[0] != int64(1) || ids[1] != "x" || ids[2] != 2.5 {
		t.Errorf("ids %#v", ids)
	}
	if b, _ := json.Marshal(id); string(b) != `{"class":"c","id":[1,"x",2.5],"relations":[],"connection":null,"collectionClass":"C"}` {
		t.Errorf("re-encoded %s", b)
	}
	if err := json.Unmarshal([]byte(`{"class":"c"}`), &id); err != nil || id.ID != nil {
		t.Errorf("no id: %+v %v", id, err)
	}
	for _, bad := range []string{`[`, `{"id":[}`} {
		if err := json.Unmarshal([]byte(bad), &id); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
	if _, err := json.Marshal(ModelIdentifier{ID: make(chan int)}); err == nil {
		t.Error("a channel id was encoded")
	}
}

func TestModelRefLoads(t *testing.T) {
	s := useFakeModels(t)
	ctx := context.Background()
	var ref ModelRef[*fakeUser]
	if err := json.Unmarshal([]byte(`{"class":"tests.User","id":2,"relations":["posts"],"connection":"testing"}`), &ref); err != nil {
		t.Fatal(err)
	}
	u, err := ref.Get(ctx)
	if err != nil || u.Name != "Ada" || len(u.Rels) != 1 {
		t.Fatalf("Get = %+v %v", u, err)
	}
	if _, _ = ref.Get(ctx); s.loads != 1 {
		t.Errorf("loaded %d times", s.loads)
	}
	id, err := ref.Identifier()
	if err != nil || id.ID != int64(2) {
		t.Errorf("identifier %+v %v", id, err)
	}
	// A deleted model.
	var gone ModelRef[*fakeUser]
	_ = json.Unmarshal([]byte(`{"class":"tests.User","id":9}`), &gone)
	if _, err := gone.Get(ctx); !errors.Is(err, ErrModelMissing) {
		t.Errorf("missing: %v", err)
	}
	var broken ModelRef[*fakeUser]
	_ = json.Unmarshal([]byte(`{"class":"tests.User","id":500}`), &broken)
	if _, err := broken.Get(ctx); err == nil || errors.Is(err, ErrModelMissing) {
		t.Errorf("store error: %v", err)
	}
	if _, err := (ModelRef[*fakeUser]{}).Get(ctx); err == nil {
		t.Error("an empty reference loaded")
	}
	// A reference made from a model returns it without loading.
	m := &fakeUser{ID: 3}
	if got, _ := Model(m).Get(ctx); got != m {
		t.Error("Model(m).Get is not m")
	}
	if err := json.Unmarshal([]byte(`[`), &gone); err == nil {
		t.Error("bad JSON decoded")
	}
}

func TestModelsRefLoads(t *testing.T) {
	// Source: SerializesAndRestoresModelIdentifiers::restoreCollection:
	// the order of the ids, the missing models left out
	useFakeModels(t)
	ctx := context.Background()
	var refs ModelsRef[*fakeUser]
	if err := json.Unmarshal([]byte(`{"class":"tests.User","id":[3,9,1]}`), &refs); err != nil {
		t.Fatal(err)
	}
	us, err := refs.Get(ctx)
	if err != nil || len(us) != 2 || us[0].Name != "Bob" || us[1].Name != "Tim" {
		t.Errorf("Get = %+v %v", us, err)
	}
	var empty ModelsRef[*fakeUser]
	_ = json.Unmarshal([]byte(`{"class":"tests.User","id":[]}`), &empty)
	if us, err := empty.Get(ctx); err != nil || us == nil || len(us) != 0 {
		t.Errorf("empty = %#v %v", us, err)
	}
	var one ModelsRef[*fakeUser]
	_ = json.Unmarshal([]byte(`{"class":"tests.User","id":2}`), &one)
	if us, _ := one.Get(ctx); len(us) != 1 {
		t.Errorf("single id = %v", us)
	}
	if _, err := (ModelsRef[*fakeUser]{}).Get(ctx); err == nil {
		t.Error("an empty reference loaded")
	}
	ms := []*fakeUser{{ID: 1}}
	if got, _ := Models(ms).Get(ctx); len(got) != 1 {
		t.Error("Models(ms).Get is not ms")
	}
	if id, _ := refs.Identifier(); id.ID.([]any)[0] != int64(3) {
		t.Errorf("identifier %+v", id)
	}
	if err := json.Unmarshal([]byte(`[`), &refs); err == nil {
		t.Error("bad JSON decoded")
	}
}

func TestModelRefWithoutStore(t *testing.T) {
	UseModels(nil)
	var ref ModelRef[*fakeUser]
	_ = json.Unmarshal([]byte(`{"class":"x","id":1}`), &ref)
	if _, err := ref.Get(context.Background()); !errors.Is(err, ErrNoModelStore) {
		t.Errorf("Get: %v", err)
	}
	var refs ModelsRef[*fakeUser]
	_ = json.Unmarshal([]byte(`{"class":"x","id":[1]}`), &refs)
	if _, err := refs.Get(context.Background()); !errors.Is(err, ErrNoModelStore) {
		t.Errorf("Get all: %v", err)
	}
	if _, err := json.Marshal(Model(&fakeUser{ID: 1})); !errors.Is(err, ErrNoModelStore) {
		t.Errorf("Marshal: %v", err)
	}
	if _, err := json.Marshal(Models([]*fakeUser{{ID: 1}})); !errors.Is(err, ErrNoModelStore) {
		t.Errorf("Marshal all: %v", err)
	}
}

func TestModelStoreErrors(t *testing.T) {
	UseModels(wrongModels{})
	t.Cleanup(func() { UseModels(nil) })
	ctx := context.Background()
	if _, err := json.Marshal(Model(&fakeUser{})); err == nil {
		t.Error("identify error ignored")
	}
	if _, err := json.Marshal(Models([]*fakeUser{})); err == nil {
		t.Error("identify all error ignored")
	}
	var ref ModelRef[*fakeUser]
	_ = json.Unmarshal([]byte(`{"id":1}`), &ref)
	if _, err := ref.Get(ctx); err == nil {
		t.Error("a wrong model type was returned")
	}
	var refs ModelsRef[*fakeUser]
	_ = json.Unmarshal([]byte(`{"id":[1]}`), &refs)
	if _, err := refs.Get(ctx); err == nil {
		t.Error("wrong models were returned")
	}
}

// wrongModels returns values of the wrong type, and errors.
type wrongModels struct{}

func (wrongModels) Identify(any, any) (string, any, []string, string, error) {
	return "", nil, nil, "", errors.New("no")
}
func (wrongModels) IdentifyAll(any, any) (string, []any, []string, string, error) {
	return "", nil, nil, "", errors.New("no")
}
func (wrongModels) Load(context.Context, any, any, []string, string) (any, bool, error) {
	return "a string", true, nil
}
func (wrongModels) LoadAll(context.Context, any, []any, []string, string) (any, error) {
	return "a string", nil
}

// refJob is a job with model references that loads them before it runs.
type refJob struct {
	User   ModelRef[*fakeUser]  `json:"user"`
	Others ModelsRef[*fakeUser] `json:"others"`
	Delete bool                 `json:"delete"`
}

func (j refJob) LoadModels(ctx context.Context) error { return LoadModels(ctx, j.User, j.Others) }
func (j refJob) Handle(ctx context.Context) error {
	u, err := j.User.Get(ctx)
	if err != nil {
		return err
	}
	os, _ := j.Others.Get(ctx)
	seeListener("model job " + u.Name + " " + itoa(len(os)))
	return nil
}
func (j refJob) Options() Options { return Options{DeleteWhenMissingModels: j.Delete} }

func init() { Register[refJob]("Tests.RefJob") }

func TestModelJobs(t *testing.T) {
	// Source: CallQueuedHandler (ModelNotFoundException,
	// deleteWhenMissingModels); JobChainingTest / ModelSerializationTest
	// restore the models in the worker
	s := useFakeModels(t)
	m, d := newTestManager(t)
	failed := record[JobFailed](d)
	c, _ := m.Connection("memory")
	ctx := context.Background()
	takeListenerSeen()
	if _, err := c.Push(ctx, refJob{User: Model(&fakeUser{ID: 1}), Others: Models([]*fakeUser{{ID: 2}, {ID: 3}})}, ""); err != nil {
		t.Fatal(err)
	}
	workOnce(t, m, "memory")
	if got := takeListenerSeen(); len(got) != 1 || got[0] != "model job Tim 2" {
		t.Errorf("seen %v", got)
	}
	// A deleted user: the job is deleted silently with
	// DeleteWhenMissingModels, and fails without it.
	push := func(del bool) {
		if _, err := c.Push(ctx, refJob{User: Model(&fakeUser{ID: 2}), Delete: del}, ""); err != nil {
			t.Fatal(err)
		}
	}
	push(true)
	push(false)
	s.mu.Lock()
	delete(s.rows, 2)
	s.mu.Unlock()
	workOnce(t, m, "memory")
	workOnce(t, m, "memory")
	if got := takeListenerSeen(); len(got) != 0 {
		t.Errorf("ran %v", got)
	}
	if n, _ := c.Size(ctx, ""); n != 0 {
		t.Errorf("%d jobs left", n)
	}
	if got := failed(); len(got) != 1 || !errors.Is(got[0].Err, ErrModelMissing) {
		t.Errorf("failed %v", got)
	}
}

// eventWithModel is an event holding a model, for a queued listener.
type eventWithModel struct {
	User ModelRef[*fakeUser] `json:"user"`
}

func (e eventWithModel) LoadModels(ctx context.Context) error { return LoadModels(ctx, e.User) }

type modelListener struct{}

func (modelListener) ShouldQueue() {}
func (modelListener) Handle(ctx context.Context, e eventWithModel) error {
	u, err := e.User.Get(ctx)
	if err != nil {
		return err
	}
	seeListener("listener " + u.Name)
	return nil
}
func (modelListener) Options() Options { return Options{DeleteWhenMissingModels: true} }

func init() {
	RegisterListener[modelListener, eventWithModel]("Tests.ModelListener", func() modelListener { return modelListener{} })
}

func TestQueuedListenerEventModels(t *testing.T) {
	// Source: QueuedEventsTest (events holding models are serialized with
	// SerializesModels); a deleted model deletes the queued listener with
	// deleteWhenMissingModels
	s := useFakeModels(t)
	m, d, _ := queuedEvents(t)
	m.SetDefaultConnection("memory")
	ctx := context.Background()
	failed := record[JobFailed](m.events)
	events.ListenHandler[eventWithModel](d, modelListener{})
	if err := events.DispatchTo(ctx, d, eventWithModel{User: Model(&fakeUser{ID: 1})}); err != nil {
		t.Fatal(err)
	}
	workOnce(t, m, "memory")
	if got := takeListenerSeen(); len(got) != 1 || got[0] != "listener Tim" {
		t.Errorf("seen %v", got)
	}
	if err := events.DispatchTo(ctx, d, eventWithModel{User: Model(&fakeUser{ID: 3})}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	delete(s.rows, 3)
	s.mu.Unlock()
	workOnce(t, m, "memory")
	if got := takeListenerSeen(); len(got) != 0 || len(failed()) != 0 {
		t.Errorf("ran %v", got)
	}
}
