package seq

import (
	"iter"
	"runtime"
)

// Remembered caches the items of a sequence as they are first pulled, so
// later iterations replay them instead of running the source again. Create
// one with [Remember].
//
// A Remembered is for use by one goroutine at a time. Several iterations
// may be in progress at once, interleaved, as with iter.Pull.
type Remembered[T any] struct {
	st *rememberState[T]
}

type rememberState[T any] struct {
	src   iter.Seq[T]
	cache []T
	next  func() (T, bool)
	stop  func()
	done  bool
}

// Remember wraps s so each item is pulled from it at most once. Nothing is
// pulled until the first iteration. If iteration never reaches the end of
// s, call Stop to release the paused source; otherwise it is released when
// the Remembered becomes unreachable.
func Remember[T any](s iter.Seq[T]) *Remembered[T] {
	st := &rememberState[T]{src: s}
	r := &Remembered[T]{st: st}
	runtime.AddCleanup(r, func(st *rememberState[T]) { st.release() }, st)
	return r
}

// All returns a sequence over the remembered items, pulling new ones from
// the source only when the cache runs out.
func (r *Remembered[T]) All() iter.Seq[T] {
	st := r.st
	return func(yield func(T) bool) {
		for i := 0; ; i++ {
			if i < len(st.cache) {
				if !yield(st.cache[i]) {
					return
				}
				continue
			}
			v, ok := st.pull()
			if !ok || !yield(v) {
				return
			}
		}
	}
}

// Stop releases the source when it has not been read to the end. Items
// already cached stay available.
func (r *Remembered[T]) Stop() { r.st.release() }

func (st *rememberState[T]) pull() (T, bool) {
	var zero T
	if st.done {
		return zero, false
	}
	if st.next == nil {
		st.next, st.stop = iter.Pull(st.src)
	}
	v, ok := st.next()
	if !ok {
		st.release()
		return zero, false
	}
	st.cache = append(st.cache, v)
	return v, true
}

func (st *rememberState[T]) release() {
	st.done = true
	if st.stop != nil {
		st.stop()
		st.stop, st.next = nil, nil
	}
}
