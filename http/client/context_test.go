package client

import (
	"context"
	"testing"
)

func TestWithFactoryScopesTheDefault(t *testing.T) {
	ctx, f := FakeContext(context.Background(), FakeMap{"example.com/*": ResponseOf("scoped")})
	resp, err := Get(ctx, "https://example.com/a")
	if err != nil || resp.Body() != "scoped" {
		t.Fatalf("scoped request = %v, %v", resp, err)
	}
	f.AssertSentCount(t, 1)
	if FactoryFrom(context.Background()) != nil || FactoryFrom(ctx) != f {
		t.Errorf("FactoryFrom")
	}

	// A factory of its own is not replaced.
	own := NewFactory().Fake(FakeMap{"*": ResponseOf("own")})
	resp, err = own.New().Get(ctx, "https://example.com/b")
	if err != nil || resp.Body() != "own" {
		t.Fatalf("own factory = %v, %v", resp, err)
	}
	f.AssertSentCount(t, 1)
	own.AssertSentCount(t, 1)
}
