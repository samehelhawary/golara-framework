package dynamodb

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/session/cachesession"
	supportstr "github.com/samehelhawary/golara-framework/support/str"
)

// Source: CacheDynamoDbStoreTest; the value encoding of DynamoDbStore::type.
func TestEncode(t *testing.T) {
	for _, c := range []struct {
		in   string
		kind string
	}{
		{"1", "N"}, {"-12", "N"}, {"0", "N"}, {"007", "S"}, {"-0", "S"}, {"1.5", "S"}, {"", "S"},
		{"abc", "S"}, {"\xff\xfe", "B"}, {strings.Repeat("9", 39), "S"}, {"-", "S"},
	} {
		v := encode([]byte(c.in))
		var kind string
		switch v.(type) {
		case *types.AttributeValueMemberN:
			kind = "N"
		case *types.AttributeValueMemberS:
			kind = "S"
		case *types.AttributeValueMemberB:
			kind = "B"
		}
		if kind != c.kind {
			t.Errorf("encode(%q) = %s, want %s", c.in, kind, c.kind)
		}
		if got, ok := decode(v); !ok || string(got) != c.in {
			t.Errorf("decode(encode(%q)) = %q", c.in, got)
		}
	}
	if _, ok := decode(&types.AttributeValueMemberBOOL{}); ok {
		t.Error("decoded a bool")
	}
}

func TestPHPString(t *testing.T) {
	if got := string(phpString("owner")); got != `s:5:"owner";` {
		t.Errorf("phpString = %s", got)
	}
	for in, want := range map[string]string{`s:5:"owner";`: "owner", "raw": "raw", `s:9:"owner";`: `s:9:"owner";`, `s:x"a";`: `s:x"a";`} {
		if got := unPHPString([]byte(in)); got != want {
			t.Errorf("unPHPString(%s) = %s", in, got)
		}
	}
}

func TestStoreOptions(t *testing.T) {
	o := storeOptions("app_", map[string]any{"table": "t", "attributes": map[string]any{"key": "k", "value": "v", "expiration": "e"}})
	if o.Table != "t" || o.KeyAttribute != "k" || o.ValueAttribute != "v" || o.ExpirationAttribute != "e" || o.Prefix != "app_" {
		t.Errorf("options = %+v", o)
	}
	if o := storeOptions("app_", map[string]any{"prefix": ""}); o.Prefix != "" {
		t.Errorf("explicit empty prefix = %q", o.Prefix)
	}
	st := NewStore(nil, StoreOptions{})
	if st.Table() != "cache" || st.Prefix() != "" || st.key != "key" || st.value != "value" || st.expires != "expires_at" {
		t.Errorf("defaults = %+v", st)
	}
	if !errors.Is(st.Flush(context.Background()), ErrFlushUnsupported) {
		t.Error("flush")
	}
}

