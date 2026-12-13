// Package authprovider implements auth.UserProvider for Strata models:
// the source framework's EloquentUserProvider.
//
//	users := authprovider.New[*User](hasher)
//	user, err := users.RetrieveByCredentials(ctx, auth.Credentials{"email": email})
//
// A model can implement auth.Authenticatable on T itself. Otherwise the
// provider wraps it in a *User[T] with the source's defaults: the primary
// key identifies the user, and the password and remember token live in
// the "password" and "remember_token" columns. ModelOf returns the model
// of either form.
package authprovider

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/database/strata"
)

// Provider retrieves users of model type T.
type Provider[T any] struct {
	hasher auth.Hasher
	query  func(q *strata.Q[T])
}

var _ auth.UserProvider = (*Provider[struct{}])(nil)

// New returns a provider for model type T that checks passwords with
// hasher.
func New[T any](hasher auth.Hasher) *Provider[T] {
	return &Provider[T]{hasher: hasher}
}

// WithQuery sets a function that constrains every lookup query (the
// source's withQuery), for example to active users only.
func (p *Provider[T]) WithQuery(fn func(q *strata.Q[T])) *Provider[T] {
	p.query = fn
	return p
}

// Hasher returns the provider's hasher.
func (p *Provider[T]) Hasher() auth.Hasher { return p.hasher }

// SetHasher replaces the provider's hasher.
func (p *Provider[T]) SetHasher(h auth.Hasher) *Provider[T] {
	p.hasher = h
	return p
}

// newQuery starts a lookup query with the query callback applied.
func (p *Provider[T]) newQuery(ctx context.Context) *strata.Q[T] {
	q := strata.Query[T](ctx)
	if p.query != nil {
		p.query(q)
	}
	return q
}

// RetrieveByID returns the user with the identifier.
func (p *Provider[T]) RetrieveByID(ctx context.Context, id any) (auth.Authenticatable, error) {
	q := p.newQuery(ctx).Where(identifierName[T](), id)
	return p.first(ctx, q)
}

// RetrieveByToken returns the user with the identifier whose remember
// token equals token, compared in constant time.
func (p *Provider[T]) RetrieveByToken(ctx context.Context, id any, token string) (auth.Authenticatable, error) {
	user, err := p.RetrieveByID(ctx, id)
	if err != nil || user == nil {
		return nil, err
	}
	remember := user.RememberToken()
	if remember == "" || subtle.ConstantTimeCompare([]byte(remember), []byte(token)) != 1 {
		return nil, nil
	}
	return user, nil
}

// UpdateRememberToken sets the user's remember token and saves it without
// touching the timestamps.
func (p *Provider[T]) UpdateRememberToken(ctx context.Context, user auth.Authenticatable, token string) error {
	m, ok := ModelOf[T](user)
	if !ok {
		return errNotModel[T](user)
	}
	user.SetRememberToken(token)
	return strata.Save(strata.WithoutTimestamps(ctx), m)
}

// RetrieveByCredentials returns the first user matching the credentials.
// Keys containing "password" are left out; without other keys no user is
// looked up. Slice values become "in" lists, func(*strata.Q[T]) values
// constrain the query, and other values are compared with "=".
func (p *Provider[T]) RetrieveByCredentials(ctx context.Context, credentials auth.Credentials) (auth.Authenticatable, error) {
	q := p.newQuery(ctx)
	used := false
	for key, value := range credentials {
		if strings.Contains(key, "password") {
			continue
		}
		used = true
		switch v := value.(type) {
		case func(*strata.Q[T]):
			v(q)
		case []any, []string, []int, []int64:
			q.WhereIn(key, v)
		default:
			q.Where(key, v)
		}
	}
	if !used {
		return nil, nil
	}
	return p.first(ctx, q)
}

// ValidateCredentials checks the "password" credential against the
// user's password hash; a missing password on either side fails.
func (p *Provider[T]) ValidateCredentials(_ context.Context, user auth.Authenticatable, credentials auth.Credentials) (bool, error) {
	plain, ok := credentials.Password()
	if !ok {
		return false, nil
	}
	hashed := user.AuthPassword()
	if hashed == "" {
		return false, nil
	}
	if p.hasher == nil {
		return false, errNoHasher
	}
	return p.hasher.Check(plain, hashed), nil
}

// RehashPasswordIfRequired stores a new hash of the "password" credential
// when the hasher says the user's hash is outdated, or always with force,
// and saves the user.
func (p *Provider[T]) RehashPasswordIfRequired(ctx context.Context, user auth.Authenticatable, credentials auth.Credentials, force bool) error {
	if p.hasher == nil {
		return errNoHasher
	}
	if !force && !p.hasher.NeedsRehash(user.AuthPassword()) {
		return nil
	}
	m, ok := ModelOf[T](user)
	if !ok {
		return errNotModel[T](user)
	}
	plain, _ := credentials.Password()
	hashed, err := p.hasher.Make(plain)
	if err != nil {
		return err
	}
	if err := strata.ForceFill(m, map[string]any{user.AuthPasswordName(): hashed}); err != nil {
		return err
	}
	return strata.Save(ctx, m)
}

