package katana

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"strings"
	"sync"
)

// This file is the per-render state behind layouts, stacks, @once and
// fragments: the source framework's ManagesLayouts, ManagesStacks and
// ManagesFragments, kept on the Writer (not in a global factory), so
// includes and layouts called with the same Writer share it and
// concurrent renders never do.

var (
	errStopSection  = errors.New("katana: cannot end a section without first starting one")
	errStopPush     = errors.New("katana: cannot end a push stack without first starting one")
	errStopPrepend  = errors.New("katana: cannot end a prepend operation without first starting one")
	errStopFragment = errors.New("katana: cannot end a fragment without first starting one")
)

// open is a capture in progress: its name and where its output starts.
type open struct {
	name    string
	start   int
	prepend bool // for the push stack: a @prepend
}

// renderState is allocated on first use; Reset drops it.
type renderState struct {
	sections     map[string]string
	sectionStack []open
	lastSection  string
	pushes       map[string]string
	prepends     map[string]string
	pushStack    []open
	once         map[string]struct{}

	fragmentStack []open
	fragments     map[string]string
	collect       bool
	collectNames  map[string]bool // nil: every fragment
}

func (w *Writer) st() *renderState {
	if w.state == nil {
		w.state = &renderState{}
	}
	return w.state
}

// capture returns what was written since start and removes it.
func (w *Writer) capture(start int) string {
	if start > len(w.buf) {
		return ""
	}
	s := string(w.buf[start:])
	w.buf = w.buf[:start]
	return s
}

// parentSalt makes @parent placeholders unguessable, as the source
// framework salts them with a random string.
var parentSalt = sync.OnceValue(func() string {
	var b [10]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
})

// parentPlaceholder returns the marker @parent leaves in the section
// name, replaced by the parent's content when the section is extended
// (the source framework's Factory::parentPlaceholder).
func parentPlaceholder(name string) string {
	h := fnv.New128a()
	h.Write([]byte(parentSalt()))
	h.Write([]byte(name))
	return "##parent-placeholder-" + hex.EncodeToString(h.Sum(nil)) + "##"
}

// escaped returns v converted and escaped as an echo.
func escaped(v any) string {
	var t Writer
	Escape(&t, v)
	return string(t.buf)
}

// unescaped returns v converted as a raw echo.
func unescaped(v any) string {
	var t Writer
	Unescaped(&t, v)
	return string(t.buf)
}

// StartSection begins capturing the section name (@section('name')).
func (w *Writer) StartSection(name string) {
	s := w.st()
	s.sectionStack = append(s.sectionStack, open{name: name, start: len(w.buf)})
	s.lastSection = name
}

// SetSection sets the section name to content, escaped as an echo
// (@section('name', content)), extending an existing section as
// StopSection does.
func (w *Writer) SetSection(name string, content any) {
	s := w.st()
	s.lastSection = name
	s.extendSection(name, escaped(content))
}

func (s *renderState) extendSection(name, content string) {
	if s.sections == nil {
		s.sections = map[string]string{}
	}
	if have, ok := s.sections[name]; ok {
		content = strings.ReplaceAll(have, parentPlaceholder(name), content)
	}
	s.sections[name] = content
}

// popSection ends the innermost section, returning it and its content.
func (w *Writer) popSection() (string, string, bool) {
	s := w.st()
	n := len(s.sectionStack)
	if n == 0 {
		w.Fail(errStopSection)
		return "", "", false
	}
	top := s.sectionStack[n-1]
	s.sectionStack = s.sectionStack[:n-1]
	return top.name, w.capture(top.start), true
}

// StopSection ends the innermost section (@endsection / @stop) and
// returns its name. Without overwrite, content already stored for the
// section (from a child view, rendered first) wins and this content
// fills its @parent placeholder; with overwrite (@overwrite) it replaces
// it.
func (w *Writer) StopSection(overwrite bool) string {
	name, content, ok := w.popSection()
	if !ok {
		return ""
	}
	s := w.state
	if overwrite {
		if s.sections == nil {
			s.sections = map[string]string{}
		}
		s.sections[name] = content
	} else {
		s.extendSection(name, content)
	}
	return name
}

