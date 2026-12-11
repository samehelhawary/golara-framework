package dynamodb

import (
	"context"
	"fmt"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/contrib/aws/internal/awsconf"
	"github.com/samehelhawary/golara-framework/queue"
)

// RegisterCache adds the "dynamodb" driver to the cache manager, the
// source's CacheManager::createDynamodbDriver. Store configuration keys:
// key, secret, token, region, endpoint, table ("cache"), attributes (a
// map with key, value and expiration), prefix (the cache prefix when
// unset). The dynamodb session driver uses a cache store of this driver
// (session.store, or the store named "dynamodb").
func RegisterCache(m *cache.Manager, opts ...Option) {
	m.Extend("dynamodb", func(m *cache.Manager, name string, cfg map[string]any) (cache.LockStore, error) {
		c, err := NewClient(context.Background(), cfg, opts...)
		if err != nil {
			return nil, fmt.Errorf("cache: store [%s]: %w", name, err)
		}
		return NewStore(c, storeOptions(m.Prefix(), cfg)), nil
	})
}

// storeOptions reads a store's configuration.
func storeOptions(prefix string, cfg map[string]any) StoreOptions {
	o := StoreOptions{Table: awsconf.Str(cfg["table"]), Prefix: prefix}
	if p, ok := cfg["prefix"]; ok && p != nil {
		o.Prefix = awsconf.Str(p)
	}
	if attrs, ok := cfg["attributes"].(map[string]any); ok {
		o.KeyAttribute = awsconf.Str(attrs["key"])
		o.ValueAttribute = awsconf.Str(attrs["value"])
		o.ExpirationAttribute = awsconf.Str(attrs["expiration"])
	}
	return o
}

// FailedJobProviderFrom builds the failed-job provider from the source's
// queue.failed configuration for the dynamodb driver: key, secret,
// region, endpoint and table, for application (the source's app.name).
func FailedJobProviderFrom(ctx context.Context, application string, cfg map[string]any, opts ...Option) (*FailedJobProvider, error) {
	c, err := NewClient(ctx, cfg, opts...)
	if err != nil {
		return nil, err
	}
	return NewFailedJobProvider(c, application, awsconf.Str(cfg["table"])), nil
}

// BatchRepositoryFrom builds the batch repository from the source's
// queue.batching configuration for the dynamodb driver: key, secret,
// region, endpoint, table, ttl (seconds) and ttl_attribute.
func BatchRepositoryFrom(ctx context.Context, application string, cfg map[string]any, opts ...Option) (*BatchRepository, error) {
	c, err := NewClient(ctx, cfg, opts...)
	if err != nil {
		return nil, err
	}
	o := BatchOptions{Application: application, Table: awsconf.Str(cfg["table"]), TTLAttribute: awsconf.Str(cfg["ttl_attribute"])}
	if ttl := awsconf.Int(cfg["ttl"]); ttl > 0 {
		o.TTL = secondsOf(ttl)
	}
	return NewBatchRepository(c, o), nil
}

// RegisterFailedJobs registers the "dynamodb" failed-job driver, so
// queue.failed.driver = "dynamodb" selects FailedJobProviderFrom. Call it
// before the application is created.
func RegisterFailedJobs(opts ...Option) {
	queue.ExtendFailed("dynamodb", func(ctx context.Context, cfg queue.FailedConfig) (queue.FailedJobProvider, error) {
		return FailedJobProviderFrom(ctx, cfg.Application, cfg.Options, opts...)
	})
}

// RegisterBatches registers the "dynamodb" batch repository driver, so
// queue.batching.driver = "dynamodb" selects BatchRepositoryFrom. Call it
// before the application is created.
func RegisterBatches(opts ...Option) {
	bus.ExtendBatches("dynamodb", func(ctx context.Context, cfg bus.BatchConfig) (bus.BatchRepository, error) {
		return BatchRepositoryFrom(ctx, cfg.Application, cfg.Options, opts...)
	})
}
