package query

// JoinClause is one join of a query. It embeds the builder that holds the
// join conditions, so Where and its variants work on it as well as On.
type JoinClause struct {
	*Builder
}

// Type returns the join type: inner, left, right, cross, straight_join.
func (j *JoinClause) Type() string { return j.join.typ }

// Table returns the joined table (a name or an Expression).
func (j *JoinClause) Table() any { return j.join.table }

// Lateral reports whether the join is a lateral join.
func (j *JoinClause) Lateral() bool { return j.join.lateral }

// On adds a column comparison to the join: On("users.id", "=",
// "contacts.user_id") or On("users.id", "contacts.user_id"). A
// func(*JoinClause) first argument nests conditions in parentheses.
func (j *JoinClause) On(first any, args ...any) *JoinClause {
	return j.on(first, args, "and")
}

// OrOn adds an "or" column comparison to the join.
func (j *JoinClause) OrOn(first any, args ...any) *JoinClause {
	return j.on(first, args, "or")
}

func (j *JoinClause) on(first any, args []any, boolean string) *JoinClause {
	if fn, ok := first.(func(*JoinClause)); ok {
		nested := j.forNestedWhere()
		fn(&JoinClause{nested})
		j.AddNestedWhereQuery(nested, boolean)
		return j
	}
	j.whereColumn(first, args, boolean)
	return j
}

func (b *Builder) newJoinClause(typ string, table any) *JoinClause {
	jb := b.forSubQuery()
	jb.join = &joinInfo{typ: typ, table: table}
	return &JoinClause{jb}
}

// joinArgs splits (operator, second) arguments.
func joinArgs(args []any) (operator, second any) {
	switch len(args) {
	case 0:
		return nil, nil
	case 1:
		return args[0], nil
	default:
		return args[0], args[1]
	}
}

// JoinWith adds a join of the given type. first is a column or a
// func(*JoinClause); where compares first to a bound value instead of a
// column.
func (b *Builder) JoinWith(table, first, operator, second any, typ string, where bool) *Builder {
	j := b.newJoinClause(typ, table)
	if fn, ok := first.(func(*JoinClause)); ok {
		fn(j)
	} else if where {
		j.Where(first, operator, second)
	} else {
		j.On(first, operator, second)
	}
	if j.err != nil {
		b.fail(j.err)
	}
	b.q.Joins = append(b.q.Joins, j)
	b.addBindings(BindingJoin, j.Bindings())
	return b
}

// Join adds an inner join: Join("contacts", "users.id", "=",
// "contacts.user_id"), Join("contacts", "users.id", "contacts.user_id") or
// Join("contacts", func(j *query.JoinClause) {...}).
//
// A fourth argument after first sets the join type, as in Join("a", "a.id",
// "=", "b.id", "cross").
func (b *Builder) Join(table, first any, args ...any) *Builder {
	op, second := joinArgs(args)
	typ := "inner"
	if len(args) > 2 {
		s, ok := args[2].(string)
		if !ok {
			return b.failf("join type must be a string, got %T", args[2])
		}
		typ = s
	}
	return b.JoinWith(table, first, op, second, typ, false)
}

// JoinWhere adds an inner join whose condition compares first to a value.
func (b *Builder) JoinWhere(table, first any, operator string, second any) *Builder {
	return b.JoinWith(table, first, operator, second, "inner", true)
}

// JoinSub joins a subquery aliased as as. After operator and second, args
// may carry the join type and a where flag, as in JoinSub(sub, "s",
// "users.id", "=", 1, "inner", true).
func (b *Builder) JoinSub(q any, as string, first any, args ...any) *Builder {
	op, second := joinArgs(args)
	typ, where := "inner", false
	if len(args) > 2 {
		s, ok := args[2].(string)
		if !ok {
			return b.failf("join type must be a string, got %T", args[2])
		}
		typ = s
	}
	if len(args) > 3 {
		w, ok := args[3].(bool)
		if !ok {
			return b.failf("join where flag must be a bool, got %T", args[3])
		}
		where = w
	}
	return b.joinSub(q, as, first, op, second, typ, where)
}