// AppendSection ends the innermost section, appending to any stored
// content (@append), and returns its name.
func (w *Writer) AppendSection() string {
	name, content, ok := w.popSection()
	if !ok {
		return ""
	}
	s := w.state
	if s.sections == nil {
		s.sections = map[string]string{}
	}
	s.sections[name] += content
	return name
}

// YieldSection ends the innermost section and writes its content (@show).
func (w *Writer) YieldSection() {
	if w.state == nil || len(w.state.sectionStack) == 0 {
		return
	}
	w.Yield(w.StopSection(false))
}

// yieldContent returns what @yield writes for the section name.
func (w *Writer) yieldContent(name string, def []any) string {
	content := ""
	if len(def) > 0 {
		content = escaped(def[0])
	}
	if w.state != nil {
		if have, ok := w.state.sections[name]; ok {
			content = have
		}
	}
	if !strings.Contains(content, "##parent-placeholder-") && !strings.Contains(content, "@@parent") {
		return content
	}
	content = strings.ReplaceAll(content, "@@parent", "--parent--holder--")
	content = strings.ReplaceAll(content, parentPlaceholder(name), "")
	return strings.ReplaceAll(content, "--parent--holder--", "@parent")
}

// Yield writes the section name, or def (escaped as an echo) when it is
// not defined (@yield('name', def)). Placeholders of @parent left in the
// content are removed.
func (w *Writer) Yield(name string, def ...any) {
	w.buf = append(w.buf, w.yieldContent(name, def)...)
}

// SectionFilled reports whether the section name yields more than
// whitespace (@hasSection; @sectionMissing is its negation).
func (w *Writer) SectionFilled(name string) bool {
	return strings.TrimSpace(w.yieldContent(name, nil)) != ""
}

// Parent writes the @parent placeholder of the last section started
// (the source framework uses the last @section compiled before it).
func (w *Writer) Parent() {
	name := ""
	if w.state != nil {
		name = w.state.lastSection
	}
	w.buf = append(w.buf, parentPlaceholder(name)...)
}

// HasSection reports whether the section name is defined (the source
// framework's Factory::hasSection; the @hasSection directive uses
// SectionFilled).
func (w *Writer) HasSection(name string) bool {
	if w.state == nil {
		return false
	}
	_, ok := w.state.sections[name]
	return ok
}

// Section returns the stored content of section name.
func (w *Writer) Section(name string) (HTML, bool) {
	if w.state == nil {
		return "", false
	}
	s, ok := w.state.sections[name]
	return HTML(s), ok
}

// FlushSections forgets every section (the source framework's
// flushSections).
func (w *Writer) FlushSections() {
	if w.state != nil {
		w.state.sections = nil
		w.state.sectionStack = nil
	}
}

// StartPush begins capturing content for the stack name (@push).
func (w *Writer) StartPush(name string) {
	s := w.st()
	s.pushStack = append(s.pushStack, open{name: name, start: len(w.buf)})
}

// PushValue pushes v, unescaped, onto the stack name (@push('name', v)).
func (w *Writer) PushValue(name string, v any) { w.st().extendPush(name, unescaped(v)) }

// PrependValue prepends v, unescaped, to the stack name
// (@prepend('name', v)).
func (w *Writer) PrependValue(name string, v any) { w.st().extendPrepend(name, unescaped(v)) }

func (s *renderState) extendPush(name, content string) {
	if s.pushes == nil {
		s.pushes = map[string]string{}
	}
	s.pushes[name] += content
}

func (s *renderState) extendPrepend(name, content string) {
	if s.prepends == nil {
		s.prepends = map[string]string{}
	}
	s.prepends[name] = content + s.prepends[name]
}

