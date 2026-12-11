package testing

// TB is the part of the standard library's testing.TB the helpers use. A
// *testing.T or *testing.B satisfies it; a recorder that implements it can
// check the failures an assertion reports.
//
// Assertions report failures with Errorf and carry on, so a chain such as
// AssertOk().AssertJSONPath(...) reports every failed step. Helpers that
// cannot continue (a request that cannot be built, an app that fails to
// boot) call Fatalf.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
	Cleanup(fn func())
	Name() string
}
