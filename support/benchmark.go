package support

import (
	"runtime"
	"time"
)

// Measure runs fn iterations times (at least once) and returns the average
// duration. A garbage collection runs before each iteration so earlier
// garbage does not skew the timing. Use testing.B for real benchmarks; this
// is for quick measurements in running code.
func Measure(fn func(), iterations int) time.Duration {
	iterations = max(iterations, 1)
	var total time.Duration
	for range iterations {
		runtime.GC()
		start := time.Now()
		fn()
		total += time.Since(start)
	}
	return total / time.Duration(iterations)
}

// MeasureAll runs [Measure] for each named function.
func MeasureAll(fns map[string]func(), iterations int) map[string]time.Duration {
	out := make(map[string]time.Duration, len(fns))
	for name, fn := range fns {
		out[name] = Measure(fn, iterations)
	}
	return out
}

// MeasureValue runs fn once and returns its result and how long it took.
func MeasureValue[T any](fn func() T) (T, time.Duration) {
	runtime.GC()
	start := time.Now()
	v := fn()
	return v, time.Since(start)
}
