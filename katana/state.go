package katana

// This file is the per-render state behind layouts, stacks, @once and
// fragments: the source framework's ManagesLayouts, ManagesStacks and
// ManagesFragments, kept on the Writer (not in a global factory), so
// includes and layouts called with the same Writer share it and
// concurrent renders never do.
//
// CONTRACT (Phase 5 slice 2): signatures are fixed; bodies are filled in
// by the slice 2 compiler worker.

// renderState is allocated on first use; Reset drops it.
type renderState struct{}

// StartSection begins capturing the section name (@section('name')).
func (w *Writer) StartSection(name string) { panic("katana: StartSection not implemented") }

// SetSection sets the section name to content, escaped as an echo
// (@section('name', content)), extending an existing section as
// StopSection does.
func (w *Writer) SetSection(name string, content any) { panic("katana: SetSection not implemented") }

// StopSection ends the innermost section (@endsection / @stop) and
// returns its name. Without overwrite, content already stored for the
// section (from a child view, rendered first) wins and this content
// fills its @parent placeholder; with overwrite (@overwrite) it replaces
// it.
func (w *Writer) StopSection(overwrite bool) string { panic("katana: StopSection not implemented") }

// AppendSection ends the innermost section, appending to any stored
// content (@append), and returns its name.
func (w *Writer) AppendSection() string { panic("katana: AppendSection not implemented") }

// YieldSection ends the innermost section and writes its content (@show).
func (w *Writer) YieldSection() { panic("katana: YieldSection not implemented") }

// Yield writes the section name, or def (escaped as an echo) when it is
// not defined (@yield('name', def)). Placeholders of @parent left in the
// content are removed.
func (w *Writer) Yield(name string, def ...any) { panic("katana: Yield not implemented") }

// Parent writes the @parent placeholder of the innermost open section.
func (w *Writer) Parent() { panic("katana: Parent not implemented") }

// HasSection reports whether the section name has content (@hasSection).
func (w *Writer) HasSection(name string) bool { panic("katana: HasSection not implemented") }

// Section returns the stored content of section name.
func (w *Writer) Section(name string) (HTML, bool) { panic("katana: Section not implemented") }

// StartPush begins capturing content for the stack name (@push).
func (w *Writer) StartPush(name string) { panic("katana: StartPush not implemented") }

// StopPush ends the innermost @push.
func (w *Writer) StopPush() { panic("katana: StopPush not implemented") }

// StartPrepend begins capturing content prepended to the stack name
// (@prepend).
func (w *Writer) StartPrepend(name string) { panic("katana: StartPrepend not implemented") }

// StopPrepend ends the innermost @prepend.
func (w *Writer) StopPrepend() { panic("katana: StopPrepend not implemented") }

// Stack writes the stack name: its prepends (last first), then its
// pushes in order, or def when it is empty (@stack('name', def)).
func (w *Writer) Stack(name string, def ...any) { panic("katana: Stack not implemented") }

// HasStack reports whether the stack name has content (@hasstack).
func (w *Writer) HasStack(name string) bool { panic("katana: HasStack not implemented") }

// Once reports whether id is seen for the first time in this render
// (@once, @pushOnce); generated code passes a compile-time id.
func (w *Writer) Once(id string) bool { panic("katana: Once not implemented") }

// CollectFragments makes the render record the named fragments (all of
// them when names is empty), for rendering a view's fragments only.
func (w *Writer) CollectFragments(names ...string) { panic("katana: CollectFragments not implemented") }

// StartFragment begins the fragment name (@fragment('name')).
func (w *Writer) StartFragment(name string) { panic("katana: StartFragment not implemented") }

// StopFragment ends the innermost fragment (@endfragment); its content
// stays in the output and is recorded when collected.
func (w *Writer) StopFragment() { panic("katana: StopFragment not implemented") }

// Fragment returns the recorded content of a collected fragment.
func (w *Writer) Fragment(name string) (HTML, bool) { panic("katana: Fragment not implemented") }
