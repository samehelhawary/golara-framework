// Package dbrule provides the database side of the exists and unique
// validation rules: the presence verifier over database connections (the
// source framework's DatabasePresenceVerifier) and the fluent Exists and
// Unique rule objects (Rules\Exists and Rules\Unique).
//
// The validation package itself does not import the database: it defines
// validation.PresenceVerifier and registers the "exists" and "unique"
// string rules, which ask the verifier set with
// validation.SetPresenceVerifier (the application installs this package's
// Verifier at boot) or carried by the context
// (validation.WithPresenceVerifier).
//
//	validation.Rules{
//		"email":   "required|email|unique:users,email",
//		"team_id": dbrule.Exists("teams", "id").WhereNull("archived_at"),
//		"slug":    dbrule.Unique("posts").Ignore(post.ID).WithoutTrashed(),
//		"role":    dbrule.Exists("roles", "name").Using(func(q *query.Builder) {
//			q.Where("guard", "web")
//		}),
//	}
//
// The rule objects run as custom rules named "exists" and "unique", so
// their failures use the same messages as the string rules, and String
// returns the source framework's rule string.
//
// A failed query fails the rule and is reported with
// validation.Value.ReportError: Result.Err (and so Validated and
// ValidateRequest) returns that error instead of a validation error, the
// way the query exception surfaces in the source framework.
package dbrule
