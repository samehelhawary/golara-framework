// Package config holds the application configuration.
//
// It replaces the source framework's Config\Repository. Configuration is
// filled during boot and frozen before the application serves; runtime
// writes, such as calling the source framework's config([...]) inside a
// request, are not supported (see ADR-0004). Tests build a new application
// with overrides instead.
//
// Two kinds of data live in a Repository:
//
//   - Dot-path data: nested map[string]any values read with Get, typed
//     getters (String, Integer, ...) or the generic config.Get[T]:
//
//     name := config.Get[string](cfg, "app.name")
//
//   - Typed sections: structs registered with Register and read with Load.
//     Packages define their own Config struct and the application fills it
//     from env values in code:
//
//     config.Register(cfg, "cache", cache.Config{Default: env.String("CACHE_STORE", "file")})
//     cc, err := config.Load[cache.Config](cfg, "cache")
//
// The source framework loads PHP files from a config directory. Golara
// configuration is Go code, so there is no file loader.
package config
