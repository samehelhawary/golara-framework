package hash_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/hash"
)

// authHasher is auth.Hasher, copied so that this package's tests do not
// depend on the auth package.
type authHasher interface {
	Make(plain string) (string, error)
	Check(plain, hashed string) bool
	NeedsRehash(hashed string) bool
}

var (
	_ authHasher = (*hash.BcryptHasher)(nil)
	_ authHasher = (*hash.ArgonHasher)(nil)
	_ authHasher = (*hash.Manager)(nil)
)

func hashers() map[string]hash.Hasher {
	return map[string]hash.Hasher{
		"bcrypt":   hash.NewBcrypt(),
		"argon2i":  hash.NewArgon2i(),
		"argon2id": hash.NewArgon2id(),
	}
}

func TestEmptyHashedValueReturnsFalse(t *testing.T) {
	for name, h := range hashers() {
		if h.Check("password", "") {
			t.Errorf("%s: empty hash matched", name)
		}
		if ok, err := h.Verify("password", ""); ok || err != nil {
			t.Errorf("%s: Verify(empty) = %v, %v", name, ok, err)
		}
	}
}

func TestBasicBcryptHashing(t *testing.T) {
	h := hash.NewBcrypt()
	v, err := h.Make("password")
	if err != nil {
		t.Fatal(err)
	}
	if v == "password" || !strings.HasPrefix(v, "$2y$12$") || len(v) != 60 {
		t.Fatalf("hash = %q", v)
	}
	if !h.Check("password", v) || h.Check("Password", v) {
		t.Fatal("Check")
	}
	if h.NeedsRehash(v) {
		t.Fatal("NeedsRehash with the same rounds")
	}
	if !h.NeedsRehashWith(v, hash.Options{Rounds: 4}) {
		t.Fatal("NeedsRehash with other rounds")
	}
	info := hash.GetInfo(v)
	if info.Algo != "2y" || info.AlgoName != hash.Bcrypt || info.Options["cost"] != 12 {
		t.Fatalf("info = %+v", info)
	}
	if !hash.IsHashed(v) {
		t.Fatal("IsHashed")
	}
}

func TestBcryptValueTooLong(t *testing.T) {
	h := &hash.BcryptHasher{Rounds: 4, Limit: 72}
	if _, err := h.Make(strings.Repeat("a", 73)); !errors.Is(err, hash.ErrValueTooLong) {
		t.Fatalf("err = %v", err)
	}
	if _, err := h.Make(strings.Repeat("a", 72)); err != nil {
		t.Fatal(err)
	}
}

func TestBcryptTruncatesAt72Bytes(t *testing.T) {
	// PHP ignores bytes past the 72nd; so does Golara.
	h := &hash.BcryptHasher{Rounds: 4}
	long := strings.Repeat("a", 72)
	v, err := h.Make(long + "tail")
	if err != nil {
		t.Fatal(err)
	}
	if !h.Check(long, v) || !h.Check(long+"other", v) {
		t.Fatal("bytes after the 72nd should be ignored")
	}
}

func TestBasicArgonHashing(t *testing.T) {
	for _, algo := range []string{hash.Argon2i, hash.Argon2id} {
		h := &hash.ArgonHasher{Algorithm: algo}
		v, err := h.Make("password")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(v, "$"+algo+"$v=19$m=1024,t=2,p=2$") {
			t.Fatalf("%s: hash = %q", algo, v)
		}
		if !h.Check("password", v) || h.Check("Password", v) {
			t.Fatalf("%s: Check", algo)
		}
		if h.NeedsRehash(v) {
			t.Fatalf("%s: NeedsRehash with the same options", algo)
		}
		if !h.NeedsRehashWith(v, hash.Options{Threads: 1}) {
			t.Fatalf("%s: NeedsRehash with other threads", algo)
		}
		info := hash.GetInfo(v)
		want := map[string]int{"memory_cost": 1024, "time_cost": 2, "threads": 2}
		if info.Algo != algo || info.AlgoName != algo || len(info.Options) != 3 {
			t.Fatalf("%s: info = %+v", algo, info)
		}
		for k, n := range want {
			if info.Options[k] != n {
				t.Fatalf("%s: info.Options[%s] = %d", algo, k, info.Options[k])
			}
		}
		if !hash.IsHashed(v) {
			t.Fatalf("%s: IsHashed", algo)
		}
	}
}

func TestVerifyAlgorithm(t *testing.T) {
	bcryptHash, err := (&hash.BcryptHasher{Rounds: 4}).Make("password")
	if err != nil {
		t.Fatal(err)
	}
	argonHash, err := hash.NewArgon2i().Make("password")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		h      hash.Hasher
		hashed string
	}{
		{&hash.BcryptHasher{VerifyAlgorithm: true}, argonHash},
		{&hash.ArgonHasher{Algorithm: hash.Argon2i, VerifyAlgorithm: true}, bcryptHash},
		{&hash.ArgonHasher{Algorithm: hash.Argon2id, VerifyAlgorithm: true}, bcryptHash},
		{&hash.ArgonHasher{Algorithm: hash.Argon2id, VerifyAlgorithm: true}, argonHash},
	}
	for i, c := range cases {
		if ok, err := c.h.Verify("password", c.hashed); ok || !errors.Is(err, hash.ErrWrongAlgorithm) {
			t.Errorf("case %d: Verify = %v, %v", i, ok, err)
		}
		if c.h.Check("password", c.hashed) {
			t.Errorf("case %d: Check matched", i)
		}
	}
	// Without the check, any supported hash verifies.
	if !hash.NewBcrypt().Check("password", argonHash) || !hash.NewArgon2id().Check("password", bcryptHash) {
		t.Fatal("unverified hashers should check any supported hash")
	}
}

