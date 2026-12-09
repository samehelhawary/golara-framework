package strata

import (
	"fmt"
	"slices"
)

// Instance serialization overrides: the source framework's makeHidden,
// makeVisible, setHidden, setVisible, setAppends and append. They change
// how one model serializes; models without overrides pay nothing. Each
// change copies the model's extra state, so a copy of the model made
// before the change keeps its own rules.

// serialOverride holds a model's overrides; a nil list keeps the Meta's.
type serialOverride struct {
	hidden, visible, appends          []string
	setHidden, setVisible, setAppends bool
}

func (o *serialOverride) filter(meta interface{ lists() ([]string, []string) }) keyFilter {
	hidden, visible := meta.lists()
	if o.setHidden {
		hidden = o.hidden
	}
	if o.setVisible {
		visible = o.visible
	}
	return keyFilter{hidden: hidden, visible: visible}
}

func (o *serialOverride) appendList(meta interface{ appendNames() []string }) []string {
	if o.setAppends {
		return o.appends
	}
	return meta.appendNames()
}

func (meta *Meta[T]) lists() ([]string, []string) { return meta.Hidden, meta.Visible }

func (meta *Meta[T]) appendNames() []string { return meta.serialization().appendNames }

// override applies fn to a copy of m's overrides and installs the copy.
func override[T any](m *T, fn func(meta *Meta[T], o *serialOverride) error) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	st := meta.State(m)
	var x stateExtra
	if st.extra != nil {
		x = *st.extra
	}
	o := serialOverride{}
	if x.serial != nil {
		o = *x.serial
	}
	if err := fn(meta, &o); err != nil {
		return err
	}
	x.serial = &o
	st.extra = &x
	return nil
}

// currentHidden and currentVisible return the effective lists.
func (o *serialOverride) currentHidden(meta interface{ lists() ([]string, []string) }) []string {
	if o.setHidden {
		return o.hidden
	}
	h, _ := meta.lists()
	return h
}

func (o *serialOverride) currentVisible(meta interface{ lists() ([]string, []string) }) []string {
	if o.setVisible {
		return o.visible
	}
	_, v := meta.lists()
	return v
}

