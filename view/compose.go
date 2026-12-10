package view

import "github.com/samehelhawary/golara-framework/katana"

// CONTRACT (Phase 5 slice 2): the view worker implements composers and
// creators here; the signature of Compose is fixed (generated code calls
// it).

// Compose runs the creators, then the composers, registered for the view
// name whose data type is D, against d, before the view renders.
// Generated views call it first thing.
func Compose[D any](w *katana.Writer, name string, d *D) {}
