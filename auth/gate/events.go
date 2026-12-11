package gate

// Evaluated is dispatched after every check, the source framework's
// Auth\Access\Events\GateEvaluated. It is built only when something
// listens for it.
type Evaluated struct {
	User      any // nil for a guest
	Ability   string
	Result    Response // the raw result: the zero Response when nothing decided
	Arguments []any
}