func (b *Builder) joinSub(q any, as string, first, op, second any, typ string, where bool) *Builder {
	sub, bindings, err := b.createSub(q)
	if err != nil {
		return b.fail(err)
	}
	expr := Raw("(" + sub + ") as " + b.wrapTable(as))
	b.addBindings(BindingJoin, bindings)
	return b.JoinWith(expr, first, op, second, typ, where)
}

// JoinLateral adds a lateral join to a subquery (Postgres, MySQL 8+).
func (b *Builder) JoinLateral(q any, as string, typ ...string) *Builder {
	t := "inner"
	if len(typ) > 0 {
		t = typ[0]
	}
	sub, bindings, err := b.createSub(q)
	if err != nil {
		return b.fail(err)
	}
	expr := Raw("(" + sub + ") as " + b.wrapTable(as))
	b.addBindings(BindingJoin, bindings)
	j := b.newJoinClause(t, expr)
	j.join.lateral = true
	b.q.Joins = append(b.q.Joins, j)
	return b
}

// LeftJoinLateral adds a left lateral join.
func (b *Builder) LeftJoinLateral(q any, as string) *Builder { return b.JoinLateral(q, as, "left") }

// LeftJoin adds a left join.
func (b *Builder) LeftJoin(table, first any, args ...any) *Builder {
	op, second := joinArgs(args)
	return b.JoinWith(table, first, op, second, "left", false)
}

// LeftJoinWhere adds a left join comparing first to a value.
func (b *Builder) LeftJoinWhere(table, first any, operator string, second any) *Builder {
	return b.JoinWith(table, first, operator, second, "left", true)
}

// LeftJoinSub left-joins a subquery.
func (b *Builder) LeftJoinSub(q any, as string, first any, args ...any) *Builder {
	op, second := joinArgs(args)
	return b.joinSub(q, as, first, op, second, "left", false)
}

// RightJoin adds a right join.
func (b *Builder) RightJoin(table, first any, args ...any) *Builder {
	op, second := joinArgs(args)
	return b.JoinWith(table, first, op, second, "right", false)
}

// RightJoinWhere adds a right join comparing first to a value.
func (b *Builder) RightJoinWhere(table, first any, operator string, second any) *Builder {
	return b.JoinWith(table, first, operator, second, "right", true)
}

// RightJoinSub right-joins a subquery.
func (b *Builder) RightJoinSub(q any, as string, first any, args ...any) *Builder {
	op, second := joinArgs(args)
	return b.joinSub(q, as, first, op, second, "right", false)
}

// CrossJoin adds a cross join, with conditions when first is given.
func (b *Builder) CrossJoin(table any, args ...any) *Builder {
	if len(args) > 0 && args[0] != nil {
		op, second := joinArgs(args[1:])
		return b.JoinWith(table, args[0], op, second, "cross", false)
	}
	b.q.Joins = append(b.q.Joins, b.newJoinClause("cross", table))
	return b
}

// CrossJoinSub cross-joins a subquery.
func (b *Builder) CrossJoinSub(q any, as string) *Builder {
	sub, bindings, err := b.createSub(q)
	if err != nil {
		return b.fail(err)
	}
	expr := Raw("(" + sub + ") as " + b.wrapTable(as))
	b.addBindings(BindingJoin, bindings)
	b.q.Joins = append(b.q.Joins, b.newJoinClause("cross", expr))
	return b
}

// StraightJoin adds a straight join (MySQL).
func (b *Builder) StraightJoin(table, first any, args ...any) *Builder {
	op, second := joinArgs(args)
	return b.JoinWith(table, first, op, second, "straight_join", false)
}

// StraightJoinWhere adds a straight join comparing first to a value.
func (b *Builder) StraightJoinWhere(table, first any, operator string, second any) *Builder {
	return b.JoinWith(table, first, operator, second, "straight_join", true)
}

// StraightJoinSub straight-joins a subquery.
func (b *Builder) StraightJoinSub(q any, as string, first any, args ...any) *Builder {
	op, second := joinArgs(args)
	return b.joinSub(q, as, first, op, second, "straight_join", false)
}
