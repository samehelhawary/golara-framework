// Package gate authorizes actions with abilities and policies, the port
// of the source framework's Auth\Access\Gate.
//
// An ability is a callback deciding for the current user; a policy
// answers the abilities of one model type:
//
//	g := gate.New().ResolveUsersUsing(currentUser)
//	g.Define("view-dashboard", gate.Func(func(ctx context.Context, u *User) gate.Response {
//		return gate.When(u.IsAdmin)
//	}))
//	gate.Policy[*models.Post](g, policies.PostPolicy{})
//
//	if err := g.Authorize(ctx, "update", post); err != nil {
//		return err // *AuthorizationError: 403, or the response's status
//	}
//
// Callbacks return a Response: Allow, Deny, DenyWithStatus,
// DenyAsNotFound, or When for a plain boolean. The zero Response is no
// decision, what null is in the source: it lets before hooks pass and
// ends in a denial when nothing decides.
//
// Policies are not found by method name at run time. `golara gen
// policies` writes each policy type's PolicyHandler, a switch over its
// abilities, and RegisterPolicies, which registers every policy with the
// model type its methods take. Guests reach a callback, hook or policy
// method only when it says so: AllowGuests, or a //golara:guests
// comment on the policy method, where the source reads a nullable user
// type.
//
// The package functions (Allows, Authorize, …) use the gate in the
// context (WithGate), else the default one (SetDefault), which the application
// sets at boot. The "can" route middleware is Can / CanFactory.
package gate
