// Package manager provides Manager[T], a generic driver manager: the Go
// equivalent of the source framework's Manager and MultipleInstanceManager
// base classes.
//
// A Manager creates named drivers lazily through registered factories and
// caches them. The hash, image, queue and session managers and the
// maintenance mode drivers build on it. It lives in support, not
// foundation, so those packages do not import the application layer.
//
// There are two ways to resolve a name:
//
//   - Simple mode (Manager): the name is the driver. Driver("redis") calls
//     the factory registered with Extend("redis", ...).
//   - Instance mode (MultipleInstanceManager): set WithConfig. A name such
//     as "primary" is looked up in configuration, which names the driver
//     ("mysql") and supplies the instance's settings. Driver("primary")
//     then calls the "mysql" factory with the name "primary" and that
//     configuration.
//
// For example:
//
//	m := manager.New[Store](func() string { return "file" })
//	m.Extend("file", func(name string, cfg map[string]any) (Store, error) {
//		return newFileStore(cfg), nil
//	})
//	s, err := m.Driver() // the "file" store, built once and cached
//
// Resolved drivers are read without locks. A driver is built exactly once,
// even when many goroutines request it at the same time.
package manager
