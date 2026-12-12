package crypt

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func rep(c string, n int) []byte { return []byte(strings.Repeat(c, n)) }

// phpVector was produced by the source framework (key "bbbbbbbbbbbbbbbb",
// AES-128-CBC, encryptString("foo")). It proves wire compatibility.
// Source: EncrypterTest::testItValidatesMacOnPerKeyBasis
const phpVector = "eyJpdiI6Ilg0dFM5TVRibEFqZW54c3lQdWJoVVE9PSIsInZhbHVlIjoiRGJpa2p2ZHI3eUs0dUtRakJneUhUUT09IiwibWFjIjoiMjBjZWYxODdhNThhOTk4MTk1NTc0YTE1MDgzODU1OWE0ZmQ4MDc5ZjMxYThkOGM1ZmM1MzlmYzBkYTBjMWI1ZiIsInRhZyI6IiJ9"

func TestDecryptsPHPPayload(t *testing.T) {
	e := MustNew(rep("b", 16), AES128CBC)
	got, err := e.DecryptString(phpVector)
	if err != nil || got != "foo" {
		t.Fatalf("got %q, %v", got, err)
	}

	// Source: EncrypterTest::testItValidatesMacOnPerKeyBasis
	rotated := MustNew(rep("a", 16), AES128CBC, mustOpt(t, rep("b", 16)))
	if got, err := rotated.DecryptString(phpVector); err != nil || got != "foo" {
		t.Fatalf("rotated: got %q, %v", got, err)
	}
}

func mustOpt(t *testing.T, keys ...[]byte) Option {
	t.Helper()
	return WithPreviousKeys(keys...)
}

func TestDeterministicVectorMatchesPHPFormat(t *testing.T) {
	// With the IV fixed to the one in phpVector, Go must produce the
	// byte-identical payload the source produced.
	js, _ := base64.StdEncoding.DecodeString(phpVector)
	var p payload
	if err := json.Unmarshal(js, &p); err != nil {
		t.Fatal(err)
	}
	iv, _ := base64.StdEncoding.DecodeString(p.IV)
	e := MustNew(rep("b", 16), AES128CBC)
	e.randReader = bytes.NewReader(iv)
	got, err := e.EncryptString("foo")
	if err != nil {
		t.Fatal(err)
	}
	if got != phpVector {
		gotJS, _ := base64.StdEncoding.DecodeString(got)
		t.Errorf("payload differs from the PHP vector:\n got %s\nwant %s", gotJS, js)
	}
}

func TestRoundTripAllCiphers(t *testing.T) {
	// Source: EncrypterTest::testEncryption, testRawStringEncryption,
	// testWithCustomCipher, testCipherNamesCanBeMixedCase
	tests := []struct {
		cipher string
		key    []byte
	}{
		{AES128CBC, rep("a", 16)},
		{AES256CBC, rep("a", 32)},
		{AES128GCM, rep("a", 16)},
		{AES256GCM, rep("a", 32)},
		{"aes-256-cbc", rep("a", 32)},
		{"aEs-128-GcM", rep("a", 16)},
	}
	for _, tt := range tests {
		t.Run(tt.cipher, func(t *testing.T) {
			e := MustNew(tt.key, tt.cipher)
			for _, plain := range []string{"foo", "", strings.Repeat("x", 1000), "ünïcødé"} {
				enc, err := e.EncryptString(plain)
				if err != nil {
					t.Fatal(err)
				}
				if enc == plain || !AppearsEncrypted(enc) {
					t.Errorf("not encrypted: %q", enc)
				}
				dec, err := e.DecryptString(enc)
				if err != nil || dec != plain {
					t.Errorf("round trip %q: %q, %v", plain, dec, err)
				}
			}
		})
	}
}

func TestPayloadShape(t *testing.T) {
	// Source: EncrypterTest::testThatAnAeadCipherIncludesTag, testThatANonAeadCipherIncludesMac
	decode := func(s string) map[string]string {
		js, _ := base64.StdEncoding.DecodeString(s)
		var m map[string]string
		_ = json.Unmarshal(js, &m)
		return m
	}
	gcm, _ := MustNew(rep("b", 32), AES256GCM).EncryptString("foo")
	m := decode(gcm)
	if m["mac"] != "" || m["tag"] == "" {
		t.Errorf("GCM payload: %v", m)
	}
	cbc, _ := MustNew(rep("b", 32), AES256CBC).EncryptString("foo")
	m = decode(cbc)
	if m["mac"] == "" || m["tag"] != "" || len(m["mac"]) != 64 {
		t.Errorf("CBC payload: %v", m)
	}
}

