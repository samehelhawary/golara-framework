package hash_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/hash"
	"github.com/samehelhawary/golara-framework/internal/phptest"
)

var phpPasswords = []string{"correct horse", "pässwörd ✓", strings.Repeat("x", 80), ""}

// TestVerifiesPHPHashes checks hashes PHP's password_hash made (the
// static fixture testdata/php_hashes.json, so it runs without PHP).
func TestVerifiesPHPHashes(t *testing.T) {
	raw, err := os.ReadFile("testdata/php_hashes.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Values []struct {
			Password string   `json:"password"`
			Hashes   []string `json:"hashes"`
		} `json:"values"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	h := hash.NewBcrypt()
	for _, v := range fixture.Values {
		for _, hashed := range v.Hashes {
			if !h.Check(v.Password, hashed) {
				t.Errorf("%q does not match %s", v.Password, hashed)
			}
			if h.Check(v.Password+"!", hashed) != truncated(v.Password, hashed) {
				t.Errorf("%q+! matches %s", v.Password, hashed)
			}
		}
	}
}

type phpCheck struct {
	Verified    bool           `json:"verified"`
	Algo        string         `json:"algo"`
	AlgoName    string         `json:"algoName"`
	Options     map[string]int `json:"options"`
	NeedsRehash bool           `json:"needs_rehash"`
}

// TestPHPCrossCompat hashes with Golara and verifies with PHP, and the
// other way round, comparing password_get_info and password_needs_rehash
// with GetInfo and NeedsRehash. It needs php on the PATH.
func TestPHPCrossCompat(t *testing.T) {
	phptest.PHP(t)
	type variant struct {
		algo    string
		hasher  hash.Hasher
		goOpts  hash.Options
		phpOpts map[string]int
	}
	variants := []variant{
		{"bcrypt", &hash.BcryptHasher{Rounds: 4}, hash.Options{}, map[string]int{"cost": 4}},
		{"bcrypt", &hash.BcryptHasher{Rounds: 4}, hash.Options{Rounds: 5}, map[string]int{"cost": 5}},
		{"argon2i", &hash.ArgonHasher{Algorithm: hash.Argon2i, Memory: 1024, Time: 2, Threads: 1}, hash.Options{}, map[string]int{"memory_cost": 1024, "time_cost": 2, "threads": 1}},
		{"argon2id", &hash.ArgonHasher{Algorithm: hash.Argon2id, Memory: 2048, Time: 1, Threads: 2}, hash.Options{}, map[string]int{"memory_cost": 2048, "time_cost": 1, "threads": 2}},
		{"argon2id", &hash.ArgonHasher{Algorithm: hash.Argon2id, Memory: 1024, Time: 1, Threads: 1}, hash.Options{Memory: 4096, Time: 3, Threads: 4}, map[string]int{"memory_cost": 4096, "time_cost": 3, "threads": 4}},
	}

	type makeReq struct {
		Algo     string         `json:"algo"`
		Password string         `json:"password"`
		Options  map[string]int `json:"options"`
	}
	type check struct {
		Algo     string         `json:"algo"`
		Password string         `json:"password"`
		Hash     string         `json:"hash"`
		Options  map[string]int `json:"options"`
	}
	var in struct {
		Make  []makeReq `json:"make"`
		Check []check   `json:"check"`
	}
	type goHash struct {
		v      variant
		plain  string
		hashed string
	}
	var goHashes []goHash
	for _, v := range variants {
		for _, p := range phpPasswords {
			hashed, err := v.hasher.MakeWith(p, v.goOpts)
			if err != nil {
				t.Fatal(err)
			}
			goHashes = append(goHashes, goHash{v, p, hashed})
			in.Make = append(in.Make, makeReq{v.algo, p, v.phpOpts})
			// PHP checks the right password, a wrong one, and whether
			// the hash needs rehashing with the variant's options.
			in.Check = append(in.Check,
				check{v.algo, p, hashed, v.phpOpts},
				check{v.algo, p + "!", hashed, v.phpOpts})
		}
	}
	// A rehash check against other options.
	in.Check = append(in.Check, check{"bcrypt", "x", goHashes[0].hashed, map[string]int{"cost": 6}})

	var out struct {
		Made    []string   `json:"made"`
		Checked []phpCheck `json:"checked"`
	}
	phptest.Run(t, "testdata/php_hash.php", in, &out)

	for i, g := range goHashes {
		right, wrong := out.Checked[2*i], out.Checked[2*i+1]
		if !right.Verified || wrong.Verified != truncated(g.plain, g.hashed) {
			t.Errorf("PHP verify of Go %s hash %s: right=%v wrong=%v", g.v.algo, g.hashed, right.Verified, wrong.Verified)
		}
		info := hash.GetInfo(g.hashed)
		if info.Algo != right.Algo || info.AlgoName != right.AlgoName || !sameOptions(info.Options, right.Options) {
			t.Errorf("GetInfo(%s) = %+v, PHP %+v", g.hashed, info, right)
		}
		if got := g.v.hasher.NeedsRehashWith(g.hashed, g.v.goOpts); got != right.NeedsRehash {
			t.Errorf("NeedsRehash(%s) = %v, PHP %v", g.hashed, got, right.NeedsRehash)
		}
	}
	last := out.Checked[len(out.Checked)-1]
	if got := (&hash.BcryptHasher{Rounds: 6}).NeedsRehash(goHashes[0].hashed); got != last.NeedsRehash || !got {
		t.Errorf("NeedsRehash with other rounds = %v, PHP %v", got, last.NeedsRehash)
	}

	for i, hashed := range out.Made {
		g := goHashes[i]
		if !g.v.hasher.Check(g.plain, hashed) || g.v.hasher.Check(g.plain+"!", hashed) != truncated(g.plain, hashed) {
			t.Errorf("Go check of PHP %s hash %s", g.v.algo, hashed)
		}
		if g.v.hasher.NeedsRehashWith(hashed, g.v.goOpts) {
			t.Errorf("NeedsRehash of PHP hash %s with the same options", hashed)
		}
	}
}

// truncated reports whether bcrypt ignores a suffix added to plain: it
// reads 72 bytes, in PHP and in Golara.
func truncated(plain, hashed string) bool {
	return strings.HasPrefix(hashed, "$2") && len(plain) >= 72
}

func sameOptions(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
