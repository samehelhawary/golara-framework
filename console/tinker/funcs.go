package tinker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/expr"
)

// funcDoc is a console function and its one-line documentation.
type funcDoc struct {
	name string
	fn   expr.Func
	doc  string
}

// defaultLimit is the number of rows rows() returns without a limit.
const defaultLimit = 100

// errArgs is wrapped by the errors of functions called with wrong
// arguments.
var errArgs = errors.New("wrong arguments")

func argErr(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{errArgs}, a...)...)
}

func (s *session) builtinFuncs() []funcDoc {
	return []funcDoc{
		{"config", s.fnConfig, "config(key, default?): a configuration value, such as config(\"app.name\")"},
		{"app_name", s.fnAppName, "app_name(): the application name"},
		{"environment", s.fnEnvironment, "environment(): the environment name"},
		{"env_is", s.fnEnvIs, "env_is(patterns…): whether the environment matches one of the patterns (* wildcards)"},
		{"version", s.fnVersion, "version(): the framework version"},
		{"db", s.fnDB, "db(name): the database connection name, to pass first to the database functions"},
		{"use", s.fnUse, "use(name?): make name the session's connection; use() returns the current one"},
		{"sql", s.fnSQL, "sql(db?, query, args…): run a select; a list of rows"},
		{"sql_one", s.fnSQLOne, "sql_one(db?, query, args…): the first row of a select, or null"},
		{"exec", s.fnExec, "exec(db?, statement, args…): run a statement; the number of affected rows"},
		{"rows", s.fnRows, "rows(db?, table, where?, limit?): the rows of table matching where (a map), at most limit (100; 0 for all)"},
		{"first", s.fnFirst, "first(db?, table, where?): the first row matching where, or null"},
		{"find", s.fnFind, "find(db?, table, id): the row whose id is id, or null"},
		{"count", s.fnCount, "count(db?, table, where?): the number of rows; count(list) is the length of a list"},
		{"tables", s.fnTables, "tables(db?): the table names"},
		{"columns", s.fnColumns, "columns(db?, table): the columns of table"},
		{"routes", s.fnRoutes, "routes(): the registered routes"},
		{"cache_get", s.fnCacheGet, "cache_get(key): the value in the default cache store, or null"},
		{"cache_put", s.fnCachePut, "cache_put(key, value, seconds?): store a value (forever without seconds)"},
		{"cache_forget", s.fnCacheForget, "cache_forget(key): remove a value; whether it existed"},
	}
}

func (s *session) appName() string {
	if cfg := s.app.Config(); cfg != nil {
		if name := config.Get[string](cfg, "app.name"); name != "" {
			return name
		}
	}
	return "Golara"
}

func (s *session) fnConfig(_ context.Context, args []any) (any, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, argErr("config takes a key and an optional default")
	}
	cfg := s.app.Config()
	key := expr.ToString(args[0])
	if cfg == nil || !cfg.Has(key) {
		if len(args) == 2 {
			return args[1], nil
		}
		return nil, nil
	}
	return plain(cfg.Get(key))
}

// plain makes a configuration value readable by expressions: typed
// configuration structs become maps through their JSON form.
func plain(v any) (any, error) {
	switch v.(type) {
	case nil, string, bool, int, int64, float64, []any, map[string]any, []string, map[string]string:
		return v, nil
	}
	if isScalar(v) {
		return v, nil
	}
	return katana.ToData(v)
}

func (s *session) fnAppName(_ context.Context, args []any) (any, error) {
	if len(args) != 0 {
		return nil, argErr("app_name takes no arguments")
	}
	return s.appName(), nil
}

func (s *session) fnEnvironment(_ context.Context, args []any) (any, error) {
	if len(args) != 0 {
		return nil, argErr("environment takes no arguments")
	}
	return s.app.Environment(), nil
}

func (s *session) fnEnvIs(_ context.Context, args []any) (any, error) {
	if len(args) == 0 {
		return nil, argErr("env_is takes one or more environment names")
	}
	patterns := make([]string, len(args))
	for i, a := range args {
		patterns[i] = expr.ToString(a)
	}
	return s.app.IsEnvironment(patterns...), nil
}

func (s *session) fnVersion(_ context.Context, args []any) (any, error) {
	if len(args) != 0 {
		return nil, argErr("version takes no arguments")
	}
	return s.app.Version(), nil
}

// connRef is a database connection selected with db(name).
type connRef struct{ name string }

// String returns db(name).
func (c connRef) String() string { return "db(" + c.name + ")" }

// MarshalJSON encodes the connection as its name.
func (c connRef) MarshalJSON() ([]byte, error) { return mustJSON(c.String()), nil }

// connection returns the connection name ("" for the session's one).
func (s *session) connection(name string) (*database.Connection, error) {
	m := s.app.DB()
	if m == nil {
		return nil, errors.New("the application has no database")
	}
	if name == "" {
		name = s.conn
	}
	if name == "" {
		return m.Connection()
	}
	return m.Connection(name)
}

