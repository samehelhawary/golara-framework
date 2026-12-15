// Package feature turns features on and off per user, or per any other
// scope: gradual rollouts, beta programs, A/B tests and kill switches.
//
// Define a feature in a service provider, with a resolver that decides
// its value the first time it is checked for a user:
//
//	feature.Define("new-dashboard", feature.Func(func(ctx context.Context, u *models.User) bool {
//		return u.IsAdmin
//	}))
//	feature.Define("new-search", feature.Lottery(1, 10)) // about 10% of users
//	feature.Define("purchase-button", feature.Unscoped(func(ctx context.Context) string {
//		return []string{"blue", "green"}[rand.IntN(2)]
//	}))
//
// The value is then stored, so each user keeps it, and checked:
//
//	if feature.Active(c, "new-dashboard") { … }
//	color, err := feature.ValueAs[string](c, "purchase-button")
//	feature.For(team).Active(c, "billing-v2") // another scope
//
// Checks without a scope are for the current user (nil for a guest). A
// value is active unless it is false; any JSON value can be stored, for
// variants. Activate, Deactivate and Forget change one scope's value,
// ActivateForEveryone every stored one, and Purge starts over.
//
// The application builds the manager from the "features" configuration:
// FEATURE_STORE selects the "array" store (memory, the default) or
// "database" (the features table: make:features-table). Routes require
// features with the "features:name,..." middleware, views with
// @feature('name') … @endfeature, and single-page applications share
// the values with Prop. Tests fix values with Fake.
package feature
