package katana

import "context"

// TakeProp removes the attributes named names (a prop's name and its
// kebab-case) from bag and, unless given (the prop was set otherwise),
// stores the first one found, converted with [As], in *dst. A nil value
// leaves *dst unchanged. It returns the value and false when that value
// does not convert. Generated components call it to take the props they
// receive as attributes.
func TakeProp[T any](bag *Attributes, dst *T, given bool, names ...string) (any, bool) {
	var found any
	ok := false
	for _, n := range names {
		if v, has := bag.Lookup(n); has {
			found, ok = v, true
			break
		}
	}
	if !ok {
		return nil, true
	}
	*bag = bag.Without(names...)
	if given || found == nil {
		return nil, true
	}
	v, conv := As[T](found)
	if !conv {
		return found, false
	}
	*dst = v
	return nil, true
}

// SlotOf returns v as a slot (see [As]): a Slot as it is, HTML as its
// content, text escaped; any other value formatted as {{ }} formats it.
func SlotOf(v any) Slot {
	if s, ok := As[Slot](v); ok {
		return s
	}
	w := NewWriter(context.Background())
	Escape(w, v)
	return NewSlot(HTML(w.buf), Attributes{})
}
