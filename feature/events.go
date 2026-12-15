package feature

// The events a manager dispatches, when it has a dispatcher (SetEvents).
type (
	// Resolved is dispatched when a definition resolves a feature for a
	// scope, and the value is stored.
	Resolved struct {
		Name  string
		Scope any
		Value any
	}
	// UnknownResolved is dispatched when a feature that is neither
	// defined nor stored is checked: it is inactive. A typo, or a
	// feature whose definition was removed while code still checks it.
	UnknownResolved struct {
		Name  string
		Scope any
	}
	// Updated is dispatched when Activate or Deactivate stores a value.
	Updated struct {
		Name  string
		Scope any
		Value any
	}
	// UpdatedForEveryone is dispatched by ActivateForEveryone and
	// DeactivateForEveryone.
	UpdatedForEveryone struct {
		Name  string
		Value any
	}
	// Deleted is dispatched when Forget removes a scope's value.
	Deleted struct {
		Name  string
		Scope any
	}
	// Purged is dispatched when Purge removes stored values: of Names,
	// or of every feature when Names is empty.
	Purged struct {
		Names []string
	}
)
