// Package omap provides Map, an insertion-ordered map.
//
// Go maps iterate in random order. Map keeps the order in which keys were
// first inserted, which the source framework's PHP arrays guarantee and
// which matters for JSON output, query strings and CSS class lists.
//
// Lookups, inserts and deletes are O(1). Deletes leave a tombstone that is
// reclaimed by an amortised compaction once tombstones outnumber live
// entries. The zero value is an empty map ready to use. A Map is not safe
// for concurrent use.
package omap
