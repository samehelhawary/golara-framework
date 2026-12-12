// Package translation translates language keys, the equivalent of the
// source framework's Translation component: the Translator (__(), trans(),
// trans_choice()), file and in-memory loaders, and plural selection.
//
//	tr := translation.MustNew(translation.NewFileLoader(translation.DefaultLang(), os.DirFS("lang")), "en",
//		translation.WithFallback("en"))
//	tr.Get(ctx, "validation.required", translation.Args{"attribute": "title"})
//	tr.Choice(ctx, "messages.apples", 5, nil)
//
// Keys are "group.item" (lines from "{locale}/{group}.json"),
// "namespace::group.item" (a package's lines), or any text looked up in the
// "{locale}.json" strings file first. A missing translation returns the key.
//
// Placeholders ":name", ":Name" and ":NAME" take Args values as they are,
// with the first letter upper-cased, or upper-cased. TagFunc values replace
// "<tag>...</tag>" pairs.
//
// The locale comes from the explicit argument, then the context
// (WithLocale, set per request by middleware), then the translator default;
// missing lines fall back to the fallback locale.
//
// A Translator is safe for concurrent use. Catalogs load lazily, once; a
// lookup without replacements does not allocate.
//
// The package-level functions (T, Choice) use a default translator set with
// SetDefault, the equivalent of the source framework's facade. They are
// process-wide state: tests that change the default must not run in
// parallel.
package translation
