package auth

import (
	"fmt"
	"maps"
)

// GenericUser is a user held as a map of columns, the source framework's
// GenericUser. The database user provider returns it.
type GenericUser struct {
	attrs map[string]any
}

var _ Authenticatable = (*GenericUser)(nil)

// NewGenericUser returns a user with the attributes (copied).
func NewGenericUser(attrs map[string]any) *GenericUser {
	return &GenericUser{attrs: maps.Clone(attrs)}
}

// AuthIdentifierName returns "id".
func (u *GenericUser) AuthIdentifierName() string { return "id" }

// AuthIdentifier returns the "id" attribute.
func (u *GenericUser) AuthIdentifier() any { return u.attrs["id"] }

// AuthPasswordName returns "password".
func (u *GenericUser) AuthPasswordName() string { return "password" }

// AuthPassword returns the "password" attribute; "" when unset.
func (u *GenericUser) AuthPassword() string { return stringAttr(u.attrs["password"]) }

// RememberToken returns the "remember_token" attribute; "" when unset.
func (u *GenericUser) RememberToken() string { return stringAttr(u.attrs["remember_token"]) }

// SetRememberToken sets the "remember_token" attribute.
func (u *GenericUser) SetRememberToken(token string) { u.attrs["remember_token"] = token }

// RememberTokenName returns "remember_token".
func (u *GenericUser) RememberTokenName() string { return "remember_token" }

// Get returns an attribute.
func (u *GenericUser) Get(key string) (any, bool) {
	v, ok := u.attrs[key]
	return v, ok
}

// Set sets an attribute.
func (u *GenericUser) Set(key string, value any) { u.attrs[key] = value }

// Attributes returns a copy of the attributes.
func (u *GenericUser) Attributes() map[string]any { return maps.Clone(u.attrs) }

// stringAttr converts a column value to a string; nil is "".
func stringAttr(v any) string {
	switch s := v.(type) {
	case nil:
		return ""
	case string:
		return s
	case []byte:
		return string(s)
	default:
		return fmt.Sprint(s)
	}
}
