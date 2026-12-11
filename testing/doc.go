// Package testing provides the helpers applications use in their own tests:
// a test application harness, an in-process HTTP test client with response
// assertions, fluent JSON assertions, and time travel. It is the
// equivalent of the source framework's Foundation\Testing and Testing
// components. Import it with an alias, since its name matches the
// standard library's:
//
//	import gtest "github.com/samehelhawary/golara-framework/testing"
//
//	func TestCreatePost(t *testing.T) {
//		t.Parallel()
//		app := gtest.NewApp(t, bootstrap.App, gtest.Config("app.debug", true))
//
//		app.PostJSON("/posts", map[string]any{"title": "Hi"}).
//			AssertCreated().
//			AssertJSON(func(j *gtest.JSON) { j.Where("data.title", "Hi").Has("data.id").Etc() })
//	}
//
// # Isolation
//
// Each NewApp call boots its own application: its own container, config,
// fake clock and client state (headers, cookies). Tests that call
// t.Parallel therefore do not interfere, except through process-wide
// state such as foundation.Default, which the latest test app replaces.
//
// # Requests
//
// Requests run in-process through the application's HTTP handler with
// net/http/httptest; nothing listens on a port. Cookies the application
// sets are kept and sent back, so sessions carry over between requests of
// one test. Cookies given to WithCookie are encrypted for the
// EncryptCookies middleware when the application has a key.
//
// For a single handler tested without an application, the lighter
// http/httptest package builds requests and asserts on the recorder.
//
// # Assertions
//
// Assertions report failures with t.Errorf and return the response, so a
// chain reports every failed step. Helpers that cannot continue (a request
// body that cannot be encoded, an application that fails to boot) call
// t.Fatalf.
package testing
