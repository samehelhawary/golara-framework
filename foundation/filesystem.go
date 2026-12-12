package foundation

import (
	"context"
	"fmt"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// Storage returns the application's filesystem manager: the source
// framework's Storage facade.
//
//	disk, err := app.Storage().Disk("public")
func (a *App) Storage() *filesystem.Manager { return a.storage }

// defaultFilesystemsConfig is the source framework's
// config/filesystems.php: a private local disk served through signed
// URLs, a public local disk, and the s3 disk (its driver comes from
// contrib/aws).
func defaultFilesystemsConfig(e *env.Env, a *App) map[string]any {
	return map[string]any{
		"default": e.String("FILESYSTEM_DISK", "local"),
		"disks": map[string]any{
			"local": map[string]any{
				"driver": "local",
				"root":   a.StoragePath("app", "private"),
				"serve":  true,
				"throw":  false,
				"report": false,
			},
			"public": map[string]any{
				"driver":     "local",
				"root":       a.StoragePath("app", "public"),
				"url":        e.String("APP_URL", "http://localhost") + "/storage",
				"visibility": "public",
				"throw":      false,
				"report":     false,
			},
			"s3": map[string]any{
				"driver":                  "s3",
				"key":                     e.String("AWS_ACCESS_KEY_ID", ""),
				"secret":                  e.String("AWS_SECRET_ACCESS_KEY", ""),
				"region":                  e.String("AWS_DEFAULT_REGION", ""),
				"bucket":                  e.String("AWS_BUCKET", ""),
				"url":                     e.String("AWS_URL", ""),
				"endpoint":                e.String("AWS_ENDPOINT", ""),
				"use_path_style_endpoint": e.Bool("AWS_USE_PATH_STYLE_ENDPOINT", false),
				"throw":                   false,
				"report":                  false,
			},
		},
		"links": map[string]any{
			a.PublicPath("storage"): a.StoragePath("app", "public"),
		},
	}
}

// registerFilesystem builds the filesystem manager, makes it the
// package default, gives served local disks the app's URL generator,
// registers the "storage" cache driver and the routes of served disks
// (the source's FilesystemServiceProvider::serveFiles).
func (a *App) registerFilesystem() error {
	a.storage = filesystem.NewManager(filesystem.ConfigFromRepository(a.config, a.StoragePath()))
	filesystem.SetDefault(a.storage)
	container.Instance(a.container, a.storage)
	a.storage.ServeSignedURLsUsing(func(ctx context.Context) filesystem.SignedURLs {
		c, _ := ctx.(*http.Ctx)
		return a.router.URL().For(c)
	})
	if a.cache != nil {
		a.cache.Extend("storage", func(m *cache.Manager, name string, cfg map[string]any) (cache.LockStore, error) {
			var disk []string
			if d, ok := cfg["disk"].(string); ok && d != "" {
				disk = append(disk, d)
			}
			d, err := a.storage.Disk(disk...)
			if err != nil {
				return nil, fmt.Errorf("cache: store [%s]: %w", name, err)
			}
			prefix := m.Prefix()
			if p, ok := cfg["prefix"]; ok && p != nil {
				prefix = fmt.Sprint(p)
			}
			path, _ := cfg["path"].(string)
			php, _ := cfg["serialization"].(string)
			return cache.NewStorage(d, cache.StorageOptions{Directory: path, Prefix: prefix, PHPValues: php == "php"}), nil
		})
	}
	served, err := a.storage.Served()
	if err != nil {
		return fmt.Errorf("foundation: %w", err)
	}
	valid := func(c *http.Ctx) bool { return a.router.URL().VerifySignature(c, routing.Relative()) == nil }
	for _, sd := range served {
		a.router.Get(sd.URI+"/{path}", filesystem.ServeFileHandler(a.storage, sd, a.IsProduction(), valid)).
			Where("path", ".*").As("storage." + sd.Name)
		a.router.Put(sd.URI+"/{path}", filesystem.ReceiveFileHandler(a.storage, sd, a.IsProduction(), valid)).
			Where("path", ".*").As("storage." + sd.Name + ".upload")
	}
	return nil
}
