package foundation

import (
	"context"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/hash"
)

func TestHashWiring(t *testing.T) {
	env := map[string]string{"HASH_DRIVER": "argon2id", "ARGON_MEMORY": "1024", "ARGON_TIME": "1", "BCRYPT_ROUNDS": "4"}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithEnvLookup(func(k string) (string, bool) { v, ok := env[k]; return v, ok }))
	t.Cleanup(func() { _ = app.Shutdown(context.Background()) })

	cfg := app.Hash().Config()
	if cfg.Driver != "argon2id" || cfg.Argon.Memory != 1024 || cfg.Argon.Time != 1 || cfg.Argon.Threads != 1 ||
		cfg.Bcrypt.Rounds != 4 || !cfg.Bcrypt.Verify || !cfg.Argon.Verify || cfg.Bcrypt.Limit != 0 || !cfg.RehashOnLogin {
		t.Fatalf("config = %+v", cfg)
	}
	v, err := app.Hash().Make("secret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v, "$argon2id$v=19$m=1024,t=1,p=1$") || !app.Hash().Check("secret", v) {
		t.Fatalf("hash = %q", v)
	}
	if m, err := container.Make[*hash.Manager](app.Container()); err != nil || m != app.Hash() {
		t.Fatalf("resolve *hash.Manager: %v", err)
	}
	if h, err := container.Make[hash.Hasher](app.Container()); err != nil || !h.Check("secret", v) {
		t.Fatalf("resolve hash.Hasher: %v", err)
	}
}