// connArgs splits an optional leading db(name) off args.
func (s *session) connArgs(args []any) (*database.Connection, []any, error) {
	name := ""
	if len(args) > 0 {
		if c, ok := args[0].(connRef); ok {
			name, args = c.name, args[1:]
		}
	}
	c, err := s.connection(name)
	return c, args, err
}

func (s *session) fnDB(_ context.Context, args []any) (any, error) {
	if len(args) != 1 {
		return nil, argErr("db takes a connection name")
	}
	name := expr.ToString(args[0])
	if _, err := s.connection(name); err != nil {
		return nil, err
	}
	return connRef{name: name}, nil
}

func (s *session) fnUse(_ context.Context, args []any) (any, error) {
	switch len(args) {
	case 0:
		c, err := s.connection("")
		if err != nil {
			return nil, err
		}
		return c.Name(), nil
	case 1:
		name := expr.ToString(args[0])
		if c, ok := args[0].(connRef); ok {
			name = c.name
		}
		if _, err := s.connection(name); err != nil {
			return nil, err
		}
		s.conn = name
		return name, nil
	}
	return nil, argErr("use takes a connection name")
}

// statement splits the arguments of sql, sql_one and exec.
func (s *session) statement(fn string, args []any) (*database.Connection, string, []any, error) {
	c, args, err := s.connArgs(args)
	if err != nil {
		return nil, "", nil, err
	}
	if len(args) == 0 {
		return nil, "", nil, argErr("%s takes a statement and its bindings", fn)
	}
	q, ok := args[0].(string)
	if !ok {
		return nil, "", nil, argErr("the statement of %s must be a string", fn)
	}
	return c, q, args[1:], nil
}

func rowList(recs []database.Record) []any {
	out := make([]any, len(recs))
	for i, r := range recs {
		out[i] = newRow(r)
	}
	return out
}

func (s *session) fnSQL(ctx context.Context, args []any) (any, error) {
	c, q, bindings, err := s.statement("sql", args)
	if err != nil {
		return nil, err
	}
	recs, err := c.Select(ctx, q, bindings...)
	if err != nil {
		return nil, err
	}
	return rowList(recs), nil
}

func (s *session) fnSQLOne(ctx context.Context, args []any) (any, error) {
	c, q, bindings, err := s.statement("sql_one", args)
	if err != nil {
		return nil, err
	}
	r, ok, err := c.SelectOne(ctx, q, bindings...)
	if err != nil || !ok {
		return nil, err
	}
	return newRow(r), nil
}

func (s *session) fnExec(ctx context.Context, args []any) (any, error) {
	c, q, bindings, err := s.statement("exec", args)
	if err != nil {
		return nil, err
	}
	return c.AffectingStatement(ctx, q, bindings...)
}

// table splits the connection and the table name off args.
func (s *session) table(fn string, args []any) (*query.Builder, []any, error) {
	c, args, err := s.connArgs(args)
	if err != nil {
		return nil, nil, err
	}
	if len(args) == 0 {
		return nil, nil, argErr("%s takes a table name", fn)
	}
	name, ok := args[0].(string)
	if !ok || name == "" {
		return nil, nil, argErr("the table of %s must be a string", fn)
	}
	return query.Table(c, name), args[1:], nil
}

// where adds the conditions of a map to b.
func where(b *query.Builder, v any) (*query.Builder, error) {
	conds, err := conditions(v)
	if err != nil || len(conds) == 0 {
		return b, err
	}
	return b.Where(conds), nil
}

// conditions returns the column => value conditions of a where map; nil
// is no conditions.
func conditions(v any) (map[string]any, error) {
	conds := map[string]any{}
	switch m := v.(type) {
	case nil:
		return nil, nil
	case row:
		for k, val := range m.vals {
			conds[k] = val
		}
	default:
		if !isMap(v) {
			return nil, argErr("where must be a map of column => value, got %s", display(v, ""))
		}
		_ = expr.Iterate(v, func(k, val any) error {
			conds[expr.ToString(k)] = val
			return nil
		})
	}
	return conds, nil
}

func isMap(v any) bool {
	switch v.(type) {
	case map[string]any, map[string]string, map[string]int, map[string]float64, map[string]bool:
		return true
	}
	return false
}

func (s *session) fnRows(ctx context.Context, args []any) (any, error) {
	b, args, err := s.table("rows", args)
	if err != nil {
		return nil, err
	}
	if len(args) > 2 {
		return nil, argErr("rows takes a table, a where map and a limit")
	}
	limit := defaultLimit
	if len(args) > 0 {
		if b, err = where(b, args[0]); err != nil {
			return nil, err
		}
	}
	if len(args) > 1 {
		n, ok := expr.ToInt(args[1])
		if !ok || n < 0 {
			return nil, argErr("the limit must be a number of rows")
		}
		limit = n
	}
	if limit > 0 {
		b = b.Limit(limit)
	}
	recs, err := b.Get(ctx)
	if err != nil {
		return nil, err
	}
	return rowList(recs), nil
}

