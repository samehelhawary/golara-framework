package dbrule

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/validation"
)

// Resolver returns a database connection by name ("" is the default). A
// *database.Manager is one.
type Resolver interface {
	Connection(name ...string) (*database.Connection, error)
}

// Verifier is the database presence verifier, the source framework's
// DatabasePresenceVerifier. Queries read from the write connection, as in
// the source, so a record written earlier in the request is seen.
type Verifier struct {
	db Resolver
}

var _ validation.PresenceVerifier = (*Verifier)(nil)

// NewVerifier returns a verifier over the connections of db. A query
// whose context carries a database manager (database.WithManager, set for
// each application's requests and tests) uses that manager instead, so
// applications in one process, such as parallel tests, check their own
// databases.
func NewVerifier(db Resolver) *Verifier { return &Verifier{db: db} }

// GetCount counts the records whose column equals the value, excluding
// the ignored id and applying the extra conditions.
func (v *Verifier) GetCount(ctx context.Context, q validation.PresenceQuery) (int64, error) {
	b, err := v.table(ctx, q)
	if err != nil {
		return 0, err
	}
	b.Where(prepareColumn(b, q.Column), "=", prepareValue(q.Value))
	if q.ExcludeID != nil && q.ExcludeID != "NULL" {
		idColumn := q.IDColumn
		if idColumn == "" {
			idColumn = "id"
		}
		b.Where(idColumn, "<>", q.ExcludeID)
	}
	if err := addConditions(b, q.Extra); err != nil {
		return 0, err
	}
	return b.Count(ctx)
}

// GetMultiCount counts the distinct column values among the values.
func (v *Verifier) GetMultiCount(ctx context.Context, q validation.PresenceQuery) (int64, error) {
	b, err := v.table(ctx, q)
	if err != nil {
		return 0, err
	}
	column := prepareColumn(b, q.Column)
	values := make([]any, len(q.Values))
	for i, x := range q.Values {
		values[i] = prepareValue(x)
	}
	b.WhereIn(column, values)
	if err := addConditions(b, q.Extra); err != nil {
		return 0, err
	}
	return b.Distinct().Count(ctx, column)
}

func (v *Verifier) table(ctx context.Context, q validation.PresenceQuery) (*query.Builder, error) {
	var db = v.db
	if m, ok := database.ManagerIn(ctx); ok {
		db = m
	}
	var (
		conn *database.Connection
		err  error
	)
	if q.Connection == "" {
		conn, err = db.Connection()
	} else {
		conn, err = db.Connection(q.Connection)
	}
	if err != nil {
		return nil, err
	}
	return query.Table(conn, q.Table).UseWriteConnection(), nil
}

// prepareColumn casts JSON columns to text on SQLite, so they compare with
// string values, as the source framework does.
func prepareColumn(b *query.Builder, column string) any {
	if !strings.Contains(column, "->") {
		return column
	}
	if _, ok := b.Grammar().(query.SQLiteGrammar); !ok {
		return column
	}
	return query.Raw("cast(" + query.NewCompiler(b.Grammar(), b.Connection().TablePrefix()).Wrap(column) + " as text)")
}

// prepareValue compares integers and booleans as strings, as the source
// framework does ("0", "1", "7").
func prepareValue(v any) any {
	switch t := v.(type) {
	case bool:
		if t {
			return "1"
		}
		return "0"
	case int:
		return strconv.Itoa(t)
	case int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(t)
	}
	return v
}

// addConditions applies the extra conditions in order. Callbacks run in a
// nested where, as in the source framework.
func addConditions(b *query.Builder, conds []validation.Condition) error {
	for _, c := range conds {
		if c.Query != nil {
			fn, ok := c.Query.(func(*query.Builder))
			if !ok {
				return fmt.Errorf("dbrule: unsupported query callback %T", c.Query)
			}
			b.Where(fn)
			continue
		}
		switch c.Operator {
		case validation.OpNull:
			b.WhereNull(c.Column)
		case validation.OpNotNull:
			b.WhereNotNull(c.Column)
		case validation.OpNotEqual:
			b.Where(c.Column, "!=", c.Value)
		case validation.OpIn:
			b.WhereIn(c.Column, c.Values)
		case validation.OpNotIn:
			b.WhereNotIn(c.Column, c.Values)
		case validation.OpEqual, "":
			b.Where(c.Column, c.Value)
		default:
			return fmt.Errorf("dbrule: unsupported operator %q", c.Operator)
		}
	}
	return nil
}