func TestIsHashedWithNonHashedValue(t *testing.T) {
	if hash.IsHashed("foo") {
		t.Fatal("foo is not hashed")
	}
	info := hash.GetInfo("foo")
	if info.Algo != "" || info.AlgoName != hash.Unknown || len(info.Options) != 0 {
		t.Fatalf("info = %+v", info)
	}
	// PHP only recognises $2y$ bcrypt hashes; $2a$ still verifies.
	a := "$2a$04$" + strings.Repeat("a", 53)
	if hash.IsHashed(a) {
		t.Fatal("$2a$ is not reported as hashed")
	}
}

func TestNotSupported(t *testing.T) {
	if _, err := (&hash.BcryptHasher{Rounds: 3}).Make("password"); !errors.Is(err, hash.ErrNotSupported) {
		t.Errorf("bcrypt rounds 3: %v", err)
	}
	if _, err := (&hash.BcryptHasher{Rounds: 32}).Make("password"); !errors.Is(err, hash.ErrNotSupported) {
		t.Errorf("bcrypt rounds 32: %v", err)
	}
	if _, err := (&hash.ArgonHasher{Time: -1}).Make("password"); !errors.Is(err, hash.ErrNotSupported) {
		t.Errorf("argon time -1: %v", err)
	}
	if _, err := hash.NewArgon2id().MakeWith("password", hash.Options{Memory: 8, Threads: 2}); !errors.Is(err, hash.ErrNotSupported) {
		t.Errorf("argon memory below 8*threads: %v", err)
	}
}

func TestVerifyConfiguration(t *testing.T) {
	b := &hash.BcryptHasher{Rounds: 5}
	v4, _ := (&hash.BcryptHasher{Rounds: 4}).Make("x")
	v6, _ := (&hash.BcryptHasher{Rounds: 6}).Make("x")
	if !b.VerifyConfiguration(v4) || b.VerifyConfiguration(v6) {
		t.Fatal("bcrypt VerifyConfiguration")
	}
	a := &hash.ArgonHasher{Algorithm: hash.Argon2id, Memory: 2048, Time: 2, Threads: 1}
	small, _ := (&hash.ArgonHasher{Algorithm: hash.Argon2id, Memory: 1024, Time: 1, Threads: 1}).Make("x")
	big, _ := (&hash.ArgonHasher{Algorithm: hash.Argon2id, Memory: 4096, Time: 1, Threads: 1}).Make("x")
	other, _ := (&hash.ArgonHasher{Algorithm: hash.Argon2i, Memory: 1024, Time: 1, Threads: 1}).Make("x")
	if !a.VerifyConfiguration(small) || a.VerifyConfiguration(big) || a.VerifyConfiguration(other) || a.VerifyConfiguration(v4) {
		t.Fatal("argon VerifyConfiguration")
	}
}

func TestMalformedHashesDoNotMatch(t *testing.T) {
	h := hash.NewArgon2id()
	v, _ := h.Make("password")
	for _, bad := range []string{
		strings.Replace(v, "v=19", "v=16", 1),
		strings.Replace(v, "t=2", "t=0", 1),
		strings.Replace(v, "p=2", "p=x", 1),
		v[:len(v)-1] + "!",
		"$argon2id$v=19$m=1024,t=2,p=2$",
		"$2y$04$short",
	} {
		if h.Check("password", bad) {
			t.Errorf("matched %q", bad)
		}
	}
}

func TestManager(t *testing.T) {
	m := hash.NewManager(hash.DefaultConfig())
	if m.DefaultDriver() != "bcrypt" || !m.RehashOnLogin() {
		t.Fatalf("defaults: %q %v", m.DefaultDriver(), m.RehashOnLogin())
	}
	repo := config.New(map[string]any{"hashing": map[string]any{
		"driver": "argon2id",
		"argon":  map[string]any{"memory": 1024, "time": 1, "threads": 1, "verify": true},
	}})
	m = hash.NewManager(hash.ConfigFromRepository(repo))
	v, err := m.Make("secret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v, "$argon2id$v=19$m=1024,t=1,p=1$") || !m.Check("secret", v) || m.NeedsRehash(v) {
		t.Fatalf("hash = %q", v)
	}
	if !m.VerifyConfiguration(v) || !m.IsHashed(v) || m.Info(v).AlgoName != hash.Argon2id {
		t.Fatal("VerifyConfiguration/IsHashed/Info")
	}
	// The bcrypt section kept its defaults.
	if m.Config().Bcrypt.Rounds != 12 || !m.Config().Bcrypt.Verify {
		t.Fatalf("bcrypt config = %+v", m.Config().Bcrypt)
	}
	// verify is on, so a bcrypt hash is refused.
	b, _ := (&hash.BcryptHasher{Rounds: 4}).Make("secret")
	if _, err := m.Verify("secret", b); !errors.Is(err, hash.ErrWrongAlgorithm) {
		t.Fatalf("Verify bcrypt with argon2id driver: %v", err)
	}

	m.Extend("plain", func(hash.Config) (hash.Hasher, error) { return plainHasher{hash.NewBcrypt()}, nil })
	m.SetDefaultDriver("plain")
	if v, _ := m.Make("x"); v != "plain:x" {
		t.Fatalf("custom driver: %q", v)
	}
	m.SetDefaultDriver("missing")
	if _, err := m.Make("x"); err == nil || m.Check("x", v) || !m.NeedsRehash(v) || m.VerifyConfiguration(v) {
		t.Fatal("a missing driver should fail")
	}
}

type plainHasher struct{ *hash.BcryptHasher }

func (plainHasher) Make(p string) (string, error) { return "plain:" + p, nil }
func (h plainHasher) MakeWith(p string, _ hash.Options) (string, error) {
	return h.Make(p)
}
