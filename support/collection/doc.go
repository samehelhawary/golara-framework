// Package collection provides Collection[T], a fluent wrapper around a slice,
// and KeyedCollection[K, V], an insertion-ordered keyed collection. They are
// the Go form of the source framework's Collection class.
//
// # Methods and functions
//
// Operations that keep the element type are methods, so they chain:
//
//	active := collection.From(users).
//		Filter(func(u User) bool { return u.Active }).
//		SortFunc(func(a, b User) int { return cmp.Compare(a.Name, b.Name) }).
//		Take(10)
//
// Go methods cannot declare their own type parameters, so operations that
// change the element type (Map, GroupBy, KeyBy, Reduce, Zip, …) or need a
// stricter constraint (comparable for Contains, Unique and Diff; cmp.Ordered
// for Sort, Min and Max; numeric for Sum and Avg) are package functions:
//
//	names := collection.Map(active, func(u User) string { return u.Name })
//	byRole := collection.GroupBy(active, func(u User) string { return u.Role })
//
// Many methods also have a Func form that takes an equality or comparison
// function, for element types that are not comparable or ordered.
//
// # Keys
//
// A Collection is a list: its keys are the indexes 0..n-1, and operations that
// remove elements reindex the result. In the source framework many operations
// preserve the original keys instead. When the keys matter, use the keyed
// results (GroupBy, KeyBy, MapWithKeys and friends return an *omap.Map) or a
// KeyedCollection.
//
// # Mutation
//
// Methods with a value receiver never change the collection; they return a
// new one that does not share its backing array. The few methods that mutate
// in the source framework (Push, Prepend, Pop, Shift, Put, Forget, Pull,
// Splice, Transform) have a pointer receiver and change the collection in
// place. A Collection is not safe for concurrent mutation.
//
// The zero value is an empty collection ready to use.
package collection
