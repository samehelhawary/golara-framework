package example

import (
	"strconv"

	"github.com/samehelhawary/golara-framework/katana"
)

// money writes cents as a price (a custom directive: @money(cents)).
//
//katana:directive money
func money(w *katana.Writer, cents int) {
	katana.Escape(w, "$"+strconv.Itoa(cents/100)+"."+strconv.Itoa(cents%100/10)+strconv.Itoa(cents%10))
}

// beta reports whether a feature flag is on (a custom condition:
// @beta('x') … @endbeta).
//
//katana:if beta
func beta(w *katana.Writer, feature string) bool {
	on, _ := katana.Session(w, "beta."+feature)
	return on == true
}

// Greeter is a service @inject resolves.
type Greeter struct{ Greeting string }
