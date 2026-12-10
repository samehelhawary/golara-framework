// Package concurrency runs work concurrently and defers work until after
// the response, the port of the source framework's Concurrency component.
//
// The source framework forks PHP processes to run closures in parallel;
// Go runs them on goroutines, so there are no drivers (the process and
// fork drivers are not ported) and results need no serialization:
//
//	users, orders, err := concurrency.Run2(ctx, fetchUsers, fetchOrders)
//	results, err := concurrency.Run(ctx, task1, task2, task3) // same result type, in order
//	err := concurrency.All(ctx, 8, tasks...)                   // at most 8 at a time
//	out, err := concurrency.Map(ctx, 8, ids, load)             // bounded map over a slice
//	concurrency.Defer(ctx, sendMetrics)                        // after the response
//
// Every task receives a ctx derived from the caller's, so the values in
// ctx (request data, ctxdata, the container scope) reach the tasks, as
// the source framework propagates its Context. The first error cancels
// the ctx of the other tasks and is returned; a panic in a task becomes a
// *errors.PanicError. WithSync makes the functions run tasks one after
// another, in order, which some tests need.
package concurrency