func (w *Writer) popPush(prepend bool) {
	s := w.st()
	n := len(s.pushStack)
	if n == 0 {
		if prepend {
			w.Fail(errStopPrepend)
		} else {
			w.Fail(errStopPush)
		}
		return
	}
	top := s.pushStack[n-1]
	s.pushStack = s.pushStack[:n-1]
	content := w.capture(top.start)
	if prepend {
		s.extendPrepend(top.name, content)
	} else {
		s.extendPush(top.name, content)
	}
}

// StopPush ends the innermost @push.
func (w *Writer) StopPush() { w.popPush(false) }

// StartPrepend begins capturing content prepended to the stack name
// (@prepend).
func (w *Writer) StartPrepend(name string) {
	s := w.st()
	s.pushStack = append(s.pushStack, open{name: name, start: len(w.buf), prepend: true})
}

// StopPrepend ends the innermost @prepend.
func (w *Writer) StopPrepend() { w.popPush(true) }

// Stack writes the stack name: its prepends (last first), then its
// pushes in order, or def when it is empty (@stack('name', def)). The
// default is written unescaped, as the source framework echoes it.
func (w *Writer) Stack(name string, def ...any) {
	if !w.HasStack(name) {
		if len(def) > 0 {
			Unescaped(w, def[0])
		}
		return
	}
	w.buf = append(w.buf, w.state.prepends[name]...)
	w.buf = append(w.buf, w.state.pushes[name]...)
}

// HasStack reports whether the stack name has content (@hasstack).
func (w *Writer) HasStack(name string) bool {
	if w.state == nil {
		return false
	}
	_, pushed := w.state.pushes[name]
	_, prepended := w.state.prepends[name]
	return pushed || prepended
}

// FlushStacks forgets every stack (the source framework's flushStacks).
func (w *Writer) FlushStacks() {
	if w.state != nil {
		w.state.pushes, w.state.prepends, w.state.pushStack = nil, nil, nil
	}
}

// Once reports whether id is seen for the first time in this render
// (@once, @pushOnce); generated code passes a compile-time id.
func (w *Writer) Once(id string) bool {
	s := w.st()
	if _, seen := s.once[id]; seen {
		return false
	}
	if s.once == nil {
		s.once = map[string]struct{}{}
	}
	s.once[id] = struct{}{}
	return true
}

// CollectFragments makes the render record the named fragments (all of
// them when names is empty), for rendering a view's fragments only.
func (w *Writer) CollectFragments(names ...string) {
	s := w.st()
	s.collect = true
	s.collectNames = nil
	if len(names) > 0 {
		s.collectNames = make(map[string]bool, len(names))
		for _, n := range names {
			s.collectNames[n] = true
		}
	}
}

// StartFragment begins the fragment name (@fragment('name')).
func (w *Writer) StartFragment(name string) {
	s := w.st()
	s.fragmentStack = append(s.fragmentStack, open{name: name, start: len(w.buf)})
}

// StopFragment ends the innermost fragment (@endfragment); its content
// stays in the output and is recorded when collected.
func (w *Writer) StopFragment() {
	s := w.st()
	n := len(s.fragmentStack)
	if n == 0 {
		w.Fail(errStopFragment)
		return
	}
	top := s.fragmentStack[n-1]
	s.fragmentStack = s.fragmentStack[:n-1]
	if !s.collect || s.collectNames != nil && !s.collectNames[top.name] || top.start > len(w.buf) {
		return
	}
	if s.fragments == nil {
		s.fragments = map[string]string{}
	}
	s.fragments[top.name] = string(w.buf[top.start:])
}

// Fragment returns the recorded content of a collected fragment.
func (w *Writer) Fragment(name string) (HTML, bool) {
	if w.state == nil {
		return "", false
	}
	s, ok := w.state.fragments[name]
	return HTML(s), ok
}
