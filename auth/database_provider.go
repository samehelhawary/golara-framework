package auth

import (
	"context"
	"crypto/subtle"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// ConnectionResolver returns database connections by name; "" or no name
// is the default connection. The database manager implements it.
type ConnectionResolver interface {
	Connection(name ...string) (*database.Connection, error)
}

// DatabaseUserProvider retrieves users from a table with the query
// builder, as *GenericUser values: the source framework's
// DatabaseUserProvider (the "database" provider driver).
type DatabaseUserProvider struct {
	db         ConnectionResolver
	connection string
	table      string
	hasher     Hasher
}

var _ UserProvider = (*DatabaseUserProvider)(nil)

// NewDatabaseUserProvider returns a provider over table on the named
// connection ("" for the default).
func NewDatabaseUserProvider(db ConnectionResolver, connection, table string, hasher Hasher) *DatabaseUserProvider {
	return &DatabaseUserProvider{db: db, connection: connection, table: table, hasher: hasher}
}

// Table returns the users table.
func (p *DatabaseUserProvider) Table() string { return p.table }

// Hasher returns the provider's hasher.
func (p *DatabaseUserProvider) Hasher() Hasher { return p.hasher }

func (p *DatabaseUserProvider) query() (*query.Builder, error) {
	var names []string
	if p.connection != "" {
		names = []string{p.connection}
	}
	conn, err := p.db.Connection(names...)
	if err != nil {
		return nil, err
	}
	return query.Table(conn, p.table), nil
}

func (p *DatabaseUserProvider) first(ctx context.Context, q *query.Builder) (Authenticatable, error) {
	rec, ok, err := q.First(ctx)
	if err != nil || !ok {
		return nil, err
	}
	return &GenericUser{attrs: rec.Map()}, nil
}

// RetrieveByID returns the user with the "id".
func (p *DatabaseUserProvider) RetrieveByID(ctx context.Context, id any) (Authenticatable, error) {
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	return p.first(ctx, q.Where("id", id))
}

// RetrieveByToken returns the user with the identifier whose remember
// token equals token, compared in constant time.
func (p *DatabaseUserProvider) RetrieveByToken(ctx context.Context, id any, token string) (Authenticatable, error) {
	u, err := p.RetrieveByID(ctx, id)
	if err != nil || u == nil {
		return nil, err
	}
	rt := u.RememberToken()
	if rt == "" || subtle.ConstantTimeCompare([]byte(rt), []byte(token)) != 1 {
		return nil, nil
	}
	return u, nil
}

// UpdateRememberToken stores the token in the user's row.
func (p *DatabaseUserProvider) UpdateRememberToken(ctx context.Context, user Authenticatable, token string) error {
	q, err := p.query()
	if err != nil {
		return err
	}
	_, err = q.Where(user.AuthIdentifierName(), user.AuthIdentifier()).
		Update(ctx, map[string]any{user.RememberTokenName(): token})
	return err
}

// RetrieveByCredentials returns the first user matching the credentials.
// Keys containing "password" are left out; without other keys no user is
// looked up. Slice values become "in" lists, func(*query.Builder) values
// constrain the query, and other values are compared with "=".
func (p *DatabaseUserProvider) RetrieveByCredentials(ctx context.Context, credentials Credentials) (Authenticatable, error) {
	keys := credentialKeys(credentials)
	if len(keys) == 0 {
		return nil, nil
	}
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		switch v := credentials[key].(type) {
		case func(*query.Builder):
			v(q)
		case []any, []string, []int, []int64:
			q.WhereIn(key, v)
		default:
			q.Where(key, v)
		}
	}
	return p.first(ctx, q)
}

// ValidateCredentials checks the "password" credential against the user's
// password hash.
func (p *DatabaseUserProvider) ValidateCredentials(_ context.Context, user Authenticatable, credentials Credentials) (bool, error) {
	plain, ok := credentials.Password()
	if !ok {
		return false, nil
	}
	hashed := user.AuthPassword()
	if hashed == "" {
		return false, nil
	}
	return p.hasher.Check(plain, hashed), nil
}

// RehashPasswordIfRequired rehashes and stores the password when the
// hasher says the hash is out of date, or always when force is true.
func (p *DatabaseUserProvider) RehashPasswordIfRequired(ctx context.Context, user Authenticatable, credentials Credentials, force bool) error {
	if !force && !p.hasher.NeedsRehash(user.AuthPassword()) {
		return nil
	}
	plain, _ := credentials.Password()
	hashed, err := p.hasher.Make(plain)
	if err != nil {
		return err
	}
	q, err := p.query()
	if err != nil {
		return err
	}
	_, err = q.Where(user.AuthIdentifierName(), user.AuthIdentifier()).
		Update(ctx, map[string]any{user.AuthPasswordName(): hashed})
	if g, ok := user.(*GenericUser); ok && err == nil {
		g.Set(user.AuthPasswordName(), hashed)
	}
	return err
}

// credentialKeys returns the credential keys used to look a user up:
// those not containing "password", sorted so queries are stable.
func credentialKeys(c Credentials) []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		if !strings.Contains(k, "password") {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}
