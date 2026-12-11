package gate_test

import (
	stderrors "errors"
	"maps"
	"testing"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/errors"
)

// Ported from tests/Auth/AuthAccessResponseTest.php and
// AuthHandlesAuthorizationTest.php.

func authErr(t *testing.T, err error) *gate.AuthorizationError {
	t.Helper()
	ae, ok := errors.AsType[*gate.AuthorizationError](err)
	if !ok {
		t.Fatalf("err = %v, want *AuthorizationError", err)
	}
	return ae
}

func TestResponseAllow(t *testing.T) {
	r := gate.Allow("some message").WithCode("some_code")
	if !r.Allowed() || r.Denied() || !r.Decided() {
		t.Fatal("Allow is not allowed")
	}
	if r.Message() != "some message" || r.Code() != "some_code" {
		t.Fatalf("message/code = %q/%q", r.Message(), r.Code())
	}
	if r.Authorize() != nil {
		t.Fatal("Authorize on an allowed response failed")
	}
}

func TestResponseDeny(t *testing.T) {
	r := gate.Deny("some message").WithCode("some_code")
	if r.Allowed() || !r.Denied() {
		t.Fatal("Deny is allowed")
	}
	if r.Message() != "some message" || r.Code() != "some_code" || r.Status() != 0 {
		t.Fatalf("message/code/status = %q/%q/%d", r.Message(), r.Code(), r.Status())
	}
	if gate.Deny().Message() != "" {
		t.Fatal("Deny() has a message")
	}
}

func TestResponseZeroIsUndecidedAndDenied(t *testing.T) {
	var r gate.Response
	if r.Decided() || r.Allowed() || !r.Denied() || gate.Abstain() != r {
		t.Fatal("zero response")
	}
}

func TestAuthorizeSetsNoStatus(t *testing.T) {
	ae := authErr(t, gate.Deny("foo").WithCode("3").Authorize())
	if ae.Status() != 0 || ae.HasStatus() || ae.Response().Message() != "foo" || ae.Message() != "foo" || ae.Code() != "3" {
		t.Fatalf("error = %+v", ae)
	}
	if ae.StatusCode() != 403 || errors.StatusOf(ae) != 403 || ae.Error() != "foo" {
		t.Fatalf("status %d, Error %q", ae.StatusCode(), ae.Error())
	}
}

func TestAuthorizeSetsStatus(t *testing.T) {
	cases := []struct {
		r       gate.Response
		status  int
		msg     string
		respMsg string
		code    string
	}{
		{gate.Deny("foo").WithCode("3").WithStatus(418), 418, "foo", "foo", "3"},
		{gate.Deny("foo").WithCode("3").AsNotFound(), 404, "foo", "foo", "3"},
		{gate.DenyWithStatus(444), 444, gate.DefaultMessage, "", ""},
		{gate.DenyWithStatus(444, "foo").WithCode("3"), 444, "foo", "foo", "3"},
		{gate.DenyAsNotFound(), 404, gate.DefaultMessage, "", ""},
		{gate.DenyAsNotFound("foo").WithCode("3"), 404, "foo", "foo", "3"},
	}
	for i, tc := range cases {
		ae := authErr(t, tc.r.Authorize())
		if ae.Status() != tc.status || !ae.HasStatus() || ae.StatusCode() != tc.status {
			t.Errorf("%d: status %d", i, ae.Status())
		}
		if ae.Message() != tc.msg || ae.Response().Message() != tc.respMsg || ae.Code() != tc.code {
			t.Errorf("%d: message %q response %q code %q", i, ae.Message(), ae.Response().Message(), ae.Code())
		}
	}
}

func TestAuthorizationErrorRendersStatusText(t *testing.T) {
	if got := gate.DenyAsNotFound().Authorize().Error(); got != "Not Found" {
		t.Fatalf("Error = %q", got)
	}
	if got := gate.DenyWithStatus(499).Authorize().Error(); got != "Whoops, looks like something went wrong." {
		t.Fatalf("Error = %q", got)
	}
	if got := gate.Deny().Authorize().Error(); got != gate.DefaultMessage {
		t.Fatalf("Error = %q", got)
	}
	var sr errors.ShouldntReport
	if !stderrors.As(gate.Deny().Authorize(), &sr) {
		t.Fatal("authorization errors are reported")
	}
}

func TestAuthorizationErrorCopies(t *testing.T) {
	ae := gate.NewAuthorizationError("Not allowed.", "some_code")
	nf := ae.AsNotFound()
	if ae.HasStatus() || nf.Status() != 404 || nf.Code() != "some_code" || nf.Message() != "Not allowed." {
		t.Fatalf("AsNotFound = %+v (original %+v)", nf, ae)
	}
	if gate.NewAuthorizationError("", "").Message() != gate.DefaultMessage {
		t.Fatal("default message")
	}
}

func TestResponseString(t *testing.T) {
	if gate.Allow("some data").String() != "some data" || gate.Deny().String() != "" {
		t.Fatal("String")
	}
	if r := gate.Deny().WithMessage("m"); r.Message() != "m" {
		t.Fatal("WithMessage")
	}
}

func TestResponseToMap(t *testing.T) {
	got := gate.Deny("Not allowed.").WithCode("some_code").ToMap()
	want := map[string]any{"allowed": false, "message": "Not allowed.", "code": "some_code"}
	if !maps.Equal(got, want) {
		t.Fatalf("ToMap = %v", got)
	}
}

func TestWhen(t *testing.T) {
	if !gate.When(true).Allowed() || gate.When(false).Allowed() || !gate.When(false).Decided() {
		t.Fatal("When")
	}
}
