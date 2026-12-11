package crypt_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/internal/phptest"
)

var phpCiphers = []string{"aes-128-cbc", "aes-256-cbc", "aes-128-gcm", "aes-256-gcm"}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// decryptFor decrypts payload as PHP's decrypt($payload, $unserialize).
func decryptFor(e *crypt.Encrypter, payload string, serialized bool) (string, error) {
	if serialized {
		return e.DecryptPHPString(payload)
	}
	return e.DecryptString(payload)
}

func encryptFor(e *crypt.Encrypter, plain string, serialized bool) (string, error) {
	if serialized {
		return e.EncryptPHPString(plain)
	}
	return e.EncryptString(plain)
}

// TestDecryptsPHPFixtures reads payloads the source framework's Encrypter
// made for every cipher, serialized or not, and with a previous key
// (testdata/php_payloads.json, so it runs without PHP).
func TestDecryptsPHPFixtures(t *testing.T) {
	raw, err := os.ReadFile("testdata/php_payloads.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Payloads []struct {
			Cipher       string   `json:"cipher"`
			Key          string   `json:"key"`
			PreviousKeys []string `json:"previous_keys"`
			Plain        string   `json:"plain"`
			Serialized   bool     `json:"serialized"`
			Payload      string   `json:"payload"`
		} `json:"payloads"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Payloads) != 28 {
		t.Fatalf("fixture has %d payloads", len(fixture.Payloads))
	}
	for _, p := range fixture.Payloads {
		var prev [][]byte
		for _, k := range p.PreviousKeys {
			prev = append(prev, mustB64(t, k))
		}
		e := crypt.MustNew(mustB64(t, p.Key), p.Cipher, crypt.WithPreviousKeys(prev...))
		got, err := decryptFor(e, p.Payload, p.Serialized)
		if err != nil || got != p.Plain {
			t.Errorf("%s serialized=%v %q: got %q, %v", p.Cipher, p.Serialized, p.Plain, got, err)
		}
		if len(prev) > 0 {
			// Without the previous key the payload is refused.
			if _, err := crypt.MustNew(mustB64(t, p.Key), p.Cipher).DecryptString(p.Payload); err == nil {
				t.Errorf("%s: rotated payload decrypted without the previous key", p.Cipher)
			}
		}
	}
}

// TestPHPCrossCompat encrypts with Golara and decrypts with the source
// framework's Encrypter, and the other way round, for every cipher and
// with key rotation. It needs php and the source framework's checkout.
func TestPHPCrossCompat(t *testing.T) {
	src := phptest.SourceFramework(t)
	type value struct {
		Value     string `json:"value"`
		Serialize bool   `json:"serialize"`
	}
	type payload struct {
		Payload   string `json:"payload"`
		Serialize bool   `json:"serialize"`
	}
	type phpCase struct {
		Cipher       string    `json:"cipher"`
		Key          string    `json:"key"`
		PreviousKeys []string  `json:"previous_keys,omitempty"`
		Encrypt      []value   `json:"encrypt"`
		Decrypt      []payload `json:"decrypt"`
	}
	type phpResult struct {
		Encrypted []string `json:"encrypted"`
		Decrypted []struct {
			Value string `json:"value"`
			Error string `json:"error"`
		} `json:"decrypted"`
	}
	plains := []value{{"hello", false}, {"hello", true}, {"pässwörd ✓", true}, {"", false}, {"{\"json\":[1,2]}", false}}

	var cases []phpCase
	type goCase struct {
		enc     *crypt.Encrypter
		wantErr []bool
	}
	var goCases []goCase
	for _, cipher := range phpCiphers {
		key := crypt.GenerateKey(cipher)
		old := crypt.GenerateKey(cipher)
		other := crypt.GenerateKey(cipher)
		current := crypt.MustNew(key, cipher)
		rotated := crypt.MustNew(key, cipher, crypt.WithPreviousKeys(old))
		oldEnc := crypt.MustNew(old, cipher)
		otherEnc := crypt.MustNew(other, cipher)

		c := phpCase{Cipher: cipher, Key: b64(key), PreviousKeys: []string{b64(old)}, Encrypt: plains}
		g := goCase{enc: rotated}
		for _, v := range plains {
			// PHP decrypts what Go encrypted with the current key, and
			// with the old key through its previous keys.
			for _, e := range []*crypt.Encrypter{current, oldEnc} {
				s, err := encryptFor(e, v.Value, v.Serialize)
				if err != nil {
					t.Fatal(err)
				}
				c.Decrypt = append(c.Decrypt, payload{s, v.Serialize})
				g.wantErr = append(g.wantErr, false)
			}
		}
		// A key PHP does not know is refused.
		s, err := otherEnc.EncryptString("nope")
		if err != nil {
			t.Fatal(err)
		}
		c.Decrypt = append(c.Decrypt, payload{s, false})
		g.wantErr = append(g.wantErr, true)
		cases = append(cases, c)
		goCases = append(goCases, g)
	}

	var out []phpResult
	phptest.Run(t, "testdata/php_crypt.php", map[string]any{"cases": cases}, &out, src)
	if len(out) != len(cases) {
		t.Fatalf("PHP returned %d results", len(out))
	}
	for i, c := range cases {
		res, g := out[i], goCases[i]
		for j, d := range res.Decrypted {
			if g.wantErr[j] {
				if d.Error == "" {
					t.Errorf("%s: PHP decrypted a payload made with an unknown key", c.Cipher)
				}
				continue
			}
			want := plains[j/2].Value
			if d.Error != "" || d.Value != want {
				t.Errorf("%s: PHP decrypt of Go payload %d = %q, %q; want %q", c.Cipher, j, d.Value, d.Error, want)
			}
		}
		for j, s := range res.Encrypted {
			got, err := decryptFor(g.enc, s, plains[j].Serialize)
			if err != nil || got != plains[j].Value {
				t.Errorf("%s: Go decrypt of PHP payload %d = %q, %v; want %q", c.Cipher, j, got, err, plains[j].Value)
			}
		}
	}
}
