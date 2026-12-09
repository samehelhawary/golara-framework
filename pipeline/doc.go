// Package pipeline sends a value through a list of stages, each of which can
// change the value, stop the chain, or hand it to the next stage. It is the
// Golara form of the source framework's Pipeline.
//
//	result, err := pipeline.New[*Order]().
//		Through(validate, applyDiscount, calculateTax).
//		Then(ctx, order, func(ctx context.Context, o *Order) (*Order, error) {
//			return o, save(ctx, o)
//		})
//
// A stage receives the value and a next function. It may call next to
// continue, or return without calling it to stop the chain early:
//
//	func applyDiscount(ctx context.Context, o *Order, next pipeline.Next[*Order]) (*Order, error) {
//		o.Total -= o.Discount
//		return next(ctx, o)
//	}
//
// Differences from the source framework: stages are typed functions instead
// of class names resolved from the container, so there is no via() method
// name and no container lookup. Transactions (withinTransaction) are left to
// the database package.
//
// The HTTP layer does not use this package per request; routes compose their
// middleware into a single handler once, at compile time.
package pipeline