// clock is a fake clock the tests move.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) travel(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// client returns a DynamoDB Local client, or skips.
func client(t *testing.T) *ddb.Client {
	t.Helper()
	ep := os.Getenv("GOLARA_DYNAMODB_ENDPOINT")
	if ep == "" {
		t.Skip("set GOLARA_DYNAMODB_ENDPOINT (docker compose up -d dynamodb)")
	}
	c, err := NewClient(context.Background(), map[string]any{"key": "x", "secret": "y", "region": "us-east-1", "endpoint": ep})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func tableName(t *testing.T, c *ddb.Client) string {
	name := "golara_" + strings.ToLower(supportstr.Random(10))
	t.Cleanup(func() { _, _ = c.DeleteTable(context.Background(), &ddb.DeleteTableInput{TableName: aws.String(name)}) })
	return name
}

func newStore(t *testing.T) (*Store, *clock) {
	c := client(t)
	table := tableName(t, c)
	if err := CreateCacheTable(context.Background(), c, table, "", ""); err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Now()}
	return NewStore(c, StoreOptions{Table: table, Prefix: "p:", Now: clk.now}), clk
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Source: DynamoDbStoreTest::testItemsCanBeStoredAndRetrieved, testItemsCanBeAtomicallyAdded,
// testItemsCanBeIncrementedAndDecremented; CacheDynamoDbStoreTest::testTouchMethodCorrectlyCallsDynamoDb,
// testManyMethodPreservesNumericKeys.
func TestStore(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()

	check(t, st.Put(ctx, "name", []byte("Taylor"), 10*time.Second))
	if v, ok, err := st.Get(ctx, "name"); err != nil || !ok || string(v) != "Taylor" {
		t.Fatalf("get = %q %v %v", v, ok, err)
	}
	if _, ok, _ := st.Get(ctx, "missing"); ok {
		t.Error("missing key found")
	}
	check(t, st.Put(ctx, "bin", []byte("a\xffb"), time.Minute))
	if v, _, _ := st.Get(ctx, "bin"); string(v) != "a\xffb" {
		t.Errorf("binary = %q", v)
	}

	// Many: numeric keys, missing keys, more than a BatchGetItem request.
	values := map[string][]byte{}
	keys := []string{"1", "2", "missing", "1"}
	for i := range 130 {
		k := "k" + strconv.Itoa(i)
		values[k] = []byte(strconv.Itoa(i))
		keys = append(keys, k)
	}
	values["1"], values["2"] = []byte("one"), []byte("2")
	check(t, st.PutMany(ctx, values, time.Minute))
	check(t, st.PutMany(ctx, nil, time.Minute))
	got, err := st.Many(ctx, keys)
	check(t, err)
	if len(got) != 132 || string(got["1"]) != "one" || string(got["2"]) != "2" || string(got["k129"]) != "129" {
		t.Errorf("many = %d values, 1=%q 2=%q", len(got), got["1"], got["2"])
	}

	// Add only stores missing or expired keys.
	if ok, err := st.Add(ctx, "name", []byte("Abigail"), 10*time.Second); err != nil || ok {
		t.Errorf("add existing = %v %v", ok, err)
	}
	if ok, err := st.Add(ctx, "new", []byte("v"), time.Second); err != nil || !ok {
		t.Errorf("add missing = %v %v", ok, err)
	}

	// Increment and decrement, a missing key starting at 0.
	check(t, st.Put(ctx, "counter", []byte("1"), 10*time.Second))
	if n, err := st.Increment(ctx, "counter", 1); err != nil || n != 2 {
		t.Errorf("increment = %d %v", n, err)
	}
	if n, err := st.Decrement(ctx, "counter", 3); err != nil || n != -1 {
		t.Errorf("decrement = %d %v", n, err)
	}
	if n, err := st.Increment(ctx, "fresh", 5); err != nil || n != 5 {
		t.Errorf("increment missing = %d %v", n, err)
	}
	// A PHP-serialized or string integer is rewritten; text is not a number.
	check(t, st.Put(ctx, "php", []byte("i:4;"), 0))
	if n, err := st.Increment(ctx, "php", 1); err != nil || n != 5 {
		t.Errorf("increment i:4; = %d %v", n, err)
	}
	check(t, st.Put(ctx, "text", []byte("abc"), 0))
	if _, err := st.Increment(ctx, "text", 1); !errors.Is(err, cache.ErrNotInteger) {
		t.Errorf("increment text = %v", err)
	}

	// Touch extends a live key only.
	if ok, err := st.Touch(ctx, "nope", time.Minute); err != nil || ok {
		t.Errorf("touch missing = %v %v", ok, err)
	}
	if ok, err := st.Touch(ctx, "new", time.Hour); err != nil || !ok {
		t.Errorf("touch = %v %v", ok, err)
	}
	check(t, st.Forever(ctx, "forever", []byte("v")))

	// Expiry, by the store's clock.
	clk.travel(time.Minute + time.Second)
	if _, ok, _ := st.Get(ctx, "name"); ok {
		t.Error("expired key found")
	}
	got, err = st.Many(ctx, []string{"k1", "new", "forever"})
	check(t, err)
	if len(got) != 2 || got["k1"] != nil {
		t.Errorf("many after expiry = %q", got)
	}
	if ok, _ := st.Touch(ctx, "name", time.Minute); ok {
		t.Error("touch restored an expired key")
	}
	if ok, err := st.Add(ctx, "name", []byte("again"), time.Minute); err != nil || !ok {
		t.Errorf("add over expired = %v %v", ok, err)
	}
	if n, err := st.Increment(ctx, "counter", 1); err != nil || n != 1 {
		t.Errorf("increment after expiry = %d %v", n, err)
	}

	// Forget reports whether a live value was there.
	if ok, err := st.Forget(ctx, "forever"); err != nil || !ok {
		t.Errorf("forget = %v %v", ok, err)
	}
	if ok, _ := st.Forget(ctx, "forever"); ok {
		t.Error("forgot twice")
	}
}

// Source: DynamoDbStoreTest::testLocksCanBeAcquired.
func TestLocks(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	a := st.Lock("lock", 10*time.Second)
	if ok, err := a.Get(ctx); err != nil || !ok {
		t.Fatalf("acquire = %v %v", ok, err)
	}
	b := st.Lock("lock", 10*time.Second)
	if ok, _ := b.Get(ctx); ok {
		t.Error("second owner acquired the lock")
	}
	if ok, _ := a.IsOwnedByCurrentProcess(ctx); !ok {
		t.Error("owner")
	}
	// The owner is stored PHP-serialized, as DynamoDbLock does.
	raw, _, _ := st.Get(ctx, "lock")
	if string(raw) != string(phpString(a.Owner())) {
		t.Errorf("stored owner = %s", raw)
	}
	if ok, _ := b.Release(ctx); ok {
		t.Error("another owner released the lock")
	}
	if ok, err := a.Refresh(ctx, time.Minute); err != nil || !ok {
		t.Errorf("refresh = %v %v", ok, err)
	}
	if ok, _ := b.Refresh(ctx); ok {
		t.Error("another owner refreshed the lock")
	}
	restored := st.RestoreLock("lock", a.Owner())
	if ok, err := restored.Release(ctx); err != nil || !ok {
		t.Errorf("restored release = %v %v", ok, err)
	}
	if ok, _ := b.Get(ctx); !ok {
		t.Error("lock not free after release")
	}
	check(t, b.ForceRelease(ctx))
	if locked, _ := b.IsLocked(ctx); locked {
		t.Error("locked after force release")
	}
	// A lock without a ttl is held for a day; an expired one is free.
	forever := st.Lock("day", 0)
	if ok, _ := forever.Get(ctx); !ok {
		t.Fatal("acquire without ttl")
	}
	if ok, _ := forever.Refresh(ctx); !ok {
		t.Error("refresh without ttl")
	}
	clk.travel(defaultLockTTL + time.Second)
	if ok, _ := st.Lock("day", time.Second).Get(ctx); !ok {
		t.Error("expired lock not free")
	}
}

// Source: CacheManagerTest (createDynamodbDriver), SessionManager's dynamodb
// driver over CacheBasedSessionHandler.
func TestRegisterCacheAndSessions(t *testing.T) {
	c := client(t)
	table := tableName(t, c)
	ctx := context.Background()
	check(t, CreateCacheTable(ctx, c, table, "id", "ttl"))
	m := cache.NewManager(cache.Config{Default: "dynamodb", Prefix: "app_", Stores: map[string]map[string]any{
		"dynamodb": {"driver": "dynamodb", "key": "x", "secret": "y", "region": "us-east-1", "endpoint": os.Getenv("GOLARA_DYNAMODB_ENDPOINT"),
			"table": table, "attributes": map[string]any{"key": "id", "expiration": "ttl"}},
	}}, nil, nil)
	RegisterCache(m)
	ls, err := m.Store()
	check(t, err)
	st := ls.(*Store)
	if st.Prefix() != "app_" || st.key != "id" || st.expires != "ttl" {
		t.Errorf("store = %+v", st)
	}
	repo, err := m.Repository()
	check(t, err)
	check(t, repo.Put(ctx, "greeting", []byte("hello"), time.Minute))
	if v, ok, err := repo.Get(ctx, "greeting"); err != nil || !ok || string(v) != "hello" {
		t.Errorf("repository get = %q %v %v", v, ok, err)
	}
	out, err := c.GetItem(ctx, &ddb.GetItemInput{TableName: aws.String(table), Key: map[string]types.AttributeValue{"id": s("app_greeting")}})
	if err != nil || out.Item == nil {
		t.Fatalf("raw item = %v", err)
	}

	h := cachesession.New(st, 120)
	check(t, h.Write(ctx, "sess", []byte(`{"a":1}`)))
	if v, err := h.Read(ctx, "sess"); err != nil || string(v) != `{"a":1}` {
		t.Errorf("session read = %q %v", v, err)
	}
	check(t, h.Destroy(ctx, "sess"))
	if ok, _ := h.Exists(ctx, "sess"); ok {
		t.Error("session kept")
	}
}

func TestRegisterCacheError(t *testing.T) {
	t.Setenv("AWS_CONFIG_FILE", t.TempDir()+"/missing-dir/x")
	t.Setenv("AWS_PROFILE", "golara-missing-profile")
	m := cache.NewManager(cache.Config{Stores: map[string]map[string]any{"d": {"driver": "dynamodb"}}}, nil, nil)
	RegisterCache(m)
	if _, err := m.Store("d"); err == nil || !strings.Contains(err.Error(), "store [d]") {
		t.Errorf("error = %v", err)
	}
}
