package str

import (
	"context"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
)

// Context-scoped generators
//
// CreateUUIDsUsing, CreateULIDsUsing and CreateRandomStringsUsing change
// the generators for the whole process, so tests that use them cannot run
// in parallel. WithUUIDs, WithULIDs and WithRandomStrings put a factory in
// a context instead; the For variants (UUIDFor, ULIDFor, RandomFor, ...)
// use it, and fall back to the process-wide generators. Framework code
// that has a context, such as model unique IDs, queued job UUIDs and
// notification IDs, calls the For variants, and the testing package's
// App.FreezeUUIDs and App.FreezeULIDs set the factories on every request
// context of a test.

type (
	uuidKey   struct{}
	ulidKey   struct{}
	randomKey struct{}
)

// WithUUIDs returns a context whose UUIDFor, UUID7For and OrderedUUIDFor
// return factory().
func WithUUIDs(ctx context.Context, factory func() uuid.UUID) context.Context {
	return context.WithValue(ctx, uuidKey{}, factory)
}

// WithULIDs returns a context whose ULIDFor returns factory().
func WithULIDs(ctx context.Context, factory func() ulid.ULID) context.Context {
	return context.WithValue(ctx, ulidKey{}, factory)
}

// WithRandomStrings returns a context whose RandomFor returns
// factory(length).
func WithRandomStrings(ctx context.Context, factory func(length int) string) context.Context {
	return context.WithValue(ctx, randomKey{}, factory)
}

func uuidFrom(ctx context.Context) (func() uuid.UUID, bool) {
	if ctx == nil {
		return nil, false
	}
	f, ok := ctx.Value(uuidKey{}).(func() uuid.UUID)
	return f, ok && f != nil
}

// UUIDFor is UUID, using the factory of ctx when it has one.
func UUIDFor(ctx context.Context) uuid.UUID {
	if f, ok := uuidFrom(ctx); ok {
		return f()
	}
	return UUID()
}

// UUID7For is UUID7, using the factory of ctx when it has one.
func UUID7For(ctx context.Context) uuid.UUID {
	if f, ok := uuidFrom(ctx); ok {
		return f()
	}
	return UUID7()
}

// OrderedUUIDFor is OrderedUUID, using the factory of ctx when it has one.
func OrderedUUIDFor(ctx context.Context) uuid.UUID {
	if f, ok := uuidFrom(ctx); ok {
		return f()
	}
	return OrderedUUID()
}

// ULIDFor is ULID, using the factory of ctx when it has one.
func ULIDFor(ctx context.Context) ulid.ULID {
	if ctx != nil {
		if f, ok := ctx.Value(ulidKey{}).(func() ulid.ULID); ok && f != nil {
			return f()
		}
	}
	return ULID()
}

// RandomFor is Random, using the factory of ctx when it has one.
func RandomFor(ctx context.Context, length int) string {
	if ctx != nil {
		if f, ok := ctx.Value(randomKey{}).(func(int) string); ok && f != nil {
			return f(length)
		}
	}
	return Random(length)
}
