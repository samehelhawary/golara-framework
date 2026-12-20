package strata

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

// Event is a model lifecycle event, the source framework's model events.
type Event uint8

// The model events. The "-ing" events run before the operation and an
// error from one of them cancels it (the source framework's "return
// false"); the others run after it.
const (
	Retrieved Event = iota
	Creating
	Created
	Updating
	Updated
	Saving
	Saved
	Deleting
	Deleted
	Trashed
	Restoring
	Restored
	Replicating
	ForceDeleting
	ForceDeleted
	numEvents
)

var eventNames = [numEvents]string{
	"retrieved", "creating", "created", "updating", "updated", "saving", "saved",
	"deleting", "deleted", "trashed", "restoring", "restored", "replicating",
	"forceDeleting", "forceDeleted",
}

// String returns the source framework's event name ("creating").
func (e Event) String() string {
	if e < numEvents {
		return eventNames[e]
	}
	return fmt.Sprintf("Event(%d)", e)
}

// Model hook methods. A model declares a hook by implementing the method
// on its pointer type:
//
//	func (u *User) Creating(ctx context.Context) error { u.Slug = str.Slug(u.Name); return nil }
//
// Hooks are found with interface assertions, so they cost nothing for
// models that do not declare them.
type (
	retrievedHook     interface{ Retrieved(context.Context) error }
	creatingHook      interface{ Creating(context.Context) error }
	createdHook       interface{ Created(context.Context) error }
	updatingHook      interface{ Updating(context.Context) error }
	updatedHook       interface{ Updated(context.Context) error }
	savingHook        interface{ Saving(context.Context) error }
	savedHook         interface{ Saved(context.Context) error }
	deletingHook      interface{ Deleting(context.Context) error }
	deletedHook       interface{ Deleted(context.Context) error }
	trashedHook       interface{ Trashed(context.Context) error }
	restoringHook     interface{ Restoring(context.Context) error }
	restoredHook      interface{ Restored(context.Context) error }
	replicatingHook   interface{ Replicating(context.Context) error }
	forceDeletingHook interface{ ForceDeleting(context.Context) error }
	forceDeletedHook  interface{ ForceDeleted(context.Context) error }
)

// callHook calls the model's hook method for e; ok is false when the
// model does not declare it.
func callHook(ctx context.Context, e Event, m any) (ok bool, err error) {
	switch e {
	case Retrieved:
		if h, ok := m.(retrievedHook); ok {
			return true, h.Retrieved(ctx)
		}
	case Creating:
		if h, ok := m.(creatingHook); ok {
			return true, h.Creating(ctx)
		}
	case Created:
		if h, ok := m.(createdHook); ok {
			return true, h.Created(ctx)
		}
	case Updating:
		if h, ok := m.(updatingHook); ok {
			return true, h.Updating(ctx)
		}
	case Updated:
		if h, ok := m.(updatedHook); ok {
			return true, h.Updated(ctx)
		}
	case Saving:
		if h, ok := m.(savingHook); ok {
			return true, h.Saving(ctx)
		}
	case Saved:
		if h, ok := m.(savedHook); ok {
			return true, h.Saved(ctx)
		}
	case Deleting:
		if h, ok := m.(deletingHook); ok {
			return true, h.Deleting(ctx)
		}
	case Deleted:
		if h, ok := m.(deletedHook); ok {
			return true, h.Deleted(ctx)
		}
	case Trashed:
		if h, ok := m.(trashedHook); ok {
			return true, h.Trashed(ctx)
		}
	case Restoring:
		if h, ok := m.(restoringHook); ok {
			return true, h.Restoring(ctx)
		}
	case Restored:
		if h, ok := m.(restoredHook); ok {
			return true, h.Restored(ctx)
		}
	case Replicating:
		if h, ok := m.(replicatingHook); ok {
			return true, h.Replicating(ctx)
		}
	case ForceDeleting:
		if h, ok := m.(forceDeletingHook); ok {
			return true, h.ForceDeleting(ctx)
		}
	case ForceDeleted:
		if h, ok := m.(forceDeletedHook); ok {
			return true, h.ForceDeleted(ctx)
		}
	}
	return false, nil
}

// Listener handles a model event. An error from a listener of an "-ing"
// event cancels the operation; any error stops the remaining listeners
// and is returned by the operation.
type Listener[T any] func(ctx context.Context, m T) error

// registry holds the per-model-type runtime registrations: event
// listeners and global scopes. Registration is meant for boot time; reads
// are lock-free.
type registry[T any] struct {
	mu sync.Mutex
	// hooks has bit e set when T declares the hook method of event e.
	hooks     uint32
	listeners atomic.Pointer[[numEvents][]Listener[T]]
	// broadcasts is true when T implements BroadcastsEvents.
	broadcasts bool
	scopes     atomic.Pointer[[]globalScope[T]]
	// owners holds, beside each listener, the observer type that added
	// it (nil for strata.On), so Observe can replace an observer.
	// Guarded by mu.
	owners [numEvents][]any
	// names are the dispatcher names of the events, the source
	// framework's "eloquent.created: App\Models\User".
	names [numEvents]string
}