func TestEncryptedLengthIsFixed(t *testing.T) {
	// Source: EncrypterTest::testEncryptedLengthIsFixed
	e := MustNew(rep("a", 16), AES128CBC)
	first, _ := e.EncryptString("foo")
	for range 100 {
		s, _ := e.EncryptString("foo")
		if len(s) != len(first) {
			t.Fatalf("length varies: %d vs %d", len(s), len(first))
		}
	}
}

func TestPreviousKeys(t *testing.T) {
	// Source: EncrypterTest::testRawStringEncryptionWithPreviousKeys, testItDecryptsUsingTheFirstMacValidatedKey
	old := MustNew(rep("b", 16), AES128CBC)
	enc, _ := old.EncryptString("foo")
	for _, prev := range [][][]byte{{rep("b", 16)}, {rep("b", 16), rep("c", 16)}, {rep("c", 16), rep("b", 16)}} {
		e := MustNew(rep("a", 16), AES128CBC, WithPreviousKeys(prev...))
		if got, err := e.DecryptString(enc); err != nil || got != "foo" {
			t.Errorf("previous %d keys: %q, %v", len(prev), got, err)
		}
	}
	gcmOld := MustNew(rep("b", 32), AES256GCM)
	genc, _ := gcmOld.EncryptString("bar")
	g := MustNew(rep("a", 32), AES256GCM, WithPreviousKeys(rep("b", 32)))
	if got, err := g.DecryptString(genc); err != nil || got != "bar" {
		t.Errorf("GCM previous key: %q, %v", got, err)
	}
	if got := len(g.AllKeys()); got != 2 {
		t.Errorf("AllKeys = %d", got)
	}
	if _, err := New(rep("a", 16), AES128CBC, WithPreviousKeys(rep("x", 3))); !errors.Is(err, ErrKey) {
		t.Errorf("bad previous key: %v", err)
	}
}

func TestDoesNotDecryptWithKeyWhoseMacDidNotValidate(t *testing.T) {
	// Source: EncrypterTest::testItDoesNotDecryptWithAKeyWhoseMacDidNotValidate
	b := MustNew(rep("b", 16), AES128CBC)
	c := MustNew(rep("c", 16), AES128CBC)
	// Re-MAC a "b" ciphertext under "c", whose MAC then validates but which
	// cannot decrypt it. Decrypting CBC with the wrong key yields random
	// bytes, which end in valid padding about once in 256 IVs; skip those
	// IVs so the payload really fails to decrypt under "c".
	var tampered string
	for range 100 {
		enc, _ := b.EncryptString("foo")
		js, _ := base64.StdEncoding.DecodeString(enc)
		var p payload
		_ = json.Unmarshal(js, &p)
		mac := macHex(p.IV, p.Value, rep("c", 16))
		out, _ := json.Marshal(map[string]string{"iv": p.IV, "value": p.Value, "mac": mac})
		tampered = base64.StdEncoding.EncodeToString(out)
		if _, err := c.DecryptString(tampered); err != nil {
			break
		}
	}

	e := MustNew(rep("a", 16), AES128CBC, WithPreviousKeys(rep("c", 16), rep("b", 16)))
	if _, err := e.DecryptString(tampered); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("err = %v, want ErrDecrypt", err)
	}
}

