package foundation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/migrate"
)

// cacheCommands are cache:clear, cache:forget, make:cache-table and
// cache:prune-stale-tags.
func cacheCommands(a *App) []console.Command {
	return []console.Command{
		&cacheClearCommand{app: a},
		&cacheForgetCommand{app: a},
		&makeCacheTableCommand{app: a},
		&cachePruneStaleTagsCommand{app: a},
	}
}

// prohibitCacheClear is set by ProhibitCacheClear.
var prohibitCacheClear atomic.Bool

// ProhibitCacheClear prohibits (or allows again, with false) cache:clear:
// the source framework's ClearCommand::prohibit. It is process-wide.
func ProhibitCacheClear(prohibit ...bool) {
	prohibitCacheClear.Store(len(prohibit) == 0 || prohibit[0])
}

// The named events cache:clear dispatches around a flush, with a
// CacheClearPayload, as the source framework's "cache:clearing" and
// "cache:cleared".
const (
	EventCacheClearing = "cache:clearing"
	EventCacheCleared  = "cache:cleared"
)

// CacheClearPayload is the payload of the cache:clearing and
// cache:cleared events: the store argument ("" for the default) and the
// tags.
type CacheClearPayload struct {
	Store string
	Tags  []string
}

// cacheClearCommand is the source framework's cache:clear.
type cacheClearCommand struct{ app *App }

func (*cacheClearCommand) Signature() string {
	return `cache:clear
		{store? : The name of the store you would like to clear}
		{--tags= : The cache tags you would like to clear}
		{--locks : Only clear cache locks}`
}

func (*cacheClearCommand) Description() string { return "Flush the application cache" }

func cacheTags(io *console.IO) []string {
	var tags []string
	for _, t := range strings.Split(io.Option("tags"), ",") {
		if t != "" {
			tags = append(tags, t)
		}
	}
	return tags
}

func (c *cacheClearCommand) Handle(ctx context.Context, io *console.IO) error {
	if prohibitCacheClear.Load() {
		io.Components().Warn("This command is prohibited from running in this environment.")
		return console.Exit(1)
	}
	store, tags := io.Argument("store"), cacheTags(io)
	repo, err := c.app.cache.Repository(store)
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	if io.OptionBool("locks") {
		return clearLocks(ctx, io, repo, tags)
	}
	if len(tags) > 0 {
		if repo, err = repo.Tags(tags...); err != nil {
			return console.Fail("%s", err.Error())
		}
	}
	payload := CacheClearPayload{Store: store, Tags: tags}
	if err := c.app.events.DispatchName(ctx, EventCacheClearing, payload); err != nil {
		return err
	}
	if err := repo.Flush(ctx); err != nil {
		io.Components().Error("Failed to clear cache. Make sure you have the appropriate permissions.")
		return console.Exit(1)
	}
	if err := c.app.events.DispatchName(ctx, EventCacheCleared, payload); err != nil {
		return err
	}
	io.Components().Info("Application cache cleared successfully.")
	return nil
}

func clearLocks(ctx context.Context, io *console.IO, repo *cache.Repository, tags []string) error {
	if len(tags) > 0 {
		io.Components().Error("Cache tags cannot be used when clearing locks.")
		return console.Exit(1)
	}
	err := repo.FlushLocks(ctx)
	switch {
	case errors.Is(err, cache.ErrFlushLocksNotSupported):
		io.Components().Error("This cache store does not support clearing locks.")
		return console.Exit(1)
	case err != nil:
		io.Components().Error("Failed to clear cache locks. Make sure you have the appropriate permissions.")
		return console.Exit(1)
	}
	io.Components().Info("Application cache locks cleared successfully.")
	return nil
}

// cacheForgetCommand is the source framework's cache:forget.
type cacheForgetCommand struct{ app *App }

func (*cacheForgetCommand) Signature() string {
	return `cache:forget
		{key : The key to remove}
		{store? : The store to remove the key from}`
}

func (*cacheForgetCommand) Description() string { return "Remove an item from the cache" }

func (c *cacheForgetCommand) Handle(ctx context.Context, io *console.IO) error {
	repo, err := c.app.cache.Repository(io.Argument("store"))
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	key := io.Argument("key")
	if _, err := repo.Forget(ctx, key); err != nil {
		return err
	}
	io.Components().Info("The [" + key + "] key has been removed from the cache.")
	return nil
}

// cachePruneStaleTagsCommand is the source framework's
// cache:prune-stale-tags.
type cachePruneStaleTagsCommand struct{ app *App }

func (*cachePruneStaleTagsCommand) Signature() string {
	return `cache:prune-stale-tags
		{store? : The name of the store you would like to prune tags from}`
}

func (*cachePruneStaleTagsCommand) Description() string {
	return "Prune stale cache tags from the cache (Redis only)"
}

func (c *cachePruneStaleTagsCommand) Handle(ctx context.Context, io *console.IO) error {
	repo, err := c.app.cache.Repository(io.Argument("store"))
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	if err := repo.FlushStaleTags(ctx); err != nil {
		return err
	}
	io.Components().Info("Stale cache tags pruned successfully.")
	return nil
}

// cacheTableStub is the source framework's cache table migration stub, as
// a Go migration (cache.Columns and cache.LockColumns build the same
// tables).
const cacheTableStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.Create(ctx, "cache", func(t *schema.Blueprint) {
				t.String("key").Primary()
				t.MediumText("value")
				t.BigInteger("expiration").Index()
			}); err != nil {
				return err
			}
			return s.Create(ctx, "cache_locks", func(t *schema.Blueprint) {
				t.String("key").Primary()
				t.String("owner")
				t.BigInteger("expiration").Index()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.DropIfExists(ctx, "cache"); err != nil {
				return err
			}
			return s.DropIfExists(ctx, "cache_locks")
		},
	)
}
`

// makeCacheTableCommand is the source framework's make:cache-table (alias
// cache:table): it writes the migration creating the cache and
// cache_locks tables of the database cache driver.
type makeCacheTableCommand struct{ app *App }

func (*makeCacheTableCommand) Signature() string { return "make:cache-table" }

func (*makeCacheTableCommand) Description() string {
	return "Create a migration for the cache database table"
}

func (*makeCacheTableCommand) Aliases() []string { return []string{"cache:table"} }

func (c *makeCacheTableCommand) Handle(_ context.Context, io *console.IO) error {
	dir := c.app.DatabasePath("migrations")
	for _, p := range []string{
		filepath.Join(dir, "*_*_*_*_create_cache_table.go"),
		filepath.Join(dir, "0001_01_01_000001_create_cache_table.go"),
	} {
		if matches, _ := filepath.Glob(p); len(matches) > 0 {
			io.Components().Error("Migration already exists.")
			return console.Exit(1)
		}
	}
	stubs, err := os.MkdirTemp("", "golara-cache-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(cacheTableStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: c.app.migrationNow}
	if _, err := creator.Create("create_cache_table", dir, migrate.CreateOptions{Table: "cache", Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}
