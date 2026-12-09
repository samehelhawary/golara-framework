package str

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
)

// Source: SupportStrTest::testRandom
func TestRandom(t *testing.T) {
	eq(t, 16, len(Random(16)))
	eq(t, 37, len(Random(37)))
	eq(t, "", Random(0))
	eq(t, "", Random(-1))

	for _, c := range Random(500) {
		if !strings.ContainsRune(randomAlphabet, c) {
			t.Fatalf("unexpected character %q", c)
		}
	}
}

// Source: SupportStrTest::testWhetherTheNumberOfGeneratedCharactersIsEquallyDistributed
func TestRandomDistribution(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}

	counts := map[rune]int{}

	for _, c := range Random(620_000) {
		counts[c]++
	}

	eq(t, 62, len(counts))

	for c, n := range counts {
		if n < 9_200 || n > 10_800 {
			t.Errorf("%q occurred %d times", c, n)
		}
	}
}

// Source: SupportStrTest::testRandomStringFactoryCanBeSet
func TestRandomFactory(t *testing.T) {
	CreateRandomStringsUsing(func(n int) string { return "length:" + string(rune('0'+n)) })
	eq(t, "length:7", Random(7))
	CreateRandomStringsNormally()

	eq(t, false, Random(7) == "length:7")

	CreateRandomStringsUsing(nil)
	eq(t, 3, len(Random(3)))
}

// Source: SupportStrTest::testItCanSpecifyASequenceOfRandomStringsToUtilise
func TestRandomSequence(t *testing.T) {
	CreateRandomStringsUsingSequence(map[int]string{0: "x", 2: "y", 3: "z"}, nil)
	t.Cleanup(CreateRandomStringsNormally)

	eq(t, "x", Random(16))
	eq(t, 16, len(Random(16)))
	eq(t, "y", Random(16))
	eq(t, "z", Random(16))
	eq(t, 16, len(Random(16)))
}

// Source: SupportStrTest::testItCanSpecifyAFallbackForARandomStringSequence
func TestRandomSequenceFallback(t *testing.T) {
	CreateRandomStringsUsingSequence(map[int]string{0: "a", 1: "b"}, func(int) string { return "out" })
	t.Cleanup(CreateRandomStringsNormally)

	Random(1)
	Random(1)
	eq(t, "out", Random(1))
}

func TestFakeRandomStrings(t *testing.T) {
	t.Run("fake", func(t *testing.T) {
		FakeRandomStrings(t, "one", "two")
		eq(t, "one", Random(5))
		eq(t, "two", Random(5))
		eq(t, 5, len(Random(5)))
	})

	eq(t, true, randomFactory.Load() == nil)
}

// Source: SupportStrTest::testPasswordCreation and related
func TestPassword(t *testing.T) {
	eq(t, 32, len(Password(32)))
	eq(t, false, strings.Contains(Password(32), " "))

	p, err := PasswordWith(32, PasswordOptions{Letters: true, Numbers: true, Symbols: true, Spaces: true})
	eq(t, nil, err)
	eq(t, true, strings.Contains(p, " "))
	eq(t, true, strings.ContainsAny(Password(32), poolNumbers))

	for n := 1; n <= 3; n++ {
		eq(t, n, len(Password(n)))
	}

	eq(t, "", Password(0))
	eq(t, "", Password(-2))

	digits, err := PasswordWith(20, PasswordOptions{Numbers: true})
	eq(t, nil, err)
	eq(t, "", strings.Trim(digits, poolNumbers))

	if _, err := PasswordWith(32, PasswordOptions{}); !errors.Is(err, ErrNoPasswordPool) {
		t.Fatalf("want ErrNoPasswordPool, got %v", err)
	}
}

// Source: SupportStrTest::testUuid
func TestUUIDGenerators(t *testing.T) {
	eq(t, uuid.Version(4), UUID().Version())
	eq(t, uuid.Version(7), UUID7().Version())
	eq(t, uuid.Version(4), OrderedUUID().Version())
	u1, u2 := UUID(), UUID()
	eq(t, true, u1 != u2)

	at := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	u := UUID7At(at)
	eq(t, uuid.Version(7), u.Version())
	eq(t, uuid.RFC4122, u.Variant())

	sec, nsec := u.Time().UnixTime()
	eq(t, at.UnixMilli(), sec*1000+nsec/1_000_000)

	a := OrderedUUID()

	time.Sleep(2 * time.Millisecond)

	b := OrderedUUID()
	eq(t, true, a.String()[:12] < b.String()[:12])
}

