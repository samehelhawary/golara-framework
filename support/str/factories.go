package str

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
)

// Cleaner is the part of testing.TB the Fake helpers need. It keeps the
// package free of a dependency on the testing package.
type Cleaner interface {
	Cleanup(func())
}

// ---------------------------------------------------------------------------
// Random strings

// randomAlphabet holds the 62 characters Random draws from.
const randomAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

var randomFactory atomic.Pointer[func(int) string]

// Random returns a cryptographically secure random alpha-numeric string of
// length characters, drawn uniformly from [A-Za-z0-9].
func Random(length int) string {
	if f := randomFactory.Load(); f != nil {
		return (*f)(length)
	}

	return secureRandom(length)
}

func secureRandom(length int) string {
	if length <= 0 {
		return ""
	}

	out := make([]byte, length)
	buf := make([]byte, length+length/4+8)
	n := 0

	for n < length {
		_, _ = rand.Read(buf)

		for _, c := range buf {
			// 62 of the 64 six-bit values are kept, so every character is
			// equally likely.
			if v := c & 63; v < 62 {
				out[n] = randomAlphabet[v]
				n++

				if n == length {
					break
				}
			}
		}
	}

	return string(out)
}

// CreateRandomStringsUsing makes Random use factory. A nil factory restores
// the default.
//
// It changes the generator for the whole process, so a test that uses it
// must not call t.Parallel; use WithRandomStrings for a context-scoped factory.
func CreateRandomStringsUsing(factory func(length int) string) {
	if factory == nil {
		randomFactory.Store(nil)

		return
	}

	randomFactory.Store(&factory)
}

// CreateRandomStringsUsingSequence makes Random return the given sequence
// in order. Indexes missing from the map, and calls past the end, use
// whenMissing, or a real random string when whenMissing is nil. Every call
// moves to the next index, also past a gap filled by whenMissing (the
// source framework stays at the gap when given a whenMissing).
func CreateRandomStringsUsingSequence(sequence map[int]string, whenMissing func(length int) string) {
	var next atomic.Int64

	if whenMissing == nil {
		whenMissing = func(length int) string {
			return secureRandom(length)
		}
	}

	CreateRandomStringsUsing(func(length int) string {
		// Each call claims one index, so concurrent callers never get
		// the same entry and a gap is passed after one whenMissing.
		if s, ok := sequence[int(next.Add(1)-1)]; ok {
			return s
		}

		return whenMissing(length)
	})
}

// CreateRandomStringsNormally restores the default Random behaviour.
func CreateRandomStringsNormally() {
	randomFactory.Store(nil)
}

// FakeRandomStrings makes Random return sequence in order (then real random
// strings) until the test ends.
func FakeRandomStrings(t Cleaner, sequence ...string) {
	m := make(map[int]string, len(sequence))
	for i, s := range sequence {
		m[i] = s
	}

	CreateRandomStringsUsingSequence(m, nil)
	t.Cleanup(CreateRandomStringsNormally)
}

// ---------------------------------------------------------------------------
// Passwords

// PasswordOptions selects the character pools of PasswordWith.
type PasswordOptions struct {
	Letters bool
	Numbers bool
	Symbols bool
	Spaces  bool
}

// ErrNoPasswordPool is returned by PasswordWith when every pool is disabled.
var ErrNoPasswordPool = errors.New("str: at least one character pool must be enabled")

const (
	poolLetters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	poolNumbers = "0123456789"
	poolSymbols = `~!#$%^&*()-_.,<>?/\{}[]|:;`
	poolSpaces  = " "
)

// Password returns a secure random password of length characters with
// letters, numbers and symbols, containing at least one of each.
func Password(length int) string {
	p, _ := PasswordWith(length, PasswordOptions{Letters: true, Numbers: true, Symbols: true})

	return p
}

