package katana

// Bool writes "true" or "false" by v's truthiness, the opposite of
// [Empty] (the template's @bool(v), for JavaScript and Alpine.js
// attributes).
func Bool[T any](w *Writer, v T) {
	if Empty(v) {
		w.Raw("false")
	} else {
		w.Raw("true")
	}
}
