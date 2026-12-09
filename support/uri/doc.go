// Package uri provides an immutable, fluent URI value.
//
// A [URI] keeps each component in its raw (percent-encoded) form, so a parsed
// URI prints back exactly as given apart from encoding characters that are not
// allowed in their component. Every With* method returns a new value and
// leaves the receiver untouched:
//
//	u := uri.Of("https://example.com/docs").
//		WithQuery(uri.Q("page", 2, "tags", []string{"a", "b"})).
//		WithFragment("intro")
//	u.String() // https://example.com/docs?page=2&tags%5B0%5D=a&tags%5B1%5D=b#intro
//	u.Decode() // https://example.com/docs?page=2&tags[0]=a&tags[1]=b#intro
//
// Query strings use the bracket notation of the source framework ("a[b]=1",
// "list[]=x") in both directions. Keys given to the query methods are dot
// paths: "filter.name" addresses filter[name].
package uri
