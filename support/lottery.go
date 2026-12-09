package support

import (
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
)

// Lottery errors.
var (
	ErrOddsOutOf   = errors.New("support: lottery \"out of\" value must be greater than or equal to 1")
	ErrChanceRange = errors.New("support: lottery chance must not be greater than 1")
)

// Lottery picks a winner or loser callback at random with fixed odds. Build
// one with [Odds] or [Chance]. Without callbacks, [Lottery.Choose] returns
// true or false when T is bool and the zero value otherwise.
type Lottery[T any] struct {
	chances int
	outOf   int
	chance  float64
	winner  func() T
	loser   func() T
}

// Odds returns a lottery that wins chances times out of outOf.
func Odds[T any](chances, outOf int) (*Lottery[T], error) {
	if outOf < 1 {
		return nil, ErrOddsOutOf
	}
	return &Lottery[T]{chances: chances, outOf: outOf}, nil
}

// Chance returns a lottery that wins with probability p (0 to 1).
func Chance[T any](p float64) (*Lottery[T], error) {
	if p > 1 {
		return nil, ErrChanceRange
	}
	return &Lottery[T]{chance: p}, nil
}

// Winner sets the callback run on a win.
func (l *Lottery[T]) Winner(fn func() T) *Lottery[T] {
	l.winner = fn
	return l
}

// Loser sets the callback run on a loss.
func (l *Lottery[T]) Loser(fn func() T) *Lottery[T] {
	l.loser = fn
	return l
}

// Wins draws once and reports whether it won.
func (l *Lottery[T]) Wins() bool {
	if f := lotteryFactory.Load(); f != nil {
		return f.draw(l.draw)
	}
	return l.draw()
}

func (l *Lottery[T]) draw() bool {
	if l.outOf == 0 {
		return rand.Float64() <= l.chance
	}
	return rand.IntN(l.outOf)+1 <= l.chances
}

// Choose draws once and returns the result of the matching callback.
func (l *Lottery[T]) Choose() T {
	if l.Wins() {
		return result(l.winner, true)
	}
	return result(l.loser, false)
}

// ChooseN draws n times.
func (l *Lottery[T]) ChooseN(n int) []T {
	out := make([]T, n)
	for i := range out {
		out[i] = l.Choose()
	}
	return out
}

func result[T any](fn func() T, won bool) T {
	if fn != nil {
		return fn()
	}
	v, _ := any(won).(T)
	return v
}

// lotteryFixture overrides draws for tests.
type lotteryFixture struct {
	mu   sync.Mutex
	seq  []bool
	next int
	all  *bool
}

func (f *lotteryFixture) draw(normal func() bool) bool {
	if f.all != nil {
		return *f.all
	}
	f.mu.Lock()
	if f.next < len(f.seq) {
		v := f.seq[f.next]
		f.next++
		f.mu.Unlock()
		return v
	}
	f.mu.Unlock()
	return normal()
}

var lotteryFactory atomic.Pointer[lotteryFixture]

func setLotteryFixture(t TB, f *lotteryFixture) {
	t.Helper()
	prev := lotteryFactory.Swap(f)
	t.Cleanup(func() { lotteryFactory.Store(prev) })
}

// AlwaysWin makes every lottery win until the test ends.
func AlwaysWin(t TB) {
	t.Helper()
	won := true
	setLotteryFixture(t, &lotteryFixture{all: &won})
}

// AlwaysLose makes every lottery lose until the test ends.
func AlwaysLose(t TB) {
	t.Helper()
	lost := false
	setLotteryFixture(t, &lotteryFixture{all: &lost})
}

// FixLottery makes the next draws (across all lotteries) return seq in
// order; later draws are random again. It lasts until the test ends.
func FixLottery(t TB, seq ...bool) {
	t.Helper()
	setLotteryFixture(t, &lotteryFixture{seq: seq})
}