func (s *session) fnFirst(ctx context.Context, args []any) (any, error) {
	b, args, err := s.table("first", args)
	if err != nil {
		return nil, err
	}
	if len(args) > 1 {
		return nil, argErr("first takes a table and a where map")
	}
	if len(args) == 1 {
		if b, err = where(b, args[0]); err != nil {
			return nil, err
		}
	}
	r, ok, err := b.First(ctx)
	if err != nil || !ok {
		return nil, err
	}
	return newRow(r), nil
}

func (s *session) fnFind(ctx context.Context, args []any) (any, error) {
	b, args, err := s.table("find", args)
	if err != nil {
		return nil, err
	}
	if len(args) != 1 {
		return nil, argErr("find takes a table and an id")
	}
	r, ok, err := b.Find(ctx, args[0])
	if err != nil || !ok {
		return nil, err
	}
	return newRow(r), nil
}

func (s *session) fnCount(ctx context.Context, args []any) (any, error) {
	if len(args) > 0 {
		_, isConn := args[0].(connRef)
		if _, isTable := args[0].(string); !isConn && !isTable {
			// count(list): the template function.
			f, _ := expr.Builtin("count")
			return f(ctx, args)
		}
	}
	b, args, err := s.table("count", args)
	if err != nil {
		return nil, err
	}
	if len(args) > 1 {
		return nil, argErr("count takes a table and a where map")
	}
	if len(args) == 1 {
		if b, err = where(b, args[0]); err != nil {
			return nil, err
		}
	}
	n, err := b.Count(ctx)
	if err != nil {
		return nil, err
	}
	return int(n), nil
}

func (s *session) fnTables(ctx context.Context, args []any) (any, error) {
	c, args, err := s.connArgs(args)
	if err != nil {
		return nil, err
	}
	if len(args) != 0 {
		return nil, argErr("tables takes only a connection")
	}
	names, err := schema.For(c).GetTableListing(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(names))
	for i, n := range names {
		out[i] = n
	}
	return out, nil
}

func (s *session) fnColumns(ctx context.Context, args []any) (any, error) {
	c, args, err := s.connArgs(args)
	if err != nil {
		return nil, err
	}
	if len(args) != 1 {
		return nil, argErr("columns takes a table name")
	}
	cols, err := schema.For(c).GetColumns(ctx, expr.ToString(args[0]))
	if err != nil {
		return nil, err
	}
	out := make([]any, len(cols))
	for i, col := range cols {
		var def any
		if col.Default != nil {
			def = *col.Default
		}
		out[i] = row{
			cols: []string{"name", "type", "nullable", "default", "auto_increment"},
			vals: map[string]any{
				"name": col.Name, "type": col.Type, "nullable": col.Nullable,
				"default": def, "auto_increment": col.AutoIncrement,
			},
		}
	}
	return out, nil
}

func (s *session) fnRoutes(_ context.Context, args []any) (any, error) {
	if len(args) != 0 {
		return nil, argErr("routes takes no arguments")
	}
	r := s.app.Router()
	if r == nil {
		return []any{}, nil
	}
	routes := r.Routes()
	out := make([]any, len(routes))
	for i, rt := range routes {
		action := rt.Action()
		if action == "" {
			action = "Closure"
		}
		out[i] = row{
			cols: []string{"method", "uri", "name", "action"},
			vals: map[string]any{
				"method": strings.Join(rt.Methods(), "|"), "uri": rt.URI(),
				"name": rt.Name(), "action": action,
			},
		}
	}
	return out, nil
}

func (s *session) store() (*cache.Repository, error) {
	m := s.app.Cache()
	if m == nil {
		return nil, errors.New("the application has no cache")
	}
	return m.Repository()
}

func (s *session) fnCacheGet(ctx context.Context, args []any) (any, error) {
	if len(args) != 1 {
		return nil, argErr("cache_get takes a key")
	}
	r, err := s.store()
	if err != nil {
		return nil, err
	}
	v, _, err := cache.Get[any](ctx, r, expr.ToString(args[0]))
	return v, err
}

func (s *session) fnCachePut(ctx context.Context, args []any) (any, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, argErr("cache_put takes a key, a value and optional seconds")
	}
	r, err := s.store()
	if err != nil {
		return nil, err
	}
	key := expr.ToString(args[0])
	if len(args) == 3 {
		secs, ok := expr.ToInt(args[2])
		if !ok || secs <= 0 {
			return nil, argErr("the seconds must be a positive number")
		}
		err = cache.Put(ctx, r, key, args[1], time.Duration(secs)*time.Second)
	} else {
		err = cache.Forever(ctx, r, key, args[1])
	}
	if err != nil {
		return nil, err
	}
	return true, nil
}

func (s *session) fnCacheForget(ctx context.Context, args []any) (any, error) {
	if len(args) != 1 {
		return nil, argErr("cache_forget takes a key")
	}
	r, err := s.store()
	if err != nil {
		return nil, err
	}
	return r.Forget(ctx, expr.ToString(args[0]))
}