// first runs q and wraps the model.
func (p *Provider[T]) first(ctx context.Context, q *strata.Q[T]) (auth.Authenticatable, error) {
	m, ok, err := q.First(ctx)
	if err != nil || !ok {
		return nil, err
	}
	return Wrap(m), nil
}

var errNoHasher = errors.New("authprovider: no hasher is set")

func errNotModel[T any](user auth.Authenticatable) error {
	var zero T
	return fmt.Errorf("authprovider: user %T is not a %T model", user, zero)
}

// identifierName is the identifier column of T: its AuthIdentifierName,
// else the primary key.
func identifierName[T any]() string {
	if meta, err := strata.MetaOf[T](); err == nil {
		return Wrap(meta.New()).AuthIdentifierName()
	}
	return Wrap(*new(T)).AuthIdentifierName()
}

// Wrap returns m as an auth.Authenticatable: m itself when T implements
// it, else a *User[T].
func Wrap[T any](m T) auth.Authenticatable {
	if a, ok := any(m).(auth.Authenticatable); ok {
		return a
	}
	return &User[T]{Model: m}
}

// ModelOf returns the model of a user returned by the provider.
func ModelOf[T any](user auth.Authenticatable) (T, bool) {
	switch u := user.(type) {
	case *User[T]:
		return u.Model, any(u.Model) != any(*new(T))
	case nil:
		return *new(T), false
	}
	m, ok := any(user).(T)
	return m, ok
}

// User is a Strata model that does not implement auth.Authenticatable,
// with the source framework's default columns.
type User[T any] struct {
	// Model is the user model.
	Model T
}

// AuthModel returns the user model: gate policies and abilities whose
// user parameter is T receive it (see gate.AsUser).
func (u *User[T]) AuthModel() any { return u.Model }

// Default column names (the source's Authenticatable trait).
const (
	PasswordColumn      = "password"
	RememberTokenColumn = "remember_token"
)

// AuthIdentifierName returns the primary key column.
func (u *User[T]) AuthIdentifierName() string {
	if meta, err := strata.MetaOf[T](); err == nil {
		return meta.PrimaryKey
	}
	return "id"
}

// AuthIdentifier returns the primary key value.
func (u *User[T]) AuthIdentifier() any { return strata.Key(u.Model) }

// AuthPasswordName returns "password".
func (u *User[T]) AuthPasswordName() string { return PasswordColumn }

// AuthPassword returns the password column's value.
func (u *User[T]) AuthPassword() string { return u.text(PasswordColumn) }

// RememberToken returns the remember_token column's value.
func (u *User[T]) RememberToken() string { return u.text(RememberTokenColumn) }

// SetRememberToken sets the remember_token column when the model has it.
func (u *User[T]) SetRememberToken(token string) {
	if u.RememberTokenName() != "" {
		_ = strata.ForceFill(u.Model, map[string]any{RememberTokenColumn: token})
	}
}

// RememberTokenName returns "remember_token", or "" when the model has no
// such column.
func (u *User[T]) RememberTokenName() string {
	if _, ok := u.column(RememberTokenColumn); ok {
		return RememberTokenColumn
	}
	return ""
}

// EmailColumn is the column password reset links are sent to and stored
// under (the source's CanResetPassword trait).
const EmailColumn = "email"

// EmailForPasswordReset returns the address a password reset link goes
// to: the model's own EmailForPasswordReset when it declares one, else
// its email column. With it a wrapped model can reset its password
// (passwords.CanResetPassword), as every user model can in the source
// framework.
func (u *User[T]) EmailForPasswordReset() string {
	if m, ok := any(u.Model).(interface{ EmailForPasswordReset() string }); ok {
		return m.EmailForPasswordReset()
	}
	return u.text(EmailColumn)
}

func (u *User[T]) column(name string) (int, bool) {
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return 0, false
	}
	for i, c := range meta.Columns {
		if c == name {
			return i, true
		}
	}
	return 0, false
}

// text returns a string or nullable string column's value.
func (u *User[T]) text(name string) string {
	i, ok := u.column(name)
	if !ok {
		return ""
	}
	meta, _ := strata.MetaOf[T]()
	switch v := meta.Value(u.Model, i).(type) {
	case string:
		return v
	case *string:
		if v != nil {
			return *v
		}
	case []byte:
		return string(v)
	}
	return ""
}
