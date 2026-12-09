package errors

import (
	"fmt"
	"io"
	"net/http"
	"testing"
)

func TestHTTPError(t *testing.T) {
	tests := []struct {
		name       string
		err        *HTTPError
		wantMsg    string
		wantStatus int
	}{
		{"status text by default", HTTP(404), "Not Found", 404},
		{"custom message", HTTP(403, "Nope"), "Nope", 403},
		{"unknown status", HTTP(599), "HTTP error 599", 599},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.wantMsg {
				t.Errorf("Error() = %q, want %q", got, tt.wantMsg)
			}
			if got := StatusOf(tt.err); got != tt.wantStatus {
				t.Errorf("StatusOf = %d, want %d", got, tt.wantStatus)
			}
		})
	}
}

func TestHTTPErrorWrapAndHeaders(t *testing.T) {
	e := HTTP(503).Wrap(io.EOF).WithHeader("Retry-After", "60")
	if !Is(e, io.EOF) {
		t.Error("wrapped cause not found by Is")
	}
	if e.Headers.Get("Retry-After") != "60" {
		t.Error("header not set")
	}
	wrapped := fmt.Errorf("handler: %w", e)
	if StatusOf(wrapped) != 503 {
		t.Errorf("StatusOf(wrapped) = %d, want 503", StatusOf(wrapped))
	}
	got, ok := AsType[*HTTPError](wrapped)
	if !ok || got != e {
		t.Error("AsType did not find the *HTTPError")
	}
}

func TestStatusOf(t *testing.T) {
	if StatusOf(nil) != http.StatusOK {
		t.Error("nil error should map to 200")
	}
	if StatusOf(New("boom")) != http.StatusInternalServerError {
		t.Error("plain error should map to 500")
	}
}

func TestAbortHelpers(t *testing.T) {
	// Source: FoundationHelpersTest::testAbortReceivesCodeAsInteger
	if err := AbortIf(false, 403); err != nil {
		t.Errorf("AbortIf(false) = %v, want nil", err)
	}
	if err := AbortIf(true, 403, "Forbidden!"); StatusOf(err) != 403 || err.Error() != "Forbidden!" {
		t.Errorf("AbortIf(true) = %v", err)
	}
	if err := AbortUnless(true, 404); err != nil {
		t.Errorf("AbortUnless(true) = %v, want nil", err)
	}
	if err := AbortUnless(false, 404); StatusOf(err) != 404 {
		t.Errorf("AbortUnless(false) = %v", err)
	}
	if err := Abort(418); StatusOf(err) != 418 {
		t.Errorf("Abort(418) = %v", err)
	}
}

func TestRecover(t *testing.T) {
	run := func(fn func()) (err error) {
		defer Recover(&err)
		fn()
		return nil
	}

	if err := run(func() {}); err != nil {
		t.Fatalf("no panic: err = %v", err)
	}

	err := run(func() { panic("kaboom") })
	pe, ok := AsType[*PanicError](err)
	if !ok {
		t.Fatalf("err = %v, want *PanicError", err)
	}
	if pe.Value != "kaboom" || pe.Error() != "panic: kaboom" || len(pe.Stack) == 0 {
		t.Errorf("unexpected PanicError: %+v", pe)
	}
	if pe.Unwrap() != nil {
		t.Error("non-error panic value should not unwrap")
	}

	err = run(func() { panic(io.ErrUnexpectedEOF) })
	if !Is(err, io.ErrUnexpectedEOF) {
		t.Error("panic with an error value should unwrap to it")
	}
}

func TestStdlibReexports(t *testing.T) {
	base := New("base")
	wrapped := Errorf("wrap: %w", base)
	if !Is(wrapped, base) || Unwrap(wrapped) != base { //nolint:errorlint // checks Unwrap returns the exact value
		t.Error("Is/Unwrap re-exports broken")
	}
	var target *HTTPError
	if As(Join(base, HTTP(400)), &target) == false || target.Status != 400 {
		t.Error("As/Join re-exports broken")
	}
}
