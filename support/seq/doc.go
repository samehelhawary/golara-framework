// Package seq provides lazy adapters over iter.Seq and iter.Seq2, the Go
// counterpart of the source framework's LazyCollection.
//
// Every function takes a sequence and returns a new one, or consumes it.
// Adapters pull from their source only as far as the consumer asks: a chain
// such as
//
//	firstTen := seq.Collect(seq.Take(seq.Filter(seq.Lines(r), isMatch), 10))
//
// reads only until ten matching lines are found, however large r is. When a
// consumer stops early (its yield returns false, or a range loop breaks),
// every adapter stops pulling at once.
//
// Sequences are not cached: ranging over the same sequence twice runs its
// source twice. Use [Remember] to cache, or [Collect] to materialize.
//
// Operations that need the whole input (sorting, reversing, shuffling,
// grouping) are not offered lazily. [Collect] the sequence and use
// support/collection instead.
//
// Adapters that wait or read the time ([Throttle], [WithHeartbeat],
// [TakeUntilTimeout]) take a context. They read the clock from it through
// chrono.Now and sleep through support.Sleep, so tests can fake both.
package seq
