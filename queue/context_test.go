package queue

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/ctxdata"
)

func contextField(ctx context.Context, t *testing.T) string {
	t.Helper()
	fs, err := ContextPayload(ctx, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 1 || fs[0].Key != ContextPayloadKey {
		t.Fatalf("fields %+v", fs)
	}
	return string(fs[0].Value)
}

func TestContextPayloadHandlesModels(t *testing.T) {
	// Source: ContextIntegrationTest::test_it_handles_eloquent
	useFakeModels(t)
	ctx := ctxdata.Add(context.Background(), "model", Model(&fakeUser{ID: 1, Rels: []string{"posts"}}))
	ctx = ctxdata.Add(ctx, "number", 55)
	got := contextField(ctx, t)
	want := `{"data":{"model":"O:45:\"Illuminate\\Contracts\\Database\\ModelIdentifier\":5:{s:5:\"class\";s:10:\"tests.User\";s:2:\"id\";i:1;s:9:\"relations\";a:0:{}s:10:\"connection\";s:7:\"testing\";s:15:\"collectionClass\";N;}","number":"i:55;"},"hidden":[]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	data, hidden, err := DecodeContext(json.RawMessage(got))
	if err != nil || hidden != nil || len(data) != 2 {
		t.Fatalf("decode %v %v %v", data, hidden, err)
	}
	restored := ctxdata.Import(context.Background(), data, hidden)
	if n, _ := ctxdata.Get(restored, "number"); n != 55 {
		t.Errorf("number %#v", n)
	}
	u, err := ContextModel[*fakeUser](restored, "model")
	if err != nil || u == nil || u.Name != "Tim" {
		t.Errorf("model %+v %v", u, err)
	}
	// Before dehydrating, the reference returns its own model.
	if u, _ := ContextModel[*fakeUser](ctx, "model"); u == nil || u.ID != 1 {
		t.Errorf("own model %+v", u)
	}
}

func TestContextPayloadFromPHP(t *testing.T) {
	// The exact context the source framework writes for a user and a number
	// (ContextIntegrationTest::test_it_handles_eloquent) decodes in Go.
	useFakeModels(t)
	php := `{"data":{"model":"O:45:\"Illuminate\\Contracts\\Database\\ModelIdentifier\":5:{s:5:\"class\";s:31:\"Illuminate\\Foundation\\Auth\\User\";s:2:\"id\";i:1;s:9:\"relations\";a:0:{}s:10:\"connection\";s:7:\"testing\";s:15:\"collectionClass\";N;}","number":"i:55;","list":"a:2:{i:0;s:1:\"a\";i:1;d:1.5;}","map":"a:1:{s:1:\"k\";b:1;}"},"hidden":{"secret":"s:3:\"pss\";"}}`
	data, hidden, err := DecodeContext(json.RawMessage(php))
	if err != nil {
		t.Fatal(err)
	}
	ctx := ctxdata.Import(context.Background(), data, hidden)
	id, _ := ctxdata.Get(ctx, "model")
	mi, ok := id.(ModelIdentifier)
	if !ok || mi.Class != `Illuminate\Foundation\Auth\User` || mi.ID != int64(1) || mi.Connection != "testing" || mi.CollectionClass != "" {
		t.Errorf("model %#v", id)
	}
	if v, _ := ctxdata.Get(ctx, "list"); !jsonEq(v, `["a",1.5]`) {
		t.Errorf("list %#v", v)
	}
	if v, _ := ctxdata.Get(ctx, "map"); !jsonEq(v, `{"k":true}`) {
		t.Errorf("map %#v", v)
	}
	if v, _ := ctxdata.GetHidden(ctx, "secret"); v != "pss" {
		t.Errorf("hidden %#v", v)
	}
}

func jsonEq(v any, want string) bool {
	b, _ := json.Marshal(v)
	return string(b) == want
}

func TestContextIgnoresDeletedModels(t *testing.T) {
	// Source: ContextIntegrationTest::test_it_ignores_deleted_models_when_hydrating,
	// test_it_ignores_deleted_models_within_collections_when_hydrating
	s := useFakeModels(t)
	ctx := ctxdata.Add(context.Background(), "model", Model(&fakeUser{ID: 1}))
	ctx = ctxdata.Add(ctx, "models", Models([]*fakeUser{{ID: 1}}))
	ctx = ctxdata.Add(ctx, "number", 55)
	raw := contextField(ctx, t)
	s.mu.Lock()
	delete(s.rows, 1)
	s.mu.Unlock()
	data, hidden, err := DecodeContext(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	ctx = ctxdata.Import(context.Background(), data, hidden)
	if u, err := ContextModel[*fakeUser](ctx, "model"); u != nil || err != nil {
		t.Errorf("deleted model %+v %v", u, err)
	}
	if us, err := ContextModels[*fakeUser](ctx, "models"); err != nil || us == nil || len(us) != 0 {
		t.Errorf("deleted models %#v %v", us, err)
	}
	if n, _ := ctxdata.Get(ctx, "number"); n != 55 {
		t.Errorf("number %v", n)
	}
	// Other lookups.
	if u, err := ContextModel[*fakeUser](ctx, "number"); u != nil || err != nil {
		t.Errorf("not a model %v %v", u, err)
	}
	if u, err := ContextModel[*fakeUser](ctx, "nothing"); u != nil || err != nil {
		t.Errorf("missing %v %v", u, err)
	}
	if _, err := ContextModel[*fakeUser](ctx, "models"); err == nil {
		t.Error("a list read as one model")
	}
	if us, err := ContextModels[*fakeUser](ctx, "nothing"); us != nil || err != nil {
		t.Errorf("missing list %v %v", us, err)
	}
	if us, err := ContextModels[*fakeUser](ctx, "number"); us != nil || err != nil {
		t.Errorf("not a list %v %v", us, err)
	}
	// A single identifier read as a list.
	one := ctxdata.Add(context.Background(), "m", ModelIdentifier{Class: "tests.User", ID: int64(2)})
	if us, err := ContextModels[*fakeUser](one, "m"); err != nil || len(us) != 1 {
		t.Errorf("single as list %v %v", us, err)
	}
	own := ctxdata.Add(context.Background(), "m", Models([]*fakeUser{{ID: 7}}))
	if us, _ := ContextModels[*fakeUser](own, "m"); len(us) != 1 || us[0].ID != 7 {
		t.Errorf("own models %v", us)
	}
}

func TestContextRejectsIncompleteClasses(t *testing.T) {
	// Source: ContextIntegrationTest::test_it_throws_on_incomplete_classes,
	// test_it_throws_generic_unserialize_exceptions
	for _, v := range []string{`O:18:"App\\MyContextClass":0:{}`, `bad data`} {
		raw, _ := json.Marshal(map[string]any{"data": map[string]string{"model": v}, "hidden": []any{}})
		if _, _, err := DecodeContext(raw); !errors.Is(err, ErrContextValue) {
			t.Errorf("%s: %v", v, err)
		}
	}
	if _, _, err := DecodeContext(json.RawMessage(`{"data":{"x":"O:18:\"App\\MyContextClass\":0:{}"}}`)); err == nil ||
		!strings.Contains(err.Error(), `App\MyContextClass`) {
		t.Errorf("class name: %v", err)
	}
	for _, bad := range []string{`[`, `{"data":[1]}`, `{"data":{"x":1}}`, `{"data":{"x" 1}}`} {
		if _, _, err := DecodeContext(json.RawMessage(bad)); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}

func TestContextHandlesErrorsManually(t *testing.T) {
	// Source: ContextIntegrationTest::test_it_can_handle_unserialize_exceptions_manually
	HandleContextErrorsUsing(func(_ error, key, value string, hidden bool) (any, error) {
		switch {
		case key == "model" && value == "bad data" && !hidden:
			return "replaced value 1", nil
		case key == "other" && value == "more bad data" && hidden:
			return "replaced value 2", nil
		}
		return nil, errors.New("unexpected " + key)
	})
	t.Cleanup(func() { HandleContextErrorsUsing(nil) })
	data, hidden, err := DecodeContext(json.RawMessage(`{"data":{"model":"bad data"},"hidden":{"other":"more bad data"}}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx := ctxdata.Import(context.Background(), data, hidden)
	if v, _ := ctxdata.Get(ctx, "model"); v != "replaced value 1" {
		t.Errorf("model %v", v)
	}
	if v, _ := ctxdata.GetHidden(ctx, "other"); v != "replaced value 2" {
		t.Errorf("other %v", v)
	}
	if _, _, err := DecodeContext(json.RawMessage(`{"data":{"x":"bad"}}`)); err == nil || err.Error() != "unexpected x" {
		t.Errorf("handler error: %v", err)
	}
}

func TestContextHydrateNull(t *testing.T) {
	// Source: ContextIntegrationTest::test_it_can_hydrate_null
	for _, raw := range []string{``, `null`, `{"data":[],"hidden":[]}`, `{"data":null}`} {
		data, hidden, err := DecodeContext(json.RawMessage(raw))
		if err != nil || data != nil || hidden != nil {
			t.Errorf("%q: %v %v %v", raw, data, hidden, err)
		}
	}
	if got := contextField(context.Background(), t); got != "null" {
		t.Errorf("empty context %s", got)
	}
}

func TestContextPayloadErrors(t *testing.T) {
	SetModels(nil)
	ctx := ctxdata.Add(context.Background(), "model", Model(&fakeUser{ID: 1}))
	if _, err := ContextPayload(ctx, "", "", nil); !errors.Is(err, ErrNoModelStore) {
		t.Errorf("visible: %v", err)
	}
	ctx = ctxdata.AddHidden(context.Background(), "ch", make(chan int))
	if _, err := ContextPayload(ctx, "", "", nil); err == nil {
		t.Error("a channel was serialized")
	}
	ctx = ctxdata.Add(context.Background(), "id", ModelIdentifier{Class: "c", ID: []any{int64(1)}, Connection: "x", CollectionClass: "C"})
	if got := contextField(ctx, t); !strings.Contains(got, `s:10:\"connection\";s:1:\"x\";s:15:\"collectionClass\";s:1:\"C\"`) {
		t.Errorf("identifier %s", got)
	}
}

type contextJob struct{}

func (contextJob) Handle(ctx context.Context) error {
	v, _ := ctxdata.Get(ctx, "trace")
	h, _ := ctxdata.GetHidden(ctx, "secret")
	seeListener("trace=" + v.(string) + " secret=" + h.(string) + " hydrated=" + boolStr(ctxdata.Has(ctx, "hydrated")))
	return nil
}

func boolStr(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func init() { Register[contextJob]("Tests.ContextJob") }

func TestContextTravelsWithJobs(t *testing.T) {
	// Source: ContextTest (dehydrating/hydrated callbacks around queued
	// jobs); the worker restores the dispatching context
	takeListenerSeen()
	ctxdata.Dehydrating(func(ctx context.Context) context.Context { return ctxdata.AddHidden(ctx, "secret", "s3") })
	ctxdata.Hydrated(func(ctx context.Context) context.Context { return ctxdata.Add(ctx, "hydrated", true) })
	t.Cleanup(ctxdata.ResetHooks)
	m, _ := newTestManager(t)
	m.CreatePayloadUsing(ContextPayload)
	c, _ := m.Connection("memory")
	ctx := ctxdata.Add(context.Background(), "trace", "abc")
	if _, err := c.Push(ctx, contextJob{}, ""); err != nil {
		t.Fatal(err)
	}
	// The dehydrating callback ran on a copy.
	if ctxdata.HasHidden(ctx, "secret") {
		t.Error("the dispatching ctx changed")
	}
	workOnce(t, m, "memory")
	if got := takeListenerSeen(); len(got) != 1 || got[0] != "trace=abc secret=s3 hydrated=yes" {
		t.Errorf("seen %v", got)
	}
	// A job whose context does not decode is an error.
	j := newJob(c, &syncRaw{body: []byte(`{"displayName":"Tests.ContextJob","job":"Illuminate\\Queue\\CallQueuedHandler@call","data":{"commandName":"Tests.ContextJob","command":"{}"},"illuminate:log:context":{"data":{"x":"bad"}}}`)}, "default")
	if err := safeFire(context.Background(), j); !errors.Is(err, ErrContextValue) {
		t.Errorf("bad context: %v", err)
	}
}

// A whole number of the dispatching context comes back as int, the type
// ctxdata keeps numbers in, and still reads as the int64 it was added as:
// a tenant id set as an int64 reaches the job.
func TestContextNumbersKeepTheirType(t *testing.T) {
	ctx := ctxdata.Add(context.Background(), "shop_id", int64(2))
	data, _, err := DecodeContext(json.RawMessage(contextField(ctx, t)))
	if err != nil {
		t.Fatal(err)
	}
	restored := ctxdata.Import(context.Background(), data, nil)
	if v, ok := ctxdata.Get(restored, "shop_id"); !ok || v != 2 {
		t.Fatalf("restored %#v, %v", v, ok)
	}
	if v, ok := ctxdata.Value[int64](restored, "shop_id"); !ok || v != 2 {
		t.Errorf("Value[int64] in the job = %v, %v", v, ok)
	}
}
