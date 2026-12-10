// Package katana is the runtime of Katana, Golara's template engine
// (the source framework's Blade, compiled to Go). Templates under
// resources/views are compiled by golara gen views (package
// katana/compiler) into Go functions of the form
//
//	func PostsShow(w *katana.Writer, d PostsShowData) error
//
// that write to a [Writer]. This package holds what that generated code
// calls: the writer and its escaping ([Escape], [Unescaped]), the trusted
// [HTML] type, the $loop variable ([Loop]), the @empty/@isset helpers and
// what components receive: the attribute bag ([Attributes]), slots
// ([Slot]) and [Component], which every component's data embeds.
//
// Echoed values are converted the Go way: strings as they are, numbers
// with strconv (floats without an exponent below 1e21), bools as
// "true"/"false", errors by Error(), fmt.Stringers by String(). Where
// Go's defaults would be wrong in a page, echoes differ from fmt: nil
// (including a nil pointer, map, slice or interface) prints nothing;
// pointers to strings, numbers, bools and times print what they point
// to; driver.Valuer values such as sql.Null[T] print their value, or
// nothing when null; time.Time prints as 2006-01-02 15:04:05
// ([DateTimeLayout]). [HTML], [Htmlable] and [Renderer] values are written without
// escaping, as the source framework's e() leaves Htmlable values alone.
package katana
