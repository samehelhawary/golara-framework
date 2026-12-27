package routing

import (
	"runtime"
	"strings"
)

// routingPkg prefixes the names of this package's functions and methods
// (github.com/…/routing.(*Router).Get), but not its subpackages'.
var routingPkg = packagePrefix()

// packagePrefix returns this function's name up to its last dot:
// github.com/…/routing.packagePrefix → github.com/…/routing.
func packagePrefix() string {
	pc, _, _, _ := runtime.Caller(0)
	name := runtime.FuncForPC(pc).Name()
	return name[:strings.LastIndex(name, ".")+1]
}

// callerOutsideRouting returns the file and line of the first caller
// that is not in the routing package.
func callerOutsideRouting() (string, int) {
	var pcs [32]uintptr
	n := runtime.Callers(3, pcs[:]) // skip Callers, this and addRoute
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if f.Function != "" && !strings.HasPrefix(f.Function, routingPkg) {
			return f.File, f.Line
		}
		if !more {
			return "", 0
		}
	}
}