// Source: SupportStrTest::testItCanFreezeUuids
func TestFreezeUUIDs(t *testing.T) {
	u := FreezeUUIDs(nil)
	eq(t, u, UUID())
	eq(t, u, UUID7())
	eq(t, u, UUID7At(time.Now()))
	eq(t, u, OrderedUUID())
	CreateUUIDsNormally()
	eq(t, true, UUID() != u)
}

// Source: SupportStrTest::testItCanFreezeUuidsInAClosure, testItCreatesUuidsNormallyAfterFailureWithinFreezeMethod
func TestFreezeUUIDsInClosure(t *testing.T) {
	var seen []uuid.UUID

	u := FreezeUUIDs(func(u uuid.UUID) {
		seen = append(seen, u, UUID(), UUID())
	})

	eq(t, u, seen[0])
	eq(t, u, seen[1])
	eq(t, u, seen[2])
	eq(t, true, UUID() != u)

	fixed := uuid.MustParse("00000000-0000-4000-8000-000000001234")

	func() {
		defer func() { _ = recover() }()

		FreezeUUIDs(func(uuid.UUID) {
			CreateUUIDsUsing(func() uuid.UUID { return fixed })
			eq(t, fixed, UUID())
			panic("something failed")
		})
	}()

	eq(t, true, UUID() != fixed)
}

// Source: SupportStrTest::testItCanSpecifyASequenceOfUuidsToUtilise
func TestUUIDSequence(t *testing.T) {
	zeroth, first, third := uuid.New(), uuid.New(), uuid.New()

	CreateUUIDsUsingSequence(map[int]uuid.UUID{0: zeroth, 1: first, 3: third}, nil)
	t.Cleanup(CreateUUIDsNormally)

	eq(t, zeroth, UUID())
	eq(t, first, UUID())

	got := UUID()
	eq(t, true, got != zeroth && got != first && got != third)
	eq(t, third, UUID())

	got = UUID()
	eq(t, true, got != zeroth && got != first && got != third)
}

// Source: SupportStrTest::testItCanSpecifyAFallbackForASequence
func TestUUIDSequenceFallback(t *testing.T) {
	CreateUUIDsUsingSequence(map[int]uuid.UUID{0: uuid.New()}, func() uuid.UUID { return uuid.Nil })
	t.Cleanup(CreateUUIDsNormally)

	UUID()
	eq(t, uuid.Nil, UUID())
}

func TestFakeUUIDs(t *testing.T) {
	want := uuid.New()

	t.Run("fake", func(t *testing.T) {
		FakeUUIDs(t, want)
		eq(t, want, UUID())
	})

	eq(t, true, UUID() != want)
	CreateUUIDsUsing(nil)
}

// Source: SupportStrTest::testItCanFreezeUlids and the ULID sequence tests
func TestULIDs(t *testing.T) {
	l1, l2 := ULID(), ULID()
	eq(t, true, l1 != l2)

	at := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	eq(t, uint64(at.UnixMilli()), ULIDAt(at).Time())

	u := FreezeULIDs(nil)
	eq(t, u, ULID())
	eq(t, u, ULIDAt(at))
	CreateULIDsNormally()
	eq(t, true, ULID() != u)

	var seen []ulid.ULID

	u = FreezeULIDs(func(u ulid.ULID) { seen = append(seen, u, ULID()) })
	eq(t, u, seen[1])
	eq(t, true, ULID() != u)

	zeroth, first, third := ULID(), ULID(), ULID()

	CreateULIDsUsingSequence(map[int]ulid.ULID{0: zeroth, 1: first, 3: third}, nil)

	eq(t, zeroth, ULID())
	eq(t, first, ULID())

	got := ULID()
	eq(t, true, got != zeroth && got != first && got != third)
	eq(t, third, ULID())

	CreateULIDsUsingSequence(map[int]ulid.ULID{}, func() ulid.ULID { return ulid.ULID{} })
	eq(t, ulid.ULID{}, ULID())
	CreateULIDsUsing(nil)

	t.Run("fake", func(t *testing.T) {
		FakeULIDs(t, zeroth)
		eq(t, zeroth, ULID())
	})

	eq(t, true, ULID() != zeroth)
}

// Source: SupportStrTest::testResetFactoryState
func TestResetFactoryState(t *testing.T) {
	fixedU := uuid.New()
	fixedL := ULID()

	CreateRandomStringsUsing(func(int) string { return "random" })
	CreateUUIDsUsing(func() uuid.UUID { return fixedU })
	CreateULIDsUsing(func() ulid.ULID { return fixedL })

	eq(t, "random", Random(7))
	eq(t, fixedU, UUID())
	eq(t, fixedL, ULID())

	ResetFactoryState()

	eq(t, true, Random(7) != "random")
	eq(t, true, UUID() != fixedU)
	eq(t, true, ULID() != fixedL)
}