// PasswordWith returns a secure random password drawn from the enabled
// pools, with at least one character from each pool when length allows.
func PasswordWith(length int, o PasswordOptions) (string, error) {
	var pools []string

	if o.Letters {
		pools = append(pools, poolLetters)
	}

	if o.Numbers {
		pools = append(pools, poolNumbers)
	}

	if o.Symbols {
		pools = append(pools, poolSymbols)
	}

	if o.Spaces {
		pools = append(pools, poolSpaces)
	}

	if len(pools) == 0 {
		return "", ErrNoPasswordPool
	}

	if length <= 0 {
		return "", nil
	}

	shuffle(pools)

	out := make([]byte, 0, length)
	for _, p := range pools[:min(len(pools), length)] {
		out = append(out, p[secureIntn(len(p))])
	}

	all := strings.Join(pools, "")
	for len(out) < length {
		out = append(out, all[secureIntn(len(all))])
	}

	shuffle(out)

	return string(out), nil
}

// secureIntn returns a uniform random integer in [0, n).
func secureIntn(n int) int {
	limit := ^uint64(0) - ^uint64(0)%uint64(n)

	var b [8]byte

	for {
		_, _ = rand.Read(b[:])

		if v := binary.LittleEndian.Uint64(b[:]); v < limit {
			return int(v % uint64(n))
		}
	}
}

func shuffle[T any](s []T) {
	for i := len(s) - 1; i > 0; i-- {
		j := secureIntn(i + 1)
		s[i], s[j] = s[j], s[i]
	}
}

// ---------------------------------------------------------------------------
// UUIDs

var uuidFactory atomic.Pointer[func() uuid.UUID]

func fromUUIDFactory() (uuid.UUID, bool) {
	if f := uuidFactory.Load(); f != nil {
		return (*f)(), true
	}

	return uuid.UUID{}, false
}

// UUID generates a random (version 4) UUID.
func UUID() uuid.UUID {
	if u, ok := fromUUIDFactory(); ok {
		return u
	}

	return uuid.New()
}

// UUID7 generates a time-ordered (version 7) UUID for the current time.
func UUID7() uuid.UUID {
	if u, ok := fromUUIDFactory(); ok {
		return u
	}

	u, err := uuid.NewV7()
	if err != nil {
		return uuid7At(time.Now())
	}

	return u
}

// UUID7At generates a version 7 UUID carrying the timestamp t.
func UUID7At(t time.Time) uuid.UUID {
	if u, ok := fromUUIDFactory(); ok {
		return u
	}

	return uuid7At(t)
}

func uuid7At(t time.Time) uuid.UUID {
	var u uuid.UUID

	_, _ = rand.Read(u[6:])

	ms := uint64(t.UnixMilli())
	u[0], u[1], u[2] = byte(ms>>40), byte(ms>>32), byte(ms>>24)
	u[3], u[4], u[5] = byte(ms>>16), byte(ms>>8), byte(ms)
	u[6] = u[6]&0x0F | 0x70
	u[8] = u[8]&0x3F | 0x80

	return u
}

// OrderedUUID generates a version 4 UUID whose first 48 bits hold the
// current time in 100 µs units, so values sort by creation time.
func OrderedUUID() uuid.UUID {
	if u, ok := fromUUIDFactory(); ok {
		return u
	}

	u := uuid.New()
	ts := uint64(time.Now().UnixMicro() / 100)
	u[0], u[1], u[2] = byte(ts>>40), byte(ts>>32), byte(ts>>24)
	u[3], u[4], u[5] = byte(ts>>16), byte(ts>>8), byte(ts)

	return u
}

// CreateUUIDsUsing makes UUID, UUID7 and OrderedUUID return factory(). A nil
// factory restores the default.
//
// It changes the generator for the whole process, so a test that uses it
// must not call t.Parallel; use WithUUIDs for a context-scoped factory.
func CreateUUIDsUsing(factory func() uuid.UUID) {
	if factory == nil {
		uuidFactory.Store(nil)

		return
	}

	uuidFactory.Store(&factory)
}

// CreateUUIDsUsingSequence makes the UUID generators return sequence in
// order. Missing indexes and calls past the end use whenMissing, or a real
// UUID when whenMissing is nil.
func CreateUUIDsUsingSequence(sequence map[int]uuid.UUID, whenMissing func() uuid.UUID) {
	var next atomic.Int64

	if whenMissing == nil {
		whenMissing = func() uuid.UUID {
			return uuid.New()
		}
	}

	CreateUUIDsUsing(func() uuid.UUID {
		if u, ok := sequence[int(next.Add(1)-1)]; ok {
			return u
		}

		return whenMissing()
	})
}