// union returns a new list of a's keys followed by b's new ones.
func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, k := range b {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// MakeHidden hides keys of m's serialized output, in addition to the
// hidden ones (the source framework's makeHidden). Keys are column names,
// aggregate and append names, "pivot" and snake_case relation names.
func MakeHidden[T any](m *T, keys ...string) error {
	return override(m, func(meta *Meta[T], o *serialOverride) error {
		o.hidden, o.setHidden = union(o.currentHidden(meta), keys), true
		return nil
	})
}

// MakeVisible shows keys of m that are hidden, adding them to the visible
// keys when m has some (the source's makeVisible).
func MakeVisible[T any](m *T, keys ...string) error {
	return override(m, func(meta *Meta[T], o *serialOverride) error {
		hidden := slices.DeleteFunc(slices.Clone(o.currentHidden(meta)), func(k string) bool { return slices.Contains(keys, k) })
		o.hidden, o.setHidden = hidden, true
		if visible := o.currentVisible(meta); len(visible) > 0 {
			o.visible, o.setVisible = union(visible, keys), true
		}
		return nil
	})
}

// MakeHiddenIf and MakeVisibleIf apply MakeHidden or MakeVisible when cond
// is true (the source's makeHiddenIf/makeVisibleIf).
func MakeHiddenIf[T any](cond bool, m *T, keys ...string) error {
	if !cond {
		return nil
	}
	return MakeHidden(m, keys...)
}

// MakeVisibleIf applies MakeVisible when cond is true.
func MakeVisibleIf[T any](cond bool, m *T, keys ...string) error {
	if !cond {
		return nil
	}
	return MakeVisible(m, keys...)
}

// SetHidden replaces m's hidden keys (the source's setHidden).
func SetHidden[T any](m *T, keys ...string) error {
	return override(m, func(_ *Meta[T], o *serialOverride) error {
		o.hidden, o.setHidden = slices.Clone(keys), true
		return nil
	})
}

// SetVisible replaces m's visible keys; none shows every key that is not
// hidden (the source's setVisible).
func SetVisible[T any](m *T, keys ...string) error {
	return override(m, func(_ *Meta[T], o *serialOverride) error {
		o.visible, o.setVisible = slices.Clone(keys), true
		return nil
	})
}

// MergeHidden and MergeVisible add keys to m's hidden or visible keys
// (the source's mergeHidden/mergeVisible).
func MergeHidden[T any](m *T, keys ...string) error { return MakeHidden(m, keys...) }

// MergeVisible adds keys to m's visible keys.
func MergeVisible[T any](m *T, keys ...string) error {
	return override(m, func(meta *Meta[T], o *serialOverride) error {
		o.visible, o.setVisible = union(o.currentVisible(meta), keys), true
		return nil
	})
}

// SetAppends replaces m's appends with names, which must be appends of
// the model (Meta.Appends; the appends= option); none turns appends off
// (the source's setAppends).
func SetAppends[T any](m *T, names ...string) error {
	return override(m, func(meta *Meta[T], o *serialOverride) error {
		if err := checkAppends(meta, names); err != nil {
			return err
		}
		o.appends, o.setAppends = slices.Clone(names), true
		return nil
	})
}

// AddAppends adds names to m's appends (the source's append).
func AddAppends[T any](m *T, names ...string) error {
	return override(m, func(meta *Meta[T], o *serialOverride) error {
		if err := checkAppends(meta, names); err != nil {
			return err
		}
		o.appends, o.setAppends = union(o.appendList(meta), names), true
		return nil
	})
}

// checkAppends refuses names that are not appends of the model: Go
// cannot call an accessor by name.
func checkAppends[T any](meta *Meta[T], names []string) error {
	known := meta.appendNames()
	for _, n := range names {
		if !slices.Contains(known, n) {
			return fmt.Errorf("strata: %s has no append %q; list it in the appends= option", meta.Name, n)
		}
	}
	return nil
}

// Hidden returns the keys hidden in m's serialized output.
func Hidden[T any](m *T) []string {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	if o := meta.overrideOf(m); o != nil {
		return slices.Clone(o.currentHidden(meta))
	}
	return slices.Clone(meta.Hidden)
}

// Visible returns the visible keys of m (none: every key not hidden).
func Visible[T any](m *T) []string {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	if o := meta.overrideOf(m); o != nil {
		return slices.Clone(o.currentVisible(meta))
	}
	return slices.Clone(meta.Visible)
}

// Appends returns the appends of m.
func Appends[T any](m *T) []string {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	if o := meta.overrideOf(m); o != nil {
		return slices.Clone(o.appendList(meta))
	}
	return slices.Clone(meta.appendNames())
}

func (meta *Meta[T]) overrideOf(m *T) *serialOverride {
	if st := meta.State(m); st.extra != nil {
		return st.extra.serial
	}
	return nil
}

// eachModel applies fn to every model of ms (the source's collection
// makeHidden, makeVisible, setVisible, setHidden, append).
func eachModel[T any](ms []T, fn func(*T) error) error {
	for i := range ms {
		if err := fn(&ms[i]); err != nil {
			return err
		}
	}
	return nil
}

// MakeHiddenMany applies MakeHidden to every model.
func MakeHiddenMany[T any](ms []T, keys ...string) error {
	return eachModel(ms, func(m *T) error { return MakeHidden(m, keys...) })
}

// MakeVisibleMany applies MakeVisible to every model.
func MakeVisibleMany[T any](ms []T, keys ...string) error {
	return eachModel(ms, func(m *T) error { return MakeVisible(m, keys...) })
}

// SetHiddenMany applies SetHidden to every model.
func SetHiddenMany[T any](ms []T, keys ...string) error {
	return eachModel(ms, func(m *T) error { return SetHidden(m, keys...) })
}

// SetVisibleMany applies SetVisible to every model.
func SetVisibleMany[T any](ms []T, keys ...string) error {
	return eachModel(ms, func(m *T) error { return SetVisible(m, keys...) })
}

// AddAppendsMany applies AddAppends to every model.
func AddAppendsMany[T any](ms []T, names ...string) error {
	return eachModel(ms, func(m *T) error { return AddAppends(m, names...) })
}
