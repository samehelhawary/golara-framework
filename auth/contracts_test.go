package auth

import "testing"

func TestCredentialsPassword(t *testing.T) {
	if p, ok := (Credentials{"password": "secret"}).Password(); !ok || p != "secret" {
		t.Error("password")
	}
	if _, ok := (Credentials{"password": nil}).Password(); ok {
		t.Error("nil password")
	}
	if _, ok := (Credentials{}).Password(); ok {
		t.Error("missing password")
	}
}