// FreezeUUIDs makes every UUID generator return one fixed UUID, which it
// returns. When fn is not nil, it is called with that UUID and the default
// behaviour is restored afterwards, even if fn panics. It is process-wide:
// not for parallel tests (see WithUUIDs).
func FreezeUUIDs(fn func(uuid.UUID)) uuid.UUID {
	u := UUID()
	CreateUUIDsUsing(func() uuid.UUID { return u })

	if fn != nil {
		defer CreateUUIDsNormally()
		fn(u)
	}

	return u
}

// CreateUUIDsNormally restores the default UUID generators.
func CreateUUIDsNormally() {
	uuidFactory.Store(nil)
}

// FakeUUIDs makes the UUID generators return sequence in order (then real
// UUIDs) until the test ends.
func FakeUUIDs(t Cleaner, sequence ...uuid.UUID) {
	m := make(map[int]uuid.UUID, len(sequence))
	for i, u := range sequence {
		m[i] = u
	}

	CreateUUIDsUsingSequence(m, nil)
	t.Cleanup(CreateUUIDsNormally)
}

// ---------------------------------------------------------------------------
// ULIDs

var ulidFactory atomic.Pointer[func() ulid.ULID]

// ULID generates a ULID for the current time. ULIDs made in the same
// millisecond are strictly increasing.
func ULID() ulid.ULID {
	if f := ulidFactory.Load(); f != nil {
		return (*f)()
	}

	return ulid.Make()
}

// ULIDAt generates a ULID carrying the timestamp t.
func ULIDAt(t time.Time) ulid.ULID {
	if f := ulidFactory.Load(); f != nil {
		return (*f)()
	}

	return ulid.MustNew(ulid.Timestamp(t), rand.Reader)
}

// CreateULIDsUsing makes ULID and ULIDAt return factory(). A nil factory
// restores the default.
//
// It changes the generator for the whole process, so a test that uses it
// must not call t.Parallel; use WithULIDs for a context-scoped factory.
func CreateULIDsUsing(factory func() ulid.ULID) {
	if factory == nil {
		ulidFactory.Store(nil)

		return
	}

	ulidFactory.Store(&factory)
}

// CreateULIDsUsingSequence makes ULID return sequence in order. Missing
// indexes and calls past the end use whenMissing, or a real ULID when
// whenMissing is nil.
func CreateULIDsUsingSequence(sequence map[int]ulid.ULID, whenMissing func() ulid.ULID) {
	var next atomic.Int64

	if whenMissing == nil {
		whenMissing = func() ulid.ULID {
			return ulid.Make()
		}
	}

	CreateULIDsUsing(func() ulid.ULID {
		if u, ok := sequence[int(next.Add(1)-1)]; ok {
			return u
		}

		return whenMissing()
	})
}

// FreezeULIDs makes ULID return one fixed ULID, which it returns. When fn is
// not nil, it is called with that ULID and the default behaviour is restored
// afterwards, even if fn panics. It is process-wide:
// not for parallel tests (see WithULIDs).
func FreezeULIDs(fn func(ulid.ULID)) ulid.ULID {
	u := ULID()
	CreateULIDsUsing(func() ulid.ULID { return u })

	if fn != nil {
		defer CreateULIDsNormally()
		fn(u)
	}

	return u
}

// CreateULIDsNormally restores the default ULID generator.
func CreateULIDsNormally() {
	ulidFactory.Store(nil)
}

// FakeULIDs makes ULID return sequence in order (then real ULIDs) until the
// test ends.
func FakeULIDs(t Cleaner, sequence ...ulid.ULID) {
	m := make(map[int]ulid.ULID, len(sequence))
	for i, u := range sequence {
		m[i] = u
	}

	CreateULIDsUsingSequence(m, nil)
	t.Cleanup(CreateULIDsNormally)
}

// ResetFactoryState restores the default random string, UUID and ULID
// generators.
func ResetFactoryState() {
	CreateRandomStringsNormally()
	CreateULIDsNormally()
	CreateUUIDsNormally()
}