var registries sync.Map // metaKey → *registry[T]

// registryOf returns the registry of model type T.
func registryOf[T any]() *registry[T] {
	key := metaKey[T]()
	if r, ok := registries.Load(key); ok {
		return r.(*registry[T])
	}
	r := &registry[T]{broadcasts: isBroadcaster[T]()}
	model := strings.TrimPrefix(fmt.Sprintf("%T", *new(T)), "*")
	for e := range numEvents {
		if hasHook[T](e) {
			r.hooks |= 1 << e
		}
		r.names[e] = "eloquent." + e.String() + ": " + model
	}
	actual, _ := registries.LoadOrStore(key, r)
	return actual.(*registry[T])
}

// hasHook reports whether T declares the hook method of e.
func hasHook[T any](e Event) bool {
	var m any = *new(T)
	switch e {
	case Retrieved:
		_, ok := m.(retrievedHook)
		return ok
	case Creating:
		_, ok := m.(creatingHook)
		return ok
	case Created:
		_, ok := m.(createdHook)
		return ok
	case Updating:
		_, ok := m.(updatingHook)
		return ok
	case Updated:
		_, ok := m.(updatedHook)
		return ok
	case Saving:
		_, ok := m.(savingHook)
		return ok
	case Saved:
		_, ok := m.(savedHook)
		return ok
	case Deleting:
		_, ok := m.(deletingHook)
		return ok
	case Deleted:
		_, ok := m.(deletedHook)
		return ok
	case Trashed:
		_, ok := m.(trashedHook)
		return ok
	case Restoring:
		_, ok := m.(restoringHook)
		return ok
	case Restored:
		_, ok := m.(restoredHook)
		return ok
	case Replicating:
		_, ok := m.(replicatingHook)
		return ok
	case ForceDeleting:
		_, ok := m.(forceDeletingHook)
		return ok
	case ForceDeleted:
		_, ok := m.(forceDeletedHook)
		return ok
	}
	return false
}

// has reports whether event e has a hook method or a listener.
func (r *registry[T]) has(e Event) bool {
	if r.hooks&(1<<e) != 0 {
		return true
	}
	l := r.listeners.Load()
	return l != nil && len(l[e]) > 0
}

// listen adds a listener under the registry lock (copy on write).
func (r *registry[T]) listen(e Event, fn Listener[T]) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var next [numEvents][]Listener[T]
	if cur := r.listeners.Load(); cur != nil {
		next = *cur
	}
	next[e] = append(next[e][:len(next[e]):len(next[e])], fn)
	r.owners[e] = append(r.owners[e], nil)
	r.listeners.Store(&next)
}

// observe replaces the listeners that an observer of the same type added
// before with fns, keeping their place after the other listeners.
func (r *registry[T]) observe(owner any, fns [numEvents]Listener[T]) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var next [numEvents][]Listener[T]
	if cur := r.listeners.Load(); cur != nil {
		next = *cur
	}
	for e := range numEvents {
		var ls []Listener[T]
		var os []any
		for i, fn := range next[e] {
			if r.owners[e][i] != owner {
				ls, os = append(ls, fn), append(os, r.owners[e][i])
			}
		}
		if fns[e] != nil {
			ls, os = append(ls, fns[e]), append(os, owner)
		}
		next[e], r.owners[e] = ls, os
	}
	r.listeners.Store(&next)
}

type withoutEventsKey struct{}

// WithoutEvents returns a context in which model events are not fired:
// neither hook methods nor listeners run (the source framework's
// Model::withoutEvents).
func WithoutEvents(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutEventsKey{}, true)
}

// EventsDisabled reports whether ctx was made by WithoutEvents.
func EventsDisabled(ctx context.Context) bool { return eventsDisabled(ctx) }

// eventsDisabled reports whether ctx was made by WithoutEvents.
func eventsDisabled(ctx context.Context) bool {
	off, _ := ctx.Value(withoutEventsKey{}).(bool)
	return off
}

// fire runs the hook method and then the listeners of e on m, stopping
// at the first error.
func fire[T any](ctx context.Context, e Event, m T) error {
	if eventsDisabled(ctx) {
		return nil
	}
	return registryOf[T]().fire(ctx, e, m)
}

func (r *registry[T]) fire(ctx context.Context, e Event, m T) error {
	if r.hooks&(1<<e) != 0 {
		if _, err := callHook(ctx, e, m); err != nil {
			return err
		}
	}
	if l := r.listeners.Load(); l != nil {
		for _, fn := range l[e] {
			if err := fn(ctx, m); err != nil {
				return err
			}
		}
	}
	if d := events.From(ctx); d.HasNamedListeners() {
		if err := d.DispatchName(ctx, r.names[e], m); err != nil {
			return err
		}
	}
	if r.broadcasts {
		return broadcastModel(ctx, e, m)
	}
	return nil
}

