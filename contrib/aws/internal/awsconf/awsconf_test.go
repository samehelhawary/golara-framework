package awsconf

import (
	"context"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestLoad(t *testing.T) {
	ctx := context.Background()
	ac, ep, err := Load(ctx, map[string]any{"key": "k", "secret": "s", "token": "t", "region": "eu-west-1", "endpoint": "http://x"}, http.DefaultClient)
	if err != nil || ep != "http://x" || ac.Region != "eu-west-1" {
		t.Fatalf("load = %v %q %v", ac.Region, ep, err)
	}
	creds, err := ac.Credentials.Retrieve(ctx)
	if err != nil || creds.AccessKeyID != "k" || creds.SecretAccessKey != "s" || creds.SessionToken != "t" {
		t.Errorf("credentials = %+v %v", creds, err)
	}
	ac, _, err = Load(ctx, map[string]any{"credentials": false}, nil)
	if err != nil || ac.Region != "us-east-1" {
		t.Fatalf("anonymous = %v %v", ac.Region, err)
	}
	// The SDK wraps the provider in a cache; anonymous credentials
	// have no key.
	if !aws.IsCredentialsProvider(ac.Credentials, aws.AnonymousCredentials{}) {
		t.Errorf("credentials = %T", ac.Credentials)
	}
	t.Setenv("AWS_PROFILE", "golara-missing-profile")
	if _, _, err := Load(ctx, map[string]any{}, nil); err == nil {
		t.Error("missing profile loaded")
	}
}

func TestValues(t *testing.T) {
	if Str(nil) != "" || Str("a") != "a" || Str(3) != "3" {
		t.Error("Str")
	}
	for v, want := range map[any]int{1: 1, int64(2): 2, 3.0: 3, "4": 4, "x": 0, true: 0} {
		if got := Int(v); got != want {
			t.Errorf("Int(%v) = %d", v, got)
		}
	}
	for v, want := range map[any]bool{true: true, "true": true, "1": true, "no": false, 1: true, 0: false, 2.0: false} {
		if got := Bool(v); got != want {
			t.Errorf("Bool(%v) = %v", v, got)
		}
	}
}
