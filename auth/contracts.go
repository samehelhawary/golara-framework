package auth

import "context"

// Authenticatable is a user the auth layer can sign in: the source
// framework's Illuminate\Contracts\Auth\Authenticatable.
type Authenticatable interface {
	// AuthIdentifierName returns the name of the unique identifier
	// column ("id").
	AuthIdentifierName() string
	// AuthIdentifier returns the user's unique identifier.
	AuthIdentifier() any
	// AuthPasswordName returns the name of the password column
	// ("password").
	AuthPasswordName() string
	// AuthPassword returns the password hash; "" when the user has none
	// (the source's null).
	AuthPassword() string
	// RememberToken returns the "remember me" token; "" when unset.
	RememberToken() string
	// SetRememberToken sets the "remember me" token.
	SetRememberToken(token string)
	// RememberTokenName returns the name of the remember token column
	// ("remember_token"); "" when the user has none.
	RememberTokenName() string
}

// Credentials are the fields a user signs in with, by column. Keys that
// contain "password" are checked by ValidateCredentials and never used to
// look a user up. A provider may give other value types a meaning: the
// Strata provider reads slices as "in" lists and query functions as
// constraints, as the source framework does for arrays and closures.
type Credentials map[string]any

// Password returns the "password" credential; ok is false when it is
// missing or not a string.
func (c Credentials) Password() (string, bool) {
	p, ok := c["password"].(string)
	return p, ok
}

// UserProvider retrieves users from storage: the source framework's
// Illuminate\Contracts\Auth\UserProvider. Lookups that find no user
// return a nil Authenticatable and a nil error.
type UserProvider interface {
	// RetrieveByID returns the user with the identifier.
	RetrieveByID(ctx context.Context, id any) (Authenticatable, error)
	// RetrieveByToken returns the user with the identifier and the
	// "remember me" token.
	RetrieveByToken(ctx context.Context, id any, token string) (Authenticatable, error)
	// UpdateRememberToken stores a new "remember me" token for user.
	UpdateRememberToken(ctx context.Context, user Authenticatable, token string) error
	// RetrieveByCredentials returns the user matching the credentials,
	// password keys excluded.
	RetrieveByCredentials(ctx context.Context, credentials Credentials) (Authenticatable, error)
	// ValidateCredentials checks the credentials' password against the
	// user's.
	ValidateCredentials(ctx context.Context, user Authenticatable, credentials Credentials) (bool, error)
	// RehashPasswordIfRequired rehashes the user's password with the
	// credentials' plain password when the hasher says the hash is out of
	// date, or always when force is true, and saves it.
	RehashPasswordIfRequired(ctx context.Context, user Authenticatable, credentials Credentials, force bool) error
}

// Hasher hashes and checks passwords: the part of the source framework's
// Illuminate\Contracts\Hashing\Hasher that user providers use. The hash
// package implements it in Phase 7.
type Hasher interface {
	// Make hashes a plain value.
	Make(plain string) (string, error)
	// Check reports whether plain matches hashed.
	Check(plain, hashed string) bool
	// NeedsRehash reports whether hashed was made with outdated options.
	NeedsRehash(hashed string) bool
}