// On registers a listener for an event of model type T (the source
// framework's static User::creating(fn)). Listeners run after the
// model's own hook method, in registration order. Register them at boot.
func On[T any](e Event, fn Listener[T]) {
	if e >= numEvents || fn == nil {
		return
	}
	registryOf[T]().listen(e, fn)
}

// Observe registers the event methods of observer for model type T (the
// source framework's observers). An observer declares any of
//
//	Retrieved, Creating, Created, Updating, Updated, Saving, Saved,
//	Deleting, Deleted, Trashed, Restoring, Restored, Replicating,
//	ForceDeleting, ForceDeleted
//
// as func(ctx context.Context, m T) error. It is an error for observer to
// declare none of them.
//
// A method with one of these names and another signature (no error
// result, no context, another model type) is not an event method and is
// skipped without an error: one observer may serve several model types,
// each with its own methods. When a handler never runs, check its
// signature first.
//
// An observer type is registered once per model type: observing the same
// type again replaces the earlier registration. Each test application
// boots the providers again, so an observer registered in a provider's
// Boot method still runs once per event.
func Observe[T any](observer any) error {
	var fns [numEvents]Listener[T]
	n := 0
	for e := range numEvents {
		if fn := observerMethod[T](observer, e); fn != nil {
			fns[e] = fn
			n++
		}
	}
	if n == 0 {
		var zero T
		return fmt.Errorf("strata: observer %T has no event methods for %T", observer, zero)
	}
	registryOf[T]().observe(reflectx.TypeKey(observer), fns)
	return nil
}

// MustObserve is Observe that panics on error, for boot code.
func MustObserve[T any](observer any) {
	if err := Observe[T](observer); err != nil {
		panic(err)
	}
}

// observerMethod returns the observer's method for e, or nil.
func observerMethod[T any](o any, e Event) Listener[T] {
	switch e {
	case Retrieved:
		if x, ok := o.(interface {
			Retrieved(context.Context, T) error
		}); ok {
			return x.Retrieved
		}
	case Creating:
		if x, ok := o.(interface {
			Creating(context.Context, T) error
		}); ok {
			return x.Creating
		}
	case Created:
		if x, ok := o.(interface {
			Created(context.Context, T) error
		}); ok {
			return x.Created
		}
	case Updating:
		if x, ok := o.(interface {
			Updating(context.Context, T) error
		}); ok {
			return x.Updating
		}
	case Updated:
		if x, ok := o.(interface {
			Updated(context.Context, T) error
		}); ok {
			return x.Updated
		}
	case Saving:
		if x, ok := o.(interface {
			Saving(context.Context, T) error
		}); ok {
			return x.Saving
		}
	case Saved:
		if x, ok := o.(interface {
			Saved(context.Context, T) error
		}); ok {
			return x.Saved
		}
	case Deleting:
		if x, ok := o.(interface {
			Deleting(context.Context, T) error
		}); ok {
			return x.Deleting
		}
	case Deleted:
		if x, ok := o.(interface {
			Deleted(context.Context, T) error
		}); ok {
			return x.Deleted
		}
	case Trashed:
		if x, ok := o.(interface {
			Trashed(context.Context, T) error
		}); ok {
			return x.Trashed
		}
	case Restoring:
		if x, ok := o.(interface {
			Restoring(context.Context, T) error
		}); ok {
			return x.Restoring
		}
	case Restored:
		if x, ok := o.(interface {
			Restored(context.Context, T) error
		}); ok {
			return x.Restored
		}
	case Replicating:
		if x, ok := o.(interface {
			Replicating(context.Context, T) error
		}); ok {
			return x.Replicating
		}
	case ForceDeleting:
		if x, ok := o.(interface {
			ForceDeleting(context.Context, T) error
		}); ok {
			return x.ForceDeleting
		}
	case ForceDeleted:
		if x, ok := o.(interface {
			ForceDeleted(context.Context, T) error
		}); ok {
			return x.ForceDeleted
		}
	}
	return nil
}

// FlushEventListeners removes the listeners and observers of model type T
// (the source framework's flushEventListeners), for tests. Hook methods
// are part of the type and stay.
func FlushEventListeners[T any]() {
	r := registryOf[T]()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listeners.Store(nil)
	r.owners = [numEvents][]any{}
}

// --- quiet operations ------------------------------------------------------------

// SaveQuietly saves m without firing events.
func SaveQuietly[T any](ctx context.Context, m T) error { return Save(WithoutEvents(ctx), m) }

// DeleteQuietly deletes m without firing events.
func DeleteQuietly[T any](ctx context.Context, m T) error { return Delete(WithoutEvents(ctx), m) }

// UpdateQuietly fills m with attrs and saves it without firing events.
func UpdateQuietly[T any](ctx context.Context, m T, attrs map[string]any) error {
	return Update(WithoutEvents(ctx), m, attrs)
}
