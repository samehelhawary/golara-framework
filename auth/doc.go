// Package auth provides authentication guards, user providers, gates and policies, password reset and email verification.
//
// Phase 4 defines the contracts user providers implement (Authenticatable,
// UserProvider, Hasher, Credentials); database/strata/authprovider
// implements UserProvider for Strata models. Guards, gates, policies,
// password reset and email verification are built in Phase 7.
package auth
