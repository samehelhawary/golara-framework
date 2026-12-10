package view

import (
	"errors"
	"fmt"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
)

// ErrComponentNotFound reports a component name no registered view
// resolves.
var ErrComponentNotFound = errors.New("view: component not found")

// ComponentView returns the view a component name resolves to, as
// <x-name> resolves it: components.<name>, then components.<name>.index,
// then components.<name>.<last segment of name> ("/" and ":" in name
// read as "."). It reports false when none is registered.
func ComponentView(name string) (string, bool) {
	base := "components." + strings.NewReplacer("/", ".", ":", ".").Replace(name)
	last := base[strings.LastIndex(base, ".")+1:]
	for _, v := range []string{base, base + ".index", base + "." + last} {
		if Exists(v) {
			return v, true
		}
	}
	return "", false
}

// Component renders the component name resolves to (see ComponentView)
// with the tag's attributes and slots: <x-dynamic-component>. The
// component's props are taken from attrs (by name or kebab-case name,
// converted with katana.As) and removed from them; a named slot fills
// the prop of the same name when there is one, else it goes to the
// component's Slots. A name no view resolves is an error wrapping
// ErrComponentNotFound.
func Component(w *katana.Writer, name string, attrs katana.Attributes, slot katana.Slot, slots map[string]katana.Slot) error {
	v, ok := ComponentView(name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrComponentNotFound, name)
	}
	return Include(w, v, map[string]any{"attributes": attrs, "slot": slot, "slots": slots})
}
