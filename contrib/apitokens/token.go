package apitokens

import (
	"context"
	"slices"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// HasAbilities is a token whose abilities can be checked: a stored *Token,
// a TransientToken, or the token ActingAs gives a test.
type HasAbilities interface {
	// Can reports whether the token has the ability.
	Can(ability string) bool
	// Cant reports whether the token lacks the ability.
	Cant(ability string) bool
}

// Tokenable is implemented by owners that name their tokenable_type, the
// morph alias stored with their tokens. Owners that do not implement it
// get the configured OwnerType ("user"). A Strata model can return its
// morph alias:
//
//	func (u *User) TokenableType() string { return "user" }
type Tokenable interface {
	TokenableType() string
}

// Token is a row of the personal_access_tokens table: the source
// framework's personal access token model. Its Hash is the SHA-256 of the
// secret, never the secret itself.
type Token struct {
	// ID is the primary key, the part of the plain-text token before "|".
	ID int64 `json:"id"`
	// TokenableType is the owner's morph type.
	TokenableType string `json:"tokenable_type"`
	// TokenableID is the owner's identifier.
	TokenableID any `json:"tokenable_id"`
	// Name names the token ("iphone", "ci").
	Name string `json:"name"`
	// Hash is the SHA-256 of the secret, in hexadecimal.
	Hash string `json:"-"`
	// Abilities are what the token may do; "*" is every ability.
	Abilities []string `json:"abilities"`
	// LastUsedAt is when the token last authenticated a request.
	LastUsedAt *time.Time `json:"last_used_at"`
	// ExpiresAt is when the token stops working; nil for never.
	ExpiresAt *time.Time `json:"expires_at"`
	// CreatedAt and UpdatedAt are the row's timestamps.
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

var _ HasAbilities = (*Token)(nil)

// Can reports whether the token has the ability, or the "*" ability.
func (t *Token) Can(ability string) bool {
	return t != nil && (slices.Contains(t.Abilities, "*") || slices.Contains(t.Abilities, ability))
}

// Cant reports whether the token lacks the ability.
func (t *Token) Cant(ability string) bool { return !t.Can(ability) }

// Expired reports whether the token has passed its own expiry date at
// now. The global Config.Expiration is checked by Manager.Valid.
func (t *Token) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !t.ExpiresAt.After(now)
}

// BelongsTo reports whether owner owns the token: the same type and
// identifier. ownerType is the type of owners that do not implement
// Tokenable.
func (t *Token) BelongsTo(owner auth.Authenticatable, ownerType string) bool {
	if owner == nil {
		return false
	}
	return t.TokenableType == typeOf(owner, ownerType) && sameID(t.TokenableID, owner.AuthIdentifier())
}

// NewAccessToken is a token just created: the stored row and the
// plain-text token, which is only available now.
type NewAccessToken struct {
	// Token is the stored token.
	Token *Token `json:"accessToken"`
	// PlainText is "<id>|<secret>", what the client sends as a bearer
	// token.
	PlainText string `json:"plainTextToken"`
}

// TransientToken is the token of a request authenticated with the
// session (the stateful SPA mode): it has every ability, as the source
// framework's transient token.
type TransientToken struct{}

var _ HasAbilities = TransientToken{}

// Can reports true: a session-authenticated request may do anything the
// user may do.
func (TransientToken) Can(string) bool { return true }

// Cant reports false.
func (TransientToken) Cant(string) bool { return false }

// CreateOptions are the optional settings of a new token.
type CreateOptions struct {
	// ExpiresAt is when the token stops working; zero for never (the
	// global Expiration still applies).
	ExpiresAt time.Time
}

func typeOf(owner auth.Authenticatable, def string) string {
	if t, ok := owner.(Tokenable); ok {
		if s := t.TokenableType(); s != "" {
			return s
		}
	}
	return def
}

// now returns the current time of ctx's clock, in UTC to the second, as
// it is stored.
func now(ctx context.Context) time.Time {
	return chrono.Now(ctx).UTC().Truncate(time.Second)
}
