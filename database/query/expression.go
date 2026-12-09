package query

import (
	"github.com/samehelhawary/golara-framework/database"
)

// Expression is a raw SQL fragment inserted as is, without quoting or
// binding. It is the database package's Expression.
type Expression = database.Expression

// Raw returns an Expression holding sql.
func Raw(sql string) Expression { return database.Raw(sql) }

// GrammarExpression is an expression whose SQL depends on the grammar that
// compiles it (the source framework's Expression contract).
type GrammarExpression interface {
	Value(g Grammar) string
}

// ConditionExpression is an expression that is a complete condition. Where
// and Having insert it as the whole clause.
type ConditionExpression interface {
	GrammarExpression
	IsCondition() bool
}

// Subquery is anything that can stand in for a query builder: a *Builder,
// or a higher-level builder (such as a Strata query) that exposes one.
type Subquery interface {
	ToBase() *Builder
}

// Alias pairs a subquery with the alias it is selected as. Pass it to
// Select or AddSelect: Select("id", query.As(sub, "latest")).
type Alias struct {
	Query any
	As    string
}

// As returns an Alias of q (a *Builder, a Subquery or a func(*Builder)).
func As(q any, alias string) Alias { return Alias{Query: q, As: alias} }

// isExpression reports whether v is a raw expression.
func isExpression(v any) bool {
	switch v.(type) {
	case Expression, *Expression, GrammarExpression:
		return true
	}
	return false
}

// expressionValue returns the SQL of an expression value.
func expressionValue(g Grammar, v any) (string, bool) {
	switch x := v.(type) {
	case Expression:
		return x.SQL, true
	case *Expression:
		return x.SQL, true
	case GrammarExpression:
		return x.Value(g), true
	}
	return "", false
}

// isQueryable reports whether v can be compiled as a subquery.
func isQueryable(v any) bool {
	switch v.(type) {
	case *Builder, func(*Builder), Subquery:
		return true
	}
	return false
}
