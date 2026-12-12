package str

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
)

func TestContextScopedGenerators(t *testing.T) {
	t.Parallel()
	fixed := uuid.MustParse("123e4567-e89b-12d3-a456-426614174000")
	fixedULID := ulid.MustParse("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	ctx := WithUUIDs(context.Background(), func() uuid.UUID { return fixed })
	ctx = WithULIDs(ctx, func() ulid.ULID { return fixedULID })
	ctx = WithRandomStrings(ctx, func(n int) string { return string(make([]byte, n)) })

	if UUIDFor(ctx) != fixed || UUID7For(ctx) != fixed || OrderedUUIDFor(ctx) != fixed {
		t.Error("UUID factories of the context not used")
	}
	if ULIDFor(ctx) != fixedULID || len(RandomFor(ctx, 5)) != 5 || RandomFor(ctx, 3) != "\x00\x00\x00" {
		t.Error("ULID or random factory of the context not used")
	}

	plain := context.Background()
	if UUIDFor(plain) == fixed || UUIDFor(nil) == fixed || ULIDFor(plain) == fixedULID || len(RandomFor(plain, 8)) != 8 { //nolint:staticcheck // nil context is allowed
		t.Error("a context without factories must use the default generators")
	}
}

// A sequence with a gap continues after the gap, also with a custom
// whenMissing, and concurrent callers never share an entry.
func TestSequencePassesGapsAndIsRaceFree(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	missing := uuid.New()
	CreateUUIDsUsingSequence(map[int]uuid.UUID{0: a, 2: b}, func() uuid.UUID { return missing })
	t.Cleanup(CreateUUIDsNormally)
	if got := []uuid.UUID{UUID(), UUID(), UUID(), UUID()}; got[0] != a || got[1] != missing || got[2] != b || got[3] != missing {
		t.Errorf("sequence = %v", got)
	}

	seq := map[int]uuid.UUID{}
	for i := range 200 {
		seq[i] = uuid.New()
	}
	CreateUUIDsUsingSequence(seq, nil)
	out := make(chan uuid.UUID, 200)
	for range 200 {
		go func() { out <- UUID() }()
	}
	seen := map[uuid.UUID]bool{}
	for range 200 {
		seen[<-out] = true
	}
	if len(seen) != 200 {
		t.Errorf("%d distinct values from 200 concurrent calls", len(seen))
	}
}
