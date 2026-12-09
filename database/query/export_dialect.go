package query

// Helpers for grammars that live outside this package (contrib dialects).
// They expose shared compile steps that a dialect reorders or wraps.

// CompileUnions compiles the unions of b with their order, limit and
// offset, as BaseGrammar.CompileSelect appends them to the main query.
func CompileUnions(c *Compiler, b *Builder) string { return compileUnions(c, b) }

// Concatenate joins the non-empty segments with single spaces.
func Concatenate(segments []string) string { return concatenate(segments) }

// AppendFlat appends v to out, expanding BindingLists and slices (but not
// []byte), as the update binding preparation does.
func AppendFlat(out []any, v any) []any { return appendFlat(out, v) }

// IsExpression reports whether v is a raw expression (an Expression, a
// *Expression or a GrammarExpression).
func IsExpression(v any) bool { return isExpression(v) }
