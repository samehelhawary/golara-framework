package strata

import (
	"fmt"
	"strings"

	"github.com/samehelhawary/golara-framework/support/str"
)

// newUniqueID returns a new ID of the given kind: "uuid" is a version 7
// UUID (the source framework's HasUuids, Str::uuid7), "uuid4" an ordered
// version 4 UUID (HasVersion4Uuids, Str::orderedUuid) and "ulid" a
// lower-case ULID (HasUlids).
func newUniqueID(kind UniqueIDKind) (string, error) {
	switch kind {
	case UniqueIDUUID:
		return str.UUID7().String(), nil
	case UniqueIDUUID4:
		return str.OrderedUUID().String(), nil
	case UniqueIDULID:
		return strings.ToLower(str.ULID().String()), nil
	}
	return "", fmt.Errorf("strata: unknown unique ID kind %q", kind)
}

// setUniqueIDs gives every empty unique ID column a new ID, the source
// framework's setUniqueIds, run before the creating event.
func (meta *Meta[T]) setUniqueIDs(m T) error {
	if meta.UniqueIDs == "" {
		return nil
	}
	for _, c := range meta.UniqueIDColumns {
		i, ok := meta.column(c)
		if !ok {
			return fmt.Errorf("strata: %s has no unique ID column %q", meta.Name, c)
		}
		if !isZeroKey(meta.Value(m, i)) {
			continue
		}
		id, err := newUniqueID(meta.UniqueIDs)
		if err != nil {
			return err
		}
		if err := meta.set(m, i, id); err != nil {
			return err
		}
	}
	return nil
}

// NewUniqueID returns a new unique ID for models of type T (the source
// framework's newUniqueId); "" when T does not use unique IDs.
func NewUniqueID[T any]() string {
	meta, err := MetaOf[T]()
	if err != nil || meta.UniqueIDs == "" {
		return ""
	}
	id, _ := newUniqueID(meta.UniqueIDs)
	return id
}
