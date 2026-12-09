package validation

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http/client"
)

// Ports ValidationNotPwnedVerifierTest of the source framework.

const pwSuffix = "1E4C9B93F3F0682250B6CF8331B7EE68FD8" // sha1("password") = 5BAA6 + suffix

func TestNotPwnedVerifierEmptyValueFails(t *testing.T) {
	f := client.Fake(t)
	if (&NotPwnedVerifier{}).Verify(context.Background(), "", 0) {
		t.Error("empty value verified")
	}
	f.AssertSentCount(t, 0)
}

func TestNotPwnedVerifierFindsLeakedPassword(t *testing.T) {
	f := client.Fake(t, client.FakeMap{
		"https://api.pwnedpasswords.com/range/5BAA6": "0018A45C4D1DEF81644B54AB7F969B88D65:1\r\n" + pwSuffix + ":3861493\r\n00D4F6E8FA6EECAD2A3AA415EEC418D38EC:2",
	})
	v := &NotPwnedVerifier{}
	if v.Verify(context.Background(), "password", 0) {
		t.Error("leaked password verified")
	}
	if !v.Verify(context.Background(), "password", 3861493) {
		t.Error("count at the threshold should pass")
	}
	f.AssertSent(t, func(r *client.Request, _ *client.Response) bool {
		return r.URL() == "https://api.pwnedpasswords.com/range/5BAA6" &&
			len(r.Header("Add-Padding")) == 1 && r.Header("Add-Padding")[0] == "true"
	})
}

func TestNotPwnedVerifierUnknownPasswordPasses(t *testing.T) {
	client.Fake(t, client.FakeMap{"*": "0018A45C4D1DEF81644B54AB7F969B88D65:1\nnot-a-line\n" + pwSuffix + ":x"})
	if !(&NotPwnedVerifier{}).Verify(context.Background(), "password", 0) {
		t.Error("unparseable count should not fail")
	}
	if !(&NotPwnedVerifier{}).Verify(context.Background(), "another", 0) {
		t.Error("unknown password failed")
	}
}

func TestNotPwnedVerifierFailsOpen(t *testing.T) {
	var reported error
	client.Fake(t, client.FakeMap{"*": client.FailedConnection("down")})
	v := &NotPwnedVerifier{OnError: func(_ context.Context, err error) { reported = err }, Timeout: time.Second}
	if !v.Verify(context.Background(), "password", 0) {
		t.Error("connection failure should pass")
	}
	if reported == nil {
		t.Error("error not reported")
	}
	// Without OnError the failure is silent.
	if !(&NotPwnedVerifier{}).Verify(context.Background(), "password", 0) {
		t.Error("connection failure should pass")
	}

	client.Fake(t, client.FakeMap{"*": client.ResponseOf(pwSuffix+":10", 500)})
	if !(&NotPwnedVerifier{}).Verify(context.Background(), "password", 0) {
		t.Error("a server error should pass")
	}
}

func TestNotPwnedVerifierCustomClientAndURL(t *testing.T) {
	f := client.NewFactory().Fake(client.FakeMap{"https://mirror.test/range/5BAA6": pwSuffix + ":5"})
	v := &NotPwnedVerifier{Client: f, URL: "https://mirror.test/range/"}
	if v.Verify(context.Background(), "password", 1) {
		t.Error("custom mirror ignored")
	}
}

type fakeVerifier struct{ ok bool }

func (f fakeVerifier) Verify(context.Context, string, int) bool { return f.ok }

func TestSetUncompromisedVerifier(t *testing.T) {
	if _, ok := DefaultUncompromisedVerifier().(*NotPwnedVerifier); !ok {
		t.Error("default is not NotPwnedVerifier")
	}
	SetUncompromisedVerifier(fakeVerifier{ok: true})
	t.Cleanup(func() { SetUncompromisedVerifier(nil) })
	if _, ok := DefaultUncompromisedVerifier().(fakeVerifier); !ok {
		t.Error("verifier not replaced")
	}
	SetUncompromisedVerifier(nil)
	if _, ok := DefaultUncompromisedVerifier().(*NotPwnedVerifier); !ok {
		t.Error("nil did not restore the default")
	}
}
