# Add a custom cache store driver

Use this when none of the [built-in stores](../deeper/cache.md#configuration) keeps data where or how you need it. A store is a Go type that implements `cache.Store`; registering it under a driver name lets the configuration use it like any other store. The example keeps values in files, encrypted with the application key, for cached data such as third-party access tokens that should not sit on disk in plain text.

## The store

`cache.Store` has eleven methods: `Get`, `Many`, `Put`, `PutMany`, `Add`, `Forget`, `Increment`, `Decrement`, `Forever`, `Touch` and `Flush`. They take and return raw bytes; the repository above the store encodes values as JSON. The scheduler and the queue also need locks, so a store returned to the manager is a `cache.LockStore`: a `Store` with `Lock` and `RestoreLock`.

This store embeds the framework's file store, which provides the methods that do not touch values (`Forget`, `Increment`, `Decrement`, `Touch`, `Flush`) and the locks, and replaces the six that read or write a value:

```go group=store
// EncryptedFile is a file store whose values are encrypted with the
// application key. Counters stay plain integers.
type EncryptedFile struct {
	*cache.File
	enc *crypt.Encrypter
}

var _ cache.LockStore = (*EncryptedFile)(nil)

func NewEncryptedFile(opts cache.FileOptions, enc *crypt.Encrypter) *EncryptedFile {
	return &EncryptedFile{File: cache.NewFile(opts), enc: enc}
}

func (s *EncryptedFile) seal(value []byte) ([]byte, error) {
	sealed, err := s.enc.Encrypt(value)
	return []byte(sealed), err
}

func (s *EncryptedFile) open(stored []byte) ([]byte, error) {
	if _, err := strconv.ParseInt(string(stored), 10, 64); err == nil {
		return stored, nil // a counter written by Increment
	}
	return s.enc.Decrypt(string(stored))
}

func (s *EncryptedFile) Get(ctx context.Context, key string) ([]byte, bool, error) {
	stored, ok, err := s.File.Get(ctx, key)
	if !ok || err != nil {
		return nil, false, err
	}
	value, err := s.open(stored)
	return value, err == nil, err
}

func (s *EncryptedFile) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	found, err := s.File.Many(ctx, keys)
	if err != nil {
		return nil, err
	}
	for k, stored := range found {
		if found[k], err = s.open(stored); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func (s *EncryptedFile) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	sealed, err := s.seal(value)
	if err != nil {
		return err
	}
	return s.File.Put(ctx, key, sealed, ttl)
}

func (s *EncryptedFile) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	for k, v := range values {
		if err := s.Put(ctx, k, v, ttl); err != nil {
			return err
		}
	}
	return nil
}

func (s *EncryptedFile) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	sealed, err := s.seal(value)
	if err != nil {
		return false, err
	}
	return s.File.Add(ctx, key, sealed, ttl)
}

func (s *EncryptedFile) Forever(ctx context.Context, key string, value []byte) error {
	return s.Put(ctx, key, value, 0)
}
```

`Increment` writes the number in plain text, so `open` passes integers through; an encrypted payload is never one. A store written from scratch implements the locks itself: implement `cache.LockDriver` (acquire, release, current owner, refresh) and return `cache.NewLock(driver, name, ttl, owner)` from `Lock`. A store without a way to lock can return `cache.NoLock`, which is always acquired, so `WithoutOverlapping` and unique jobs would not protect anything on it.

Tags are optional. A store gets them by implementing `cache.TagStore`; on any other store `Tags` returns `cache.ErrTagsNotSupported`, as it does on the file store.

## Registering the driver

Register the driver in a provider's `Boot`, in `app/providers/app_service_provider.go`. The factory receives the manager, the store's name and its configuration:

```go group=store
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	enc, err := app.Encrypter()
	if err != nil {
		return err
	}
	app.Cache().Extend("encrypted-file", func(m *cache.Manager, name string, cfg map[string]any) (cache.LockStore, error) {
		path, _ := cfg["path"].(string)
		if path == "" {
			path = app.StoragePath("framework/cache/" + name)
		}
		return NewEncryptedFile(cache.FileOptions{Path: path}, enc), nil
	})
	return nil
}
```

The manager builds a store without holding its lock, so a factory may call `m.Store` for another store of the configuration, for example to wrap it:

```go group=store
// Counting wraps another store; it would count the reads in Get and Many.
type Counting struct{ cache.LockStore }

func registerCounting(app *foundation.App) {
	app.Cache().Extend("counting", func(m *cache.Manager, name string, cfg map[string]any) (cache.LockStore, error) {
		inner, err := m.Store(cfg["store"].(string)) // "redis", say
		if err != nil {
			return nil, err
		}
		return &Counting{LockStore: inner}, nil
	})
}
```

It must not ask for its own name, which would build the same store again without end. A wrapper that embeds `cache.LockStore` gets only that interface's methods: if the store inside has tags, implement `TagSet` too and pass the call on, or `Tags` fails with `cache.ErrTagsNotSupported`.

Then name a store with that driver in `config/config.go`:

```go group=store
func Configure(r *config.Repository) error {
	return r.Set("cache.stores.secure", map[string]any{"driver": "encrypted-file"})
}
```

The application uses it like any other store: `app.Cache().Repository("secure")`, `go run ./cmd/app cache:clear secure`, or `CACHE_STORE=secure` to make it the default.

## Testing it

The cache package has no exported contract tests to run against a store of your own, so the test goes through the repository the way the application does. It points the store at a temporary directory, then checks a round trip, what is on disk, counters, tags, locks and expiry with the fake clock:

```go group=store
func TestSecureCacheStore(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.Config("cache.stores.secure.path", t.TempDir()))
	ctx := app.Context()
	repo, err := app.Cache().Repository("secure")
	if err != nil {
		t.Fatal(err)
	}

	if err := cache.Put(ctx, repo, "token", "s3cret-token", time.Minute); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := cache.Get[string](ctx, repo, "token"); err != nil || !ok || got != "s3cret-token" {
		t.Fatalf("Get = %q, %v, %v", got, ok, err)
	}
	store, _ := app.Cache().Store("secure")
	raw, err := os.ReadFile(store.(*EncryptedFile).Path("token"))
	if err != nil || strings.Contains(string(raw), "s3cret") {
		t.Errorf("the file holds %q (%v)", raw, err)
	}

	if n, err := repo.Increment(ctx, "hits", 2); err != nil || n != 2 {
		t.Errorf("Increment = %d, %v", n, err)
	}
	if _, err := repo.Tags("users"); !errors.Is(err, cache.ErrTagsNotSupported) {
		t.Errorf("Tags: %v", err)
	}
	first, _ := repo.Lock("report", time.Minute)
	second, _ := repo.Lock("report", time.Minute)
	if ok, _ := first.Get(ctx); !ok {
		t.Error("the first lock was not acquired")
	}
	if ok, _ := second.Get(ctx); ok {
		t.Error("the second lock was acquired while the first held it")
	}

	app.Travel(2 * time.Minute)
	if _, ok, _ := cache.Get[string](ctx, repo, "token"); ok {
		t.Error("the value outlived its ttl")
	}
}
```

## Related

- [Cache](../deeper/cache.md): stores, tags and locks from the application's side.
- [Encryption](../security/encryption.md): the application key and the encrypter.
- [Service container](../deeper/container.md#providers): providers and when `Boot` runs.

<!-- go:prelude
type AppServiceProvider struct{}

var bootstrap struct{ App func() *foundation.Builder }
-->
