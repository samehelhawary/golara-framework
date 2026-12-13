// Package maintenance implements maintenance mode: the "down" state that the
// down and up commands switch, and that HTTP middleware (Phase 2) checks on
// each request.
//
// A [Mode] stores the [Payload] written by the down command. Two drivers are
// built in:
//
//   - "file" ([NewFile]) writes the payload as JSON to storage/framework/down,
//     the same file and shape as the source framework, so a process only
//     needs a stat to know whether the application is down.
//   - "array" ([NewMemory]) keeps it in memory, for tests and single-process
//     use.
//
// The "cache" driver keeps the payload in a cache store, so that several
// servers share it. [NewManager] wires the drivers into a support/manager.Manager so
// further drivers can be added with Extend.
//
// The package also ports the bypass cookie: a visitor who opens the secret
// URL receives a signed cookie ([BypassCookie]) that lets them through while
// the application is down ([ValidBypassCookie]).
package maintenance
