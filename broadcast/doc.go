// Package broadcast provides event broadcasting, channel authorization and
// the broadcast drivers: the source framework's Broadcasting component.
//
// An event that implements ShouldBroadcast is broadcast when it is
// dispatched with the events package: the dispatcher hands it to the
// Manager (Install) before its listeners run, and the manager queues a
// Job that sends it on its channels with each connection's Broadcaster.
//
//	type OrderShipped struct {
//		Order *models.Order `json:"order"`
//	}
//
//	func (e OrderShipped) BroadcastOn() []broadcast.Channel {
//		return []broadcast.Channel{broadcast.Private("orders." + e.Order.Key())}
//	}
//
//	func (OrderShipped) BroadcastAs() string { return "order.shipped" }
//
//	events.Dispatch(broadcast.ToOthers(c), OrderShipped{Order: o})
//
// See ShouldBroadcast for the optional methods (name, payload, condition,
// queue, connections, broadcasting at once). Anonymous broadcasts need no
// event type:
//
//	broadcast.OnPrivate("orders.1").As("status").With(map[string]any{"ok": true}).Send(ctx)
//
// Channel authorization, the source framework's routes/channels.php, is a
// set of callbacks matched against the requested channel name, without
// its "private-" or "presence-" prefix; the auth endpoint
// (/broadcasting/auth, see Manager.Routes) answers in the format the
// connection's protocol expects, so the Laravel Echo client works
// unchanged:
//
//	m.Channel("orders.{order}", broadcast.For(func(ctx context.Context, u *models.User, p broadcast.Params) (any, error) {
//		return p.String("order") == u.OrderID, nil
//	}))
//
// Drivers: redis (the source framework's Redis publishing format, for
// Socket.IO-style servers), log and null are here; pusher and reverb
// (contrib/pusher), ably (contrib/ably) and mercure (contrib/mercure)
// register with Manager.Extend.
// Recorder records broadcasts for tests.
//
// Differences from the source framework: the broadcast is rendered when
// the event is dispatched (Go events are values), unless the event type
// is registered with RegisterEvent, in which case the worker renders it
// again; the dispatch-time options (toOthers, via) travel in the ctx;
// channel callbacks are shared by every connection; parameters bind
// through the router's explicit bindings (routing.RegisterBinding), as there is no
// reflection to bind by parameter type.
package broadcast