func TestDecryptErrors(t *testing.T) {
	e := MustNew(rep("a", 16), AES128CBC)
	good, _ := e.EncryptString("foo")
	js, _ := base64.StdEncoding.DecodeString(good)
	var p map[string]any
	_ = json.Unmarshal(js, &p)
	enc := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return base64.StdEncoding.EncodeToString(b)
	}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for kk, vv := range p {
			m[kk] = vv
		}
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
		return m
	}
	ivTooLong := with("iv", p["iv"].(string)+"AA")

	tests := []struct {
		name    string
		e       *Encrypter
		payload string
		msg     string
	}{
		// Source: EncrypterTest::testExceptionThrownWhenPayloadIsInvalid
		{"not base64", e, "!!!", "The payload is invalid."},
		{"not json", e, base64.StdEncoding.EncodeToString([]byte("nope")), "The payload is invalid."},
		// Source: EncrypterTest::testTamperedPayloadWillGetRejected
		{"missing iv", e, enc(with("iv", nil)), "The payload is invalid."},
		{"missing value", e, enc(with("value", nil)), "The payload is invalid."},
		{"missing mac", e, enc(with("mac", nil)), "The payload is invalid."},
		{"iv not string", e, enc(with("iv", 1)), "The payload is invalid."},
		{"tag not string", e, enc(with("tag", 5)), "The payload is invalid."},
		// Source: EncrypterTest::testExceptionThrownWhenIvIsTooLong
		{"iv too long", e, enc(ivTooLong), "The payload is invalid."},
		// Source: EncrypterTest::testExceptionThrownWithDifferentKey
		{"different key", MustNew(rep("b", 16), AES128CBC), good, "The MAC is invalid."},
		{"tampered value", e, enc(with("value", "AAAA"+p["value"].(string)[4:])), "The MAC is invalid."},
		// Source: EncrypterTest::testDecryptionExceptionIsThrownWhenUnexpectedTagIsAdded
		{"unexpected tag", e, enc(with("tag", "AAAAAAAAAAAAAAAAAAAAAA==")), "does not support AEAD"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.e.Decrypt(tt.payload)
			if !errors.Is(err, ErrDecrypt) || !strings.Contains(err.Error(), tt.msg) {
				t.Errorf("err = %v, want ErrDecrypt with %q", err, tt.msg)
			}
		})
	}
}

func TestGCMTagChecks(t *testing.T) {
	e := MustNew(rep("b", 32), AES256GCM)
	good, _ := e.EncryptString("foo")
	js, _ := base64.StdEncoding.DecodeString(good)
	var p map[string]string
	_ = json.Unmarshal(js, &p)
	enc := func() string {
		b, _ := json.Marshal(p)
		return base64.StdEncoding.EncodeToString(b)
	}

	// Source: EncrypterTest::testThatAnAeadTagCantBeModified
	orig := p["tag"]
	if orig[0] == 'A' {
		p["tag"] = "B" + orig[1:]
	} else {
		p["tag"] = "A" + orig[1:]
	}
	if _, err := e.Decrypt(enc()); err == nil || !strings.Contains(err.Error(), "Could not decrypt the data.") {
		t.Errorf("modified tag: %v", err)
	}
	// Source: EncrypterTest::testThatAnAeadTagMustBeProvidedInFullLength
	p["tag"] = orig[:len(orig)-6] + "=="
	if _, err := e.Decrypt(enc()); err == nil || !strings.Contains(err.Error(), "Could not decrypt the data.") {
		t.Errorf("short tag: %v", err)
	}
	p["tag"] = orig
	if _, err := MustNew(rep("c", 32), AES256GCM).Decrypt(enc()); !errors.Is(err, ErrDecrypt) {
		t.Errorf("wrong key: %v", err)
	}
	p["value"] = "!!!"
	if _, err := e.Decrypt(enc()); !errors.Is(err, ErrDecrypt) {
		t.Errorf("bad value: %v", err)
	}
}

func TestNewValidation(t *testing.T) {
	// Source: EncrypterTest::testDoNoAllowLongerKey, testWithBadKeyLength,
	// testWithBadKeyLengthAlternativeCipher, testWithUnsupportedCipher,
	// testSupportedMethodAcceptsAnyCasing
	if _, err := New(rep("a", 32), AES128CBC); !errors.Is(err, ErrKey) {
		t.Errorf("long key: %v", err)
	}
	if _, err := New(rep("a", 5), ""); !errors.Is(err, ErrKey) {
		t.Errorf("bad key: %v", err)
	}
	if _, err := New(rep("a", 16), "AES-256-CFB8"); !errors.Is(err, ErrCipher) {
		t.Errorf("cipher: %v", err)
	}
	if e, err := New(rep("a", 32), ""); err != nil || e.Cipher() != AES256CBC || !bytes.Equal(e.Key(), rep("a", 32)) {
		t.Errorf("default cipher: %v", err)
	}
	if !Supported(rep("a", 16), "AeS-128-cBc") || Supported(rep("a", 16), AES256CBC) || Supported(rep("a", 16), "x") {
		t.Error("Supported")
	}
	defer func() {
		if recover() == nil {
			t.Error("MustNew should panic")
		}
	}()
	MustNew(rep("a", 3), "")
}

