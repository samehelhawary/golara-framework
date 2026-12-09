package schema

import (
	"fmt"
	"sync"
)

// The defaults below are process-wide, like the source framework's static
// Builder properties: set them once at boot. Tests that change them should
// restore them with t.Cleanup and must not run in parallel.

var (
	settingsMu           sync.RWMutex
	defaultStringLength  = 255
	defaultTimePrecision = intPtr(0)
	defaultMorphKeyType  = "int"
)

func intPtr(n int) *int { return &n }

// SetDefaultStringLength sets the length of String and Char columns that do
// not give one. 0 means no length (varchar / char without a size).
func SetDefaultStringLength(n int) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	defaultStringLength = n
}

// DefaultStringLength returns the default length of String and Char
// columns (255 unless changed; 0 means none).
func DefaultStringLength() int {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return defaultStringLength
}

// SetDefaultTimePrecision sets the fractional-seconds precision of
// date-time columns that do not give one. A negative value means none: the
// column type is emitted without a precision and the database default
// applies. The default is 0.
func SetDefaultTimePrecision(p int) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if p < 0 {
		defaultTimePrecision = nil
		return
	}
	defaultTimePrecision = intPtr(p)
}

// DefaultTimePrecision returns the default time precision and whether one
// is set.
func DefaultTimePrecision() (int, bool) {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	if defaultTimePrecision == nil {
		return 0, false
	}
	return *defaultTimePrecision, true
}

// SetDefaultMorphKeyType sets the key type Morphs and NullableMorphs use:
// "int", "uuid" or "ulid".
func SetDefaultMorphKeyType(t string) error {
	if t != "int" && t != "uuid" && t != "ulid" {
		return fmt.Errorf("schema: morph key type must be 'int', 'uuid', or 'ulid', got %q", t)
	}
	settingsMu.Lock()
	defer settingsMu.Unlock()
	defaultMorphKeyType = t
	return nil
}

// DefaultMorphKeyType returns the key type of polymorphic columns.
func DefaultMorphKeyType() string {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return defaultMorphKeyType
}

// MorphUsingUUIDs makes polymorphic columns use UUID keys.
func MorphUsingUUIDs() { _ = SetDefaultMorphKeyType("uuid") }

// MorphUsingULIDs makes polymorphic columns use ULID keys.
func MorphUsingULIDs() { _ = SetDefaultMorphKeyType("ulid") }
