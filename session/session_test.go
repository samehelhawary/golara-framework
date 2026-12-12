package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/manager"
)

const validID = "SomeValidSessionIdentifier1234567890abcd"

func clockCtx(t time.Time) (context.Context, *chrono.Fake) {
	f := chrono.NewFake(t)
	return chrono.WithClock(context.Background(), f), f
}

func newStore(t *testing.T, h Handler) *Store {
	t.Helper()
	s := NewStore("name", h, validID)
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func flashList(s *Store, key string) []string { return s.stringList(key) }

func TestSessionIsLoadedFromHandler(t *testing.T) {
	// Source: SessionStoreTest::testSessionIsLoadedFromHandler
	h := NewMemoryHandler(10)
	_ = h.Write(context.Background(), validID, []byte(`{"foo":"bar","bagged":{"name":"taylor"}}`))
	s := newStore(t, h)
	if v, _ := s.Get("foo"); v != "bar" {
		t.Errorf("foo = %v", v)
	}
	if v, _ := s.Get("bagged.name"); v != "taylor" {
		t.Errorf("bagged.name = %v", v)
	}
	if !s.IsStarted() || len(s.Token()) != IDLength {
		t.Error("started / token")
	}
}

func TestCorruptPayloadIsEmptySession(t *testing.T) {
	h := NewMemoryHandler(10)
	_ = h.Write(context.Background(), validID, []byte(`not json`))
	s := newStore(t, h)
	if len(s.All()) != 1 { // only _token
		t.Errorf("all = %v", s.All())
	}
}

func TestIDs(t *testing.T) {
	// Source: SessionStoreTest::testCantSetInvalidId, testName
	s := NewStore("name", NewNullHandler(), "")
	if !IsValidID(s.ID()) {
		t.Fatalf("generated id %q invalid", s.ID())
	}
	for _, bad := range []string{"", "short", strings.Repeat("a", 39) + "!", strings.Repeat("a", 41)} {
		s.SetID(bad)
		if s.ID() == bad || !IsValidID(s.ID()) {
			t.Errorf("SetID(%q) accepted", bad)
		}
	}
	s.SetID(validID)
	if s.ID() != validID {
		t.Error("valid id rejected")
	}
	if s.Name() != "name" {
		t.Error("name")
	}
	s.SetName("foo")
	if s.Name() != "foo" {
		t.Error("SetName")
	}
	s.SetHandler(NewMemoryHandler(1))
	if _, ok := s.Handler().(*MemoryHandler); !ok {
		t.Error("SetHandler")
	}
}

func TestMigrationRegenerationInvalidate(t *testing.T) {
	// Source: SessionStoreTest::testSessionMigration, testSessionRegeneration, testSessionInvalidate
	h := NewMemoryHandler(10)
	_ = h.Write(context.Background(), validID, []byte(`{"foo":"bar"}`))
	s := newStore(t, h)
	tok := s.Token()

	if err := s.Migrate(); err != nil || s.ID() == validID {
		t.Fatal("migrate")
	}
	if h.Len() != 1 {
		t.Error("migrate(false) must keep the old record")
	}
	if s.Token() != tok {
		t.Error("migrate must keep the token")
	}

	old := s.ID()
	_ = h.Write(context.Background(), old, []byte(`{}`))
	if err := s.RegenerateAndDestroy(); err != nil || s.ID() == old || s.Token() == tok {
		t.Fatal("regenerate")
	}
	if b, _ := h.Read(context.Background(), old); b != nil {
		t.Error("regenerate(true) must destroy the old record")
	}

	cur := s.ID()
	_ = h.Write(context.Background(), cur, []byte(`{}`))
	if err := s.Invalidate(); err != nil || s.ID() == cur || len(s.All()) != 0 {
		t.Fatalf("invalidate: %v %v", err, s.All())
	}
	if b, _ := h.Read(context.Background(), cur); b != nil {
		t.Error("invalidate must destroy the old record")
	}
}

type failingHandler struct{ NullHandler }

var errBoom = errors.New("boom")

func (failingHandler) Read(context.Context, string) ([]byte, error) { return nil, errBoom }
func (failingHandler) Write(context.Context, string, []byte) error  { return errBoom }
func (failingHandler) Destroy(context.Context, string) error        { return errBoom }

func TestHandlerErrors(t *testing.T) {
	s := NewStore("n", failingHandler{}, validID)
	if err := s.Start(context.Background()); !errors.Is(err, errBoom) {
		t.Errorf("start: %v", err)
	}
	if err := s.Save(context.Background()); !errors.Is(err, errBoom) {
		t.Errorf("save: %v", err)
	}
	if err := s.RegenerateAndDestroy(); !errors.Is(err, errBoom) {
		t.Errorf("regenerate: %v", err)
	}
}

func TestSaveWritesJSON(t *testing.T) {
	// Source: SessionStoreTest::testBrandNewSessionIsProperlySaved, testSessionIsProperlyUpdated
	h := NewMemoryHandler(10)
	s := newStore(t, h)
	s.Put("foo", "bar")
	s.Flash("baz", "boom")
	if err := s.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.IsStarted() {
		t.Error("save must clear started")
	}
	raw, _ := h.Read(context.Background(), validID)
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["foo"] != "bar" || got["baz"] != "boom" || got["_token"] == nil {
		t.Errorf("saved = %v", got)
	}
	flash := got["_flash"].(map[string]any)
	if len(flash["new"].([]any)) != 0 || flash["old"].([]any)[0] != "baz" {
		t.Errorf("flash = %v", flash)
	}

	// The next request sees baz; the one after does not.
	s2 := newStore(t, h)
	if v, _ := s2.Get("baz"); v != "boom" {
		t.Errorf("next request baz = %v", v)
	}
	_ = s2.Save(context.Background())
	s3 := newStore(t, h)
	if s3.Has("baz") || !s3.Has("foo") {
		t.Errorf("third request: %v", s3.All())
	}
}

func TestFlashing(t *testing.T) {
	// Source: SessionStoreTest::testDataFlashing, testDataFlashingNow, testDataMergeNewFlashes
	s := newStore(t, NewNullHandler())
	s.Flash("foo", "bar")
	s.Flash("bar", 0)
	s.Flash("baz", true)
	if !s.Has("foo") || s.GetOr("bar", nil) != 0 {
		t.Fatal("flash values")
	}
	s.AgeFlashData()
	if !s.Has("foo") {
		t.Error("foo should survive one ageing")
	}
	s.AgeFlashData()
	if s.Has("foo") || s.Exists("bar") {
		t.Error("foo should be gone after two")
	}

	s.Now("foo", "bar")
	if !s.Has("foo") {
		t.Fatal("now")
	}
	s.AgeFlashData()
	if s.Has("foo") {
		t.Error("now data must not survive ageing")
	}

	s.Flash("foo", "bar")
	s.Put("fu", "baz")
	s.Put("_flash.old", []any{"qu"})
	if slices.Contains(flashList(s, "_flash.new"), "fu") {
		t.Error("fu not flashed")
	}
	s.Keep("fu", "qu")
	if got := flashList(s, "_flash.new"); !slices.Equal(got, []string{"foo", "fu", "qu"}) {
		t.Errorf("new = %v", got)
	}
	if got := flashList(s, "_flash.old"); len(got) != 0 {
		t.Errorf("old = %v", got)
	}
	// Re-flashing a key removes it from the old list.
	s.Put("_flash.old", []any{"foo"})
	s.Flash("foo", "x")
	if slices.Contains(flashList(s, "_flash.old"), "foo") {
		t.Error("flash must remove from old")
	}
}

func TestReflash(t *testing.T) {
	// Source: SessionStoreTest::testReflash, testReflashWithNow
	s := newStore(t, NewNullHandler())
	s.Flash("foo", "bar")
	s.Put("_flash.old", []any{"foo"})
	s.Reflash()
	if !slices.Contains(flashList(s, "_flash.new"), "foo") || len(flashList(s, "_flash.old")) != 0 {
		t.Error("reflash")
	}
	s2 := newStore(t, NewNullHandler())
	s2.Now("foo", "bar")
	s2.Reflash()
	if !slices.Contains(flashList(s2, "_flash.new"), "foo") || len(flashList(s2, "_flash.old")) != 0 {
		t.Error("reflash with now")
	}
}

func TestOldInput(t *testing.T) {
	// Source: SessionStoreTest::testOldInputFlashing, testHasOldInputWithoutKey
	s := newStore(t, NewNullHandler())
	if s.HasOldInput("") {
		t.Error("no old input yet")
	}
	if _, ok := s.OldInput("foo"); ok {
		t.Error("OldInput without input")
	}
	s.FlashInput(map[string]any{"foo": "bar", "bar": 0, "name": nil, "user": map[string]any{"email": "a@b"}})
	if !s.HasOldInput("foo") || !s.HasOldInput("bar") || s.HasOldInput("name") || s.HasOldInput("boom") {
		t.Error("HasOldInput key")
	}
	if !s.HasOldInput("") {
		t.Error("HasOldInput without key")
	}
	if v, _ := s.OldInput("user.email"); v != "a@b" {
		t.Errorf("dotted old input = %v", v)
	}
	if all, ok := s.OldInput(""); !ok || len(all.(map[string]any)) != 4 {
		t.Error("all old input")
	}
	s.AgeFlashData()
	s.AgeFlashData()
	if s.HasOldInput("foo") {
		t.Error("old input should expire")
	}
}

func TestAccessors(t *testing.T) {
	// Source: SessionStoreTest::testOnly, testExcept, testReplace, testRemove, testClear,
	// testForget, testKeyPull, testKeyHas, testKeyHasAny, testKeyExists, testKeyMissing
	s := newStore(t, NewNullHandler())
	s.Flush()
	s.PutMany(map[string]any{"foo": "bar", "qu": "ux", "nil": nil, "n": map[string]any{"k": 1}})

	if got := s.Only("foo", "n.k"); got["foo"] != "bar" {
		t.Errorf("only = %v", got)
	}
	if got := s.Except("foo"); got["foo"] != nil || got["qu"] != "ux" {
		t.Errorf("except = %v", got)
	}
	if !s.Has("foo") || s.Has("nil") || s.Has("missing") || !s.HasAll("foo", "qu") || s.HasAll("foo", "nil") {
		t.Error("has")
	}
	if !s.HasAny("missing", "foo") || s.HasAny("nil", "missing") {
		t.Error("hasAny")
	}
	if !s.Exists("foo", "nil") || s.Exists("missing") || !s.Missing("missing") || s.Missing("nil") {
		t.Error("exists/missing")
	}
	s.Replace(map[string]any{"foo": "baz"})
	if s.GetOr("foo", nil) != "baz" || s.GetOr("missing", "d") != "d" || s.GetOr("nil", "d") != "d" {
		t.Error("replace/GetOr")
	}
	if v, ok := s.Pull("foo"); !ok || v != "baz" || s.Exists("foo") {
		t.Error("pull")
	}
	if s.Remove("qu") != "ux" || s.Exists("qu") {
		t.Error("remove")
	}
	s.Put("a", 1)
	s.Put("b", 2)
	s.Forget("a", "n.k")
	if s.Exists("a") || s.Exists("n.k") || !s.Exists("b") {
		t.Error("forget")
	}
	all := s.All()
	all["b"] = "changed"
	if s.GetOr("b", nil) != 2 {
		t.Error("All must return a copy")
	}
	s.Flush()
	if len(s.All()) != 0 {
		t.Error("flush")
	}
}

func TestNumbersPushRemember(t *testing.T) {
	// Source: SessionStoreTest::testIncrement, testDecrement, testKeyPush,
	// testRememberMethodCallsPutAndReturnsDefault, testRememberMethodReturnsPreviousValueIfItAlreadySets
	s := newStore(t, NewNullHandler())
	s.Put("foo", 5)
	if s.Increment("foo") != 6 || s.Increment("foo", 4) != 10 || s.Increment("new") != 1 {
		t.Error("increment")
	}
	if s.Decrement("foo") != 9 || s.Decrement("foo", 4) != 5 || s.Decrement("other") != -1 {
		t.Error("decrement")
	}
	s.Put("f32", float32(1.5))
	s.Put("i64", int64(2))
	s.Put("i32", int32(3))
	s.Put("num", json.Number("4"))
	s.Put("str", "x")
	for k, want := range map[string]float64{"f32": 2.5, "i64": 3, "i32": 4, "num": 5, "str": 1} {
		if got := s.Increment(k); got != want {
			t.Errorf("Increment(%s) = %v, want %v", k, got, want)
		}
	}

	s.Put("list", []any{"a"})
	s.Push("list", "b")
	s.Push("fresh", 1)
	if l := s.GetOr("list", nil).([]any); len(l) != 2 || l[1] != "b" {
		t.Errorf("push = %v", l)
	}
	if l := s.GetOr("fresh", nil).([]any); len(l) != 1 {
		t.Error("push fresh")
	}

	calls := 0
	fn := func() any { calls++; return "v" }
	first := s.Remember("r", fn)
	second := s.Remember("r", fn)
	if first != "v" || second != "v" || calls != 1 {
		t.Errorf("remember calls = %d", calls)
	}
}

func TestTokenAndPreviousURL(t *testing.T) {
	// Source: SessionStoreTest::testToken, testRegenerateToken, testSetPreviousUrl, testPasswordConfirmed
	ctx, _ := clockCtx(time.Unix(1_700_000_000, 0))
	s := NewStore("n", NewNullHandler(), validID)
	_ = s.Start(ctx)
	tok := s.Token()
	if tok != s.GetOr("_token", nil) {
		t.Error("token")
	}
	s.RegenerateToken()
	if s.Token() == tok || len(s.Token()) != IDLength {
		t.Error("regenerate token")
	}
	if s.PreviousURL() != "" {
		t.Error("no previous url")
	}
	s.SetPreviousURL("https://example.com/foo/bar")
	if s.PreviousURL() != "https://example.com/foo/bar" || s.GetOr("_previous.url", nil) == nil {
		t.Error("previous url")
	}
	s.SetPreviousRoute("home")
	if s.PreviousRoute() != "home" {
		t.Error("previous route")
	}
	s.PasswordConfirmed()
	if v, _ := s.Get("auth.password_confirmed_at"); v != int64(1_700_000_000) {
		t.Errorf("password confirmed = %v", v)
	}
	// A loaded token is kept.
	h := NewMemoryHandler(10)
	_ = h.Write(context.Background(), validID, []byte(`{"_token":"kept"}`))
	if newStore(t, h).Token() != "kept" {
		t.Error("existing token must be kept")
	}
}

func TestStringListShapes(t *testing.T) {
	s := newStore(t, NewNullHandler())
	s.Put("a", []string{"x", "y"})
	s.Put("m", map[string]any{"1": "b", "0": "a"})
	s.Put("mixed", []any{"x", 1})
	if !slices.Equal(s.stringList("a"), []string{"x", "y"}) || !slices.Equal(s.stringList("m"), []string{"a", "b"}) || !slices.Equal(s.stringList("mixed"), []string{"x"}) {
		t.Error("stringList")
	}
}

func TestEncryptedStore(t *testing.T) {
	// Source: EncryptedSessionStoreTest::testSessionIsProperlyEncrypted
	enc := crypt.MustNew([]byte(strings.Repeat("k", 32)), "")
	h := NewMemoryHandler(10)
	s := NewEncryptedStore("n", h, enc, validID)
	_ = s.Start(context.Background())
	s.Put("foo", "bar")
	if err := s.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, _ := h.Read(context.Background(), validID)
	if strings.Contains(string(raw), "bar") || !crypt.AppearsEncrypted(string(raw)) {
		t.Fatalf("stored plaintext: %s", raw)
	}
	s2 := NewEncryptedStore("n", h, enc, validID)
	_ = s2.Start(context.Background())
	if s2.GetOr("foo", nil) != "bar" {
		t.Error("decrypt round trip")
	}
	// A payload that does not decrypt is an empty session.
	_ = h.Write(context.Background(), validID, []byte("garbage"))
	s3 := NewEncryptedStore("n", h, enc, validID)
	_ = s3.Start(context.Background())
	if s3.Exists("foo") {
		t.Error("undecryptable payload must be empty")
	}
}

func TestFileHandler(t *testing.T) {
	// Source: FileSessionHandlerTest
	dir := filepath.Join(t.TempDir(), "sessions")
	now := time.Now().Truncate(time.Second)
	ctx, clock := clockCtx(now)
	h := NewFileHandler(dir, 2)
	if h.Dir() != dir {
		t.Error("dir")
	}

	if b, err := h.Read(ctx, validID); err != nil || b != nil {
		t.Fatal("missing file must read empty")
	}
	if err := h.Write(ctx, validID, []byte("data")); err != nil {
		t.Fatal(err)
	}
	if b, _ := h.Read(ctx, validID); string(b) != "data" {
		t.Errorf("read = %q", b)
	}
	clock.Travel(119 * time.Second)
	if b, _ := h.Read(ctx, validID); string(b) != "data" {
		t.Error("should be valid within lifetime")
	}
	clock.Travel(2 * time.Second)
	if b, _ := h.Read(ctx, validID); b != nil {
		t.Error("expired session must read empty")
	}

	// Unsafe IDs never touch the file system.
	if err := h.Write(ctx, "../escape", []byte("x")); !errors.Is(err, ErrInvalidID) {
		t.Errorf("unsafe write: %v", err)
	}
	if b, _ := h.Read(ctx, "../escape"); b != nil {
		t.Error("unsafe read")
	}
	if err := h.Destroy(ctx, "../escape"); err != nil {
		t.Error("unsafe destroy")
	}

	if err := h.Destroy(ctx, validID); err != nil {
		t.Fatal(err)
	}
	if err := h.Destroy(ctx, validID); err != nil {
		t.Error("destroying a missing file is not an error")
	}

	// GC: old files go, fresh files and dot files stay.
	_ = h.Write(ctx, "old1", []byte("x"))
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*"), 0o644)
	_ = os.Chtimes(filepath.Join(dir, ".gitignore"), clock.Now().Add(-time.Hour), clock.Now().Add(-time.Hour))
	clock.Travel(10 * time.Minute)
	_ = h.Write(ctx, "fresh", []byte("x"))
	n, err := h.GC(ctx, 5*time.Minute)
	if err != nil || n != 1 {
		t.Errorf("gc = %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); err != nil {
		t.Error("dot files must survive GC")
	}
	if b, _ := h.Read(ctx, "fresh"); string(b) != "x" {
		t.Error("fresh file must survive GC")
	}
	if n, err := NewFileHandler(filepath.Join(dir, "nope"), 1).GC(ctx, time.Minute); n != 0 || err != nil {
		t.Error("GC on a missing dir")
	}
}

func TestMemoryHandler(t *testing.T) {
	// Source: ArraySessionHandlerTest
	ctx, clock := clockCtx(time.Unix(1_000_000, 0))
	h := NewMemoryHandler(10)
	if b, _ := h.Read(ctx, "foo"); b != nil {
		t.Error("missing")
	}
	data := []byte("bar")
	_ = h.Write(ctx, "foo", data)
	data[0] = 'X'
	if b, _ := h.Read(ctx, "foo"); string(b) != "bar" {
		t.Error("write must copy")
	}
	clock.Travel(10*time.Minute + time.Second)
	if b, _ := h.Read(ctx, "foo"); b != nil {
		t.Error("expired")
	}
	_ = h.Write(ctx, "bar", []byte("x"))
	clock.Travel(5 * time.Minute)
	_ = h.Write(ctx, "baz", []byte("x"))
	if n, _ := h.GC(ctx, 2*time.Minute); n != 2 || h.Len() != 1 {
		t.Errorf("gc = %d, len %d", n, h.Len())
	}
	_ = h.Destroy(ctx, "baz")
	if h.Len() != 0 {
		t.Error("destroy")
	}
}

func TestNullHandler(t *testing.T) {
	h := NewNullHandler()
	ctx := context.Background()
	b, err := h.Read(ctx, "x")
	n, gcErr := h.GC(ctx, time.Minute)
	if b != nil || err != nil || h.Write(ctx, "x", nil) != nil || h.Destroy(ctx, "x") != nil || n != 0 || gcErr != nil {
		t.Error("null handler")
	}
}

func TestCookieHandler(t *testing.T) {
	ctx, clock := clockCtx(time.Unix(1_000_000, 0))
	tmpl := NewCookieHandler(120, false)
	if b, _ := tmpl.Read(ctx, validID); b != nil {
		t.Error("template without reader reads nothing")
	}

	w := tmpl.ForRequest(func(string) (string, bool) { return "", false })
	if err := w.Write(ctx, validID, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	q := w.Queued()
	if len(q) != 1 || q[0].Name != validID || q[0].Minutes != 120 {
		t.Fatalf("queued = %+v", q)
	}
	var p map[string]any
	_ = json.Unmarshal([]byte(q[0].Value), &p)
	if p["data"] != `{"a":1}` || p["expires"] != float64(1_000_000+120*60) {
		t.Errorf("cookie payload = %v", p)
	}

	jar := map[string]string{validID: q[0].Value, "bad": "not json"}
	r := tmpl.ForRequest(func(n string) (string, bool) { v, ok := jar[n]; return v, ok })
	if b, _ := r.Read(ctx, validID); string(b) != `{"a":1}` {
		t.Errorf("read = %q", b)
	}
	if b, _ := r.Read(ctx, "bad"); b != nil {
		t.Error("bad payload")
	}
	clock.Travel(121 * time.Minute)
	if b, _ := r.Read(ctx, validID); b != nil {
		t.Error("expired cookie payload")
	}

	_ = r.Destroy(ctx, validID)
	if q := r.Queued(); len(q) != 1 || q[0].Minutes != -1 {
		t.Errorf("destroy queued = %+v", q)
	}
	if n, _ := r.GC(ctx, time.Minute); n != 0 {
		t.Error("gc")
	}

	onClose := NewCookieHandler(120, true).ForRequest(nil)
	_ = onClose.Write(ctx, validID, nil)
	if onClose.Queued()[0].Minutes != 0 {
		t.Error("expire on close must queue a session cookie")
	}

	// A full store round trip through the cookie.
	st := NewStore("n", w, validID)
	_ = st.Start(ctx)
	st.Put("user", "taylor")
	_ = st.Save(ctx)
	last := w.Queued()[len(w.Queued())-1]
	rr := tmpl.ForRequest(func(n string) (string, bool) { return last.Value, n == last.Name })
	st2 := NewStore("n", rr, validID)
	_ = st2.Start(ctx)
	if st2.GetOr("user", nil) != "taylor" {
		t.Error("cookie store round trip")
	}
}

func TestConfigFromRepository(t *testing.T) {
	c := ConfigFromRepository(config.New(map[string]any{}))
	if c != DefaultConfig() {
		t.Errorf("defaults: %+v", c)
	}
	r := config.New(map[string]any{
		"app": map[string]any{"name": "My App"},
		"session": map[string]any{
			"driver": "array", "lifetime": 30, "expire_on_close": true, "encrypt": true,
			"files": "/tmp/s", "path": "/p", "domain": "example.com", "secure": true,
			"http_only": false, "same_site": "strict", "partitioned": true,
			"lottery": []any{1, 50}, "table": "t", "store": "s", "connection": "c",
		},
	})
	c = ConfigFromRepository(r)
	want := Config{
		Driver: "array", Lifetime: 30, ExpireOnClose: true, Encrypt: true, Files: "/tmp/s",
		Connection: "c", Table: "t", Store: "s", Lottery: [2]int{1, 50}, Cookie: "my_app_session",
		Path: "/p", Domain: "example.com", Secure: true, HTTPOnly: false, SameSite: "strict", Partitioned: true,
	}
	if c != want {
		t.Errorf("got  %+v\nwant %+v", c, want)
	}
	c = ConfigFromRepository(config.New(map[string]any{"session": map[string]any{"cookie": "explicit", "lifetime": 15.0}}))
	if c.Cookie != "explicit" || c.Lifetime != 15 {
		t.Errorf("explicit: %+v", c)
	}
}

func TestManager(t *testing.T) {
	// Source: SessionManagerTest (driver resolution)
	cfg := DefaultConfig()
	cfg.Files = t.TempDir()
	m := NewManager(cfg, nil)
	if m.Config() != cfg || m.UsingCookieSessions() {
		t.Error("config")
	}
	h, err := m.Handler()
	if _, ok := h.(*FileHandler); err != nil || !ok {
		t.Fatalf("file driver: %T %v", h, err)
	}
	if again, _ := m.Handler(); again != h {
		t.Error("handlers must be cached")
	}
	for name, want := range map[string]any{"array": &MemoryHandler{}, "null": NullHandler{}, "cookie": &CookieHandler{}} {
		got, err := m.Handler(name)
		if err != nil || got == nil || typeName(got) != typeName(want) {
			t.Errorf("%s: %T %v", name, got, err)
		}
	}
	if _, err := m.Handler("database"); !errors.Is(err, manager.ErrDriverNotSupported) {
		t.Errorf("database: %v", err)
	}
	m.Extend("custom", func(c Config) (Handler, error) { return NewMemoryHandler(c.Lifetime), nil })
	if h, err := m.Handler("custom"); err != nil || h == nil {
		t.Error("custom driver")
	}

	st, err := m.NewStore("")
	if err != nil || st.Name() != "golara_session" || st.enc != nil {
		t.Fatalf("store: %v", err)
	}

	noFiles := NewManager(DefaultConfig(), nil)
	if _, err := noFiles.NewStore(""); err == nil {
		t.Error("file driver without a directory must fail")
	}

	enc := cfg
	enc.Encrypt = true
	if _, err := NewManager(enc, nil).NewStore(""); err == nil {
		t.Error("encrypt without encrypter")
	}
	e := crypt.MustNew([]byte(strings.Repeat("k", 32)), "")
	if st, err := NewManager(enc, e).NewStore(""); err != nil || st.enc != e {
		t.Error("encrypted store")
	}

	ck := cfg
	ck.Driver = "COOKIE"
	if !NewManager(ck, nil).UsingCookieSessions() {
		t.Error("UsingCookieSessions")
	}
}

func typeName(v any) string {
	switch v.(type) {
	case *MemoryHandler:
		return "memory"
	case NullHandler:
		return "null"
	case *CookieHandler:
		return "cookie"
	}
	return "?"
}

func TestMaybeGC(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Driver = "array"
	cfg.Lifetime = 1
	m := NewManager(cfg, nil)
	h, _ := m.Handler()
	ctx, clock := clockCtx(time.Unix(1_000_000, 0))
	_ = h.Write(ctx, "old", nil)
	clock.Travel(2 * time.Minute)

	support.AlwaysLose(t)
	if ran, _ := m.MaybeGC(ctx); ran || h.(*MemoryHandler).Len() != 1 {
		t.Error("losing lottery must not GC")
	}
	support.AlwaysWin(t)
	if ran, err := m.MaybeGC(ctx); !ran || err != nil || h.(*MemoryHandler).Len() != 0 {
		t.Errorf("winning lottery must GC: %v", err)
	}

	bad := cfg
	bad.Lottery = [2]int{1, 0}
	if ran, _ := NewManager(bad, nil).MaybeGC(ctx); ran {
		t.Error("invalid odds must not GC")
	}
	nf := DefaultConfig()
	if _, err := NewManager(nf, nil).MaybeGC(ctx); err == nil {
		t.Error("handler error must surface")
	}
}

func BenchmarkStoreStartSave(b *testing.B) {
	b.ReportAllocs()
	h := NewMemoryHandler(120)
	ctx := context.Background()
	_ = h.Write(ctx, validID, []byte(`{"_token":"abcdefghijabcdefghijabcdefghijabcdefghij","user_id":42,"_flash":{"old":[],"new":[]}}`))
	for b.Loop() {
		s := NewStore("n", h, validID)
		_ = s.Start(ctx)
		s.Put("hits", 1)
		_ = s.Save(ctx)
	}
}
