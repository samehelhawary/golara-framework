package query

import "errors"

func init() {
	RegisterGrammar("mariadb", MariaDBGrammar{}, MariaDBProcessor{})
}

// MariaDBGrammar compiles queries for MariaDB. It is the MySQL grammar
// with MariaDB's JSON functions, vector search and "returning".
type MariaDBGrammar struct {
	MySQLGrammar
}

var _ Grammar = MariaDBGrammar{}

// ErrInsertOrIgnoreReturningUnique is recorded when MariaDB is asked for
// an insert-or-ignore-returning on specific unique columns.
var ErrInsertOrIgnoreReturningUnique = errors.New("query: this database engine does not support unique columns for insert or ignore with returning")

// CompileInsertOrIgnoreReturning compiles "insert ignore ... returning".
// MariaDB ignores every conflict, so unique columns cannot be named.
func (MariaDBGrammar) CompileInsertOrIgnoreReturning(c *Compiler, b *Builder, rows []Row, returning, uniqueBy []any) string {
	if uniqueBy != nil {
		c.Fail(ErrInsertOrIgnoreReturningUnique)
		return ""
	}
	return c.G.CompileInsertOrIgnore(c, b, rows) + " returning " + c.Columnize(returning)
}

// CompileJoinLateral fails: MariaDB has no lateral joins.
func (MariaDBGrammar) CompileJoinLateral(c *Compiler, _ *JoinClause, _ string) string {
	c.Fail(unsupported("lateral joins"))
	return ""
}

// CompileJSONValueCast compiles "json_query(value, '$')".
func (MariaDBGrammar) CompileJSONValueCast(value string) string {
	return "json_query(" + value + ", '$')"
}

// CompileThreadCount counts the open connections.
func (MariaDBGrammar) CompileThreadCount() string {
	return "select variable_value as `Value` from information_schema.global_status where variable_name = 'THREADS_CONNECTED'"
}

// CompileVectorDistanceExpression compiles the cosine distance to the
// vector bound as JSON text.
func (MariaDBGrammar) CompileVectorDistanceExpression(c *Compiler, column any) string {
	return "vec_distance_cosine(" + c.Wrap(column) + ", vec_fromtext(?))"
}

// SupportsVectorDistance reports true.
func (MariaDBGrammar) SupportsVectorDistance() bool { return true }

// UseLegacyGroupLimit reports false: MariaDB has window functions.
func (MariaDBGrammar) UseLegacyGroupLimit(*Builder) bool { return false }

// WrapJSONSelector compiles "json_value(field, path)".
func (MariaDBGrammar) WrapJSONSelector(c *Compiler, value string) string {
	field, path := WrapJSONFieldAndPath(c, value)
	return "json_value(" + field + path + ")"
}
