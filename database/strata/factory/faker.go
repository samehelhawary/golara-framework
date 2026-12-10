package factory

import (
	"context"
	"math/rand/v2"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/brianvoe/gofakeit/v7"
)

// F is passed to definitions and states: a gofakeit Faker plus the
// position of the model being made.
type F struct {
	*gofakeit.Faker
	// Index is the position of the model in the current call (from 0).
	Index int
	// Count is the number of models the call makes.
	Count int
	// Parent is the parent model (a *P) when the model is made as a child
	// through Has, the source's $parent argument; nil otherwise.
	Parent any

	ctx context.Context
}

// Context returns the context of the factory call.
func (f *F) Context() context.Context { return f.ctx }

var (
	seedMu  sync.Mutex
	seedSrc = rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0x9e3779b97f4a7c15))
)

// Seed makes the fake data reproducible: every factory call after it
// draws its Faker seed from a source seeded with seed.
func Seed(seed uint64) {
	seedMu.Lock()
	defer seedMu.Unlock()
	seedSrc = rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
}

// newFaker returns a Faker for one top-level factory call.
func newFaker() *gofakeit.Faker {
	seedMu.Lock()
	s := seedSrc.Uint64()
	seedMu.Unlock()
	return gofakeit.New(s)
}

// TB is the part of testing.TB that SeedT uses.
type TB interface {
	Helper()
	Cleanup(func())
	Failed() bool
	Logf(format string, args ...any)
}

// SeedEnv is the environment variable SeedT reads a seed from.
const SeedEnv = "GOLARA_FAKER_SEED"

// SeedT seeds the fake data for a test and returns the seed: the value of
// GOLARA_FAKER_SEED when set, else a random one. When the test fails the
// seed is logged, so the run can be replayed. The seed is package-wide:
// do not use SeedT in parallel tests that need reproducible data.
func SeedT(t TB) uint64 {
	t.Helper()
	seed := rand.Uint64()
	if v := os.Getenv(SeedEnv); v != "" {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			seed = n
		}
	}
	Seed(seed)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("factory: faker seed %d (set %s=%d to reproduce)", seed, SeedEnv, seed)
		}
	})
	return seed
}
