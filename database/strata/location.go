package strata

import (
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// location is the time zone of model times; nil leaves them alone.
var location atomic.Pointer[time.Location]

// SetLocation sets the time zone model times are held in, the source
// framework's app.timezone: the timestamps Strata sets (created_at,
// updated_at, the soft-delete column, Touch) are in loc, and the time
// columns of the models a query loads are converted to it. The
// application sets it at boot from config app.timezone. It returns the
// previous location; nil, the default, keeps the zone of the clock and
// of the database driver.
//
// Only the zone a time is shown in changes, never its instant: a time is
// converted with time.Time.In, so what is stored and what Equal compares
// stay the same. The default JSON output of a model is in UTC whatever
// the location; a format:"..." layout and code that formats the field
// itself show the time in loc.
func SetLocation(loc *time.Location) *time.Location { return location.Swap(loc) }

// Location returns the time zone set with SetLocation, or nil.
func Location() *time.Location { return location.Load() }

// timeCol locates a time field of a model: its offset in the model
// struct, and whether the field is a time.Time or a *time.Time.
type timeCol struct {
	off     uintptr
	pointer bool
}

// zoneProbe is a time no column holds by chance.
var zoneProbe = time.Date(2001, 2, 3, 4, 5, 6, 0, time.FixedZone("strata", 3600))

// isProbe reports whether t is zoneProbe: the same instant in the same
// location. Neither check follows the location pointer, so it is safe on
// memory that may not hold a time.
func isProbe(t time.Time) bool { return t.Equal(zoneProbe) && t.Location() == zoneProbe.Location() }

// timeCols returns the time fields of the model, found once per model
// type without reflection: a column counts when its scan destination
// points into the model struct and what is found there is the time.Time
// (or *time.Time) the destination was given. That covers a pointer to
// the field and the NULL-tolerant destinations of generated code; a
// destination that keeps its time elsewhere is left alone.
func (meta *Meta[T]) timeCols() []timeCol {
	meta.zoneOnce.Do(func() {
		m := meta.New()
		base := *(*unsafe.Pointer)(unsafe.Pointer(&m))
		for i := range meta.Columns {
			dest := meta.Ptr(m, i)
			if dest == nil {
				continue
			}
			at := (*[2]unsafe.Pointer)(unsafe.Pointer(&dest))[1]
			off := uintptr(at) - uintptr(base)
			if uintptr(at) < uintptr(base) {
				continue
			}
			if _, ok := dest.(**time.Time); ok {
				if off+unsafe.Sizeof((*time.Time)(nil)) <= meta.size {
					meta.zoneCols = append(meta.zoneCols, timeCol{off: off, pointer: true})
				}
				continue
			}
			if off+unsafe.Sizeof(time.Time{}) > meta.size {
				continue
			}
			if _, ok := meta.Value(m, i).(time.Time); !ok || assign(dest, zoneProbe) != nil {
				continue
			}
			if v, ok := meta.Value(m, i).(time.Time); ok && isProbe(v) && isProbe(*(*time.Time)(at)) {
				meta.zoneCols = append(meta.zoneCols, timeCol{off: off})
			}
		}
	})
	return meta.zoneCols
}

// relocate converts the time fields of the model at base to loc, keeping
// their instants. The zero time and a nil pointer stay as they are.
func relocate(base unsafe.Pointer, cols []timeCol, loc *time.Location) {
	for _, c := range cols {
		p := (*time.Time)(unsafe.Add(base, c.off))
		if c.pointer {
			p = *(**time.Time)(unsafe.Add(base, c.off))
		}
		if p != nil && !p.IsZero() && p.Location() != loc {
			*p = p.In(loc)
		}
	}
}

// inLocation converts the time fields of m to the SetLocation zone.
func (meta *Meta[T]) inLocation(m T) {
	if loc := location.Load(); loc != nil {
		relocate(*(*unsafe.Pointer)(unsafe.Pointer(&m)), meta.timeCols(), loc)
	}
}

// table starts a builder for a Strata query: its bindings are converted
// by zoneBinding.
func table(conn *database.Connection, name string, as ...string) *query.Builder {
	return query.Table(conn, name, as...).MapBindings(zoneBinding)
}

// zoneBinding converts a time.Time or *time.Time bound to a Strata query
// to the SetLocation zone, keeping its instant, so that the database
// compares it with the times Strata writes: on SQLite, where times are
// text, a time in another zone would compare by its text. Without a
// location, and for the zero time, the value is kept.
func zoneBinding(v any) any {
	loc := location.Load()
	if loc == nil {
		return v
	}
	switch x := v.(type) {
	case time.Time:
		if !x.IsZero() && x.Location() != loc {
			return x.In(loc)
		}
	case *time.Time:
		if x != nil && !x.IsZero() && x.Location() != loc {
			t := x.In(loc)
			return &t
		}
	}
	return v
}
