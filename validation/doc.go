// Package validation validates JSON-like data (request input, decoded JSON,
// maps) against compiled rule sets, the equivalent of the source framework's
// validator.
//
// Rules are compiled once, typically at package level, and validated many
// times:
//
//	var storePost = validation.Rules{
//		"title":  "required|string|max:255",
//		"tags":   "array|max:5",
//		"tags.*": "string|distinct",
//	}.MustCompile()
//
//	res := storePost.Validate(ctx, validation.FromRequest(c))
//	if res.Fails() { ... }
//	data := res.Validated()
//
// Rule strings use the source framework's syntax ("rule:arg1,arg2",
// separated by "|"). Lists mix rule strings, custom Rule objects, closures,
// When (conditional rules) and ForEach (rules built per value). Wildcards
// ("items.*.name") are expanded by walking the data, with the same
// attributes the source framework produces. A Rules map compiles in sorted
// key order; use RuleList when the order of failures matters.
//
// Built-in rules are registered with registerRule; Extend and ExtendImplicit add
// custom string rules. Messages, the MessageBag and form requests are built
// on the Result's failures.
package validation