func TestKeys(t *testing.T) {
	// Source: EncrypterTest::testEncryptionUsingBase64EncodedKey
	k := GenerateKey(AES256CBC)
	parsed, err := ParseKey("base64:" + base64.StdEncoding.EncodeToString(k))
	if err != nil || !bytes.Equal(parsed, k) {
		t.Fatalf("ParseKey: %v", err)
	}
	if raw, err := ParseKey("plain-key-1234567"); err != nil || string(raw) != "plain-key-1234567" {
		t.Errorf("raw key: %q %v", raw, err)
	}
	if _, err := ParseKey(""); !errors.Is(err, ErrKey) {
		t.Errorf("empty key: %v", err)
	}
	if _, err := ParseKey("base64:!!"); !errors.Is(err, ErrKey) {
		t.Errorf("bad base64: %v", err)
	}
	for c, n := range map[string]int{AES128CBC: 16, AES256GCM: 32, "unknown": 32} {
		if got := len(GenerateKey(c)); got != n {
			t.Errorf("GenerateKey(%s) = %d bytes", c, got)
		}
	}
}

func TestAppearsEncrypted(t *testing.T) {
	// Source: EncrypterTest::testEncryptedReturnsTrueForEncryptedValue, testEncryptedReturnsFalseForPlainText
	e := MustNew(rep("a", 16), AES128CBC)
	enc, _ := e.EncryptString("foo")
	if !AppearsEncrypted(enc) || AppearsEncrypted("foo") || AppearsEncrypted(base64.StdEncoding.EncodeToString([]byte(`{"iv":"x"}`))) {
		t.Error("AppearsEncrypted")
	}
	if AppearsEncrypted(base64.StdEncoding.EncodeToString([]byte("nope"))) {
		t.Error("non-JSON base64")
	}
}

func TestPHPSerializedStrings(t *testing.T) {
	if got := phpSerializeString("foo"); got != `s:3:"foo";` {
		t.Errorf("serialize = %q", got)
	}
	if got := phpSerializeString("é"); got != `s:2:"é";` {
		t.Errorf("byte length: %q", got)
	}
	for _, bad := range []string{"i:1;", `s:x:"a";`, `s:5:"a";`, `s:1"a";`, `s:-1:"";`} {
		if _, err := phpUnserializeString(bad); err == nil {
			t.Errorf("unserialize(%q) should fail", bad)
		}
	}
	e := MustNew(rep("a", 32), "")
	enc, _ := e.EncryptPHPString(`he said "hi"`)
	if raw, _ := e.DecryptString(enc); raw != `s:12:"he said "hi"";` {
		t.Errorf("raw = %q", raw)
	}
	if got, err := e.DecryptPHPString(enc); err != nil || got != `he said "hi"` {
		t.Errorf("DecryptPHPString = %q, %v", got, err)
	}
	if _, err := e.DecryptPHPString("bad"); err == nil {
		t.Error("expected error")
	}
}

func TestCookiePrefix(t *testing.T) {
	key := rep("k", 32)
	p := CookiePrefix("laravel_session", key)
	if len(p) != 41 || p[40] != '|' {
		t.Fatalf("prefix = %q", p)
	}
	v, ok := ValidateCookiePrefix("laravel_session", p+"value", [][]byte{rep("x", 32), key})
	if !ok || v != "value" {
		t.Errorf("validate = %q %v", v, ok)
	}
	if _, ok := ValidateCookiePrefix("other", p+"value", [][]byte{key}); ok {
		t.Error("prefix bound to another name must not validate")
	}
	if RemoveCookiePrefix("short") != "" {
		t.Error("RemoveCookiePrefix short")
	}
}

func TestPKCS7(t *testing.T) {
	for _, bad := range [][]byte{nil, make([]byte, 15), append(make([]byte, 15), 0), append(make([]byte, 15), 17), append(bytes.Repeat([]byte{1}, 14), 2, 2-1+2)} {
		if _, err := pkcs7Unpad(bad, 16); err == nil && len(bad)%16 == 0 && len(bad) > 0 && bad[len(bad)-1] != 1 {
			t.Errorf("unpad(%v) should fail", bad)
		}
	}
	if _, err := decryptCBC(rep("a", 16), make([]byte, 16), make([]byte, 5)); err == nil {
		t.Error("decryptCBC short")
	}
}

func BenchmarkEncryptDecryptCBC(b *testing.B) {
	b.ReportAllocs()
	e := MustNew(rep("a", 32), AES256CBC)
	for b.Loop() {
		s, _ := e.EncryptString("session-id-0123456789abcdef0123456789abcd")
		if _, err := e.DecryptString(s); err != nil {
			b.Fatal(err)
		}
	}
}
