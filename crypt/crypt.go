package crypt

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Cipher names, as the source framework spells them in config/app.php.
const (
	AES128CBC = "AES-128-CBC"
	AES256CBC = "AES-256-CBC"
	AES128GCM = "AES-128-GCM"
	AES256GCM = "AES-256-GCM"
)

// ErrDecrypt is wrapped by every decryption failure: a malformed payload, an
// invalid MAC or tag, or a wrong key. Messages match the source framework's
// DecryptException messages.
var ErrDecrypt = stderrors.New("crypt: decrypt")

// ErrKey is returned for a key that does not fit the cipher, or a missing key.
var ErrKey = stderrors.New("crypt: invalid key")

// ErrCipher is returned for an unsupported cipher.
var ErrCipher = stderrors.New("crypt: unsupported cipher")

type cipherSpec struct {
	size int
	aead bool
}

var ciphers = map[string]cipherSpec{
	"aes-128-cbc": {16, false},
	"aes-256-cbc": {32, false},
	"aes-128-gcm": {16, true},
	"aes-256-gcm": {32, true},
}

// Supported reports whether key has the right length for cipher. Cipher
// names are case-insensitive.
func Supported(key []byte, cipherName string) bool {
	spec, ok := ciphers[strings.ToLower(cipherName)]
	return ok && len(key) == spec.size
}

// Encrypter encrypts and decrypts payloads. It is safe for concurrent use.
type Encrypter struct {
	key      []byte
	previous [][]byte
	cipher   string
	spec     cipherSpec

	// randReader is the IV source; tests replace it for deterministic vectors.
	randReader io.Reader
}

// Option configures an Encrypter.
type Option func(*Encrypter) error

// WithPreviousKeys adds keys that are tried, in order after the current key,
// when decrypting. Use it to rotate APP_KEY: payloads made with an old key
// keep working. Each key must fit the cipher.
func WithPreviousKeys(keys ...[]byte) Option {
	return func(e *Encrypter) error {
		for _, k := range keys {
			if len(k) != e.spec.size {
				return fmt.Errorf("%w: previous key length %d, want %d", ErrKey, len(k), e.spec.size)
			}
			e.previous = append(e.previous, bytes.Clone(k))
		}
		return nil
	}
}

// New returns an Encrypter for key and cipherName. An empty cipherName means
// AES-256-CBC, the source framework's default.
func New(key []byte, cipherName string, opts ...Option) (*Encrypter, error) {
	if cipherName == "" {
		cipherName = AES256CBC
	}
	spec, ok := ciphers[strings.ToLower(cipherName)]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrCipher, cipherName)
	}
	if len(key) != spec.size {
		return nil, fmt.Errorf("%w: unsupported cipher or incorrect key length; supported ciphers are aes-128-cbc, aes-256-cbc, aes-128-gcm, aes-256-gcm (got a %d-byte key for %s)", ErrKey, len(key), cipherName)
	}
	e := &Encrypter{key: bytes.Clone(key), cipher: cipherName, spec: spec, randReader: rand.Reader}
	for _, o := range opts {
		if err := o(e); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// MustNew is like New but panics on error.
func MustNew(key []byte, cipherName string, opts ...Option) *Encrypter {
	e, err := New(key, cipherName, opts...)
	if err != nil {
		panic(err)
	}
	return e
}

// ParseKey decodes an APP_KEY value. A "base64:" prefix means the rest is
// base64; anything else is used as raw bytes, as in the source framework.
// An empty key is an error, the equivalent of MissingAppKeyException.
func ParseKey(s string) ([]byte, error) {
	if s == "" {
		return nil, fmt.Errorf("%w: no application encryption key has been specified", ErrKey)
	}
	if rest, ok := strings.CutPrefix(s, "base64:"); ok {
		k, err := base64.StdEncoding.DecodeString(rest)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrKey, err)
		}
		return k, nil
	}
	return []byte(s), nil
}

// GenerateKey returns a random key of the right size for cipherName (32
// bytes for an unknown cipher, as in the source).
func GenerateKey(cipherName string) []byte {
	size := 32
	if spec, ok := ciphers[strings.ToLower(cipherName)]; ok {
		size = spec.size
	}
	k := make([]byte, size)
	if _, err := rand.Read(k); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return k
}

// Key returns a copy of the current key.
func (e *Encrypter) Key() []byte { return bytes.Clone(e.key) }

// AllKeys returns the current key followed by the previous keys.
func (e *Encrypter) AllKeys() [][]byte {
	out := make([][]byte, 0, 1+len(e.previous))
	out = append(out, bytes.Clone(e.key))
	for _, k := range e.previous {
		out = append(out, bytes.Clone(k))
	}
	return out
}

// Cipher returns the cipher name.
func (e *Encrypter) Cipher() string { return e.cipher }

// payload is the JSON envelope. Field order matches the source's output.
type payload struct {
	IV    string `json:"iv"`
	Value string `json:"value"`
	MAC   string `json:"mac"`
	Tag   string `json:"tag"`
}

func (e *Encrypter) ivLen() int {
	if e.spec.aead {
		return 12
	}
	return aes.BlockSize
}

// Encrypt encrypts value and returns the payload string.
func (e *Encrypter) Encrypt(value []byte) (string, error) {
	iv := make([]byte, e.ivLen())
	if _, err := io.ReadFull(e.randReader, iv); err != nil {
		return "", fmt.Errorf("crypt: could not encrypt the data: %w", err)
	}
	block, err := aes.NewCipher(e.key)
	if err != nil {
		return "", fmt.Errorf("crypt: could not encrypt the data: %w", err)
	}

	var ct, tag []byte
	if e.spec.aead {
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return "", fmt.Errorf("crypt: could not encrypt the data: %w", err)
		}
		sealed := gcm.Seal(nil, iv, value, nil)
		ct, tag = sealed[:len(sealed)-gcm.Overhead()], sealed[len(sealed)-gcm.Overhead():]
	} else {
		ct = pkcs7Pad(value, aes.BlockSize)
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, ct)
	}

	p := payload{
		IV:    base64.StdEncoding.EncodeToString(iv),
		Value: base64.StdEncoding.EncodeToString(ct),
		Tag:   base64.StdEncoding.EncodeToString(tag),
	}
	if !e.spec.aead {
		p.MAC = macHex(p.IV, p.Value, e.key)
	}
	js, err := marshalPayload(p)
	if err != nil {
		return "", fmt.Errorf("crypt: could not encrypt the data: %w", err)
	}
	return base64.StdEncoding.EncodeToString(js), nil
}

// EncryptString encrypts s, the equivalent of the source's encryptString().
func (e *Encrypter) EncryptString(s string) (string, error) { return e.Encrypt([]byte(s)) }

// Decrypt decrypts a payload produced by Encrypt (or by the source
// framework's encryptString). It tries the current key, then the previous
// keys. For CBC, a key is used only if the payload's MAC validates under it.
func (e *Encrypter) Decrypt(s string) ([]byte, error) {
	p, iv, err := e.parsePayload(s)
	if err != nil {
		return nil, err
	}

	var tag []byte
	if p.Tag != "" {
		tag, _ = base64.StdEncoding.DecodeString(p.Tag)
	}
	if e.spec.aead && len(tag) != 16 {
		return nil, decryptErr("Could not decrypt the data.")
	}
	if !e.spec.aead && p.Tag != "" {
		return nil, decryptErr("Unable to use tag because the cipher algorithm does not support AEAD.")
	}

	ct, err := base64.StdEncoding.DecodeString(p.Value)
	if err != nil {
		return nil, decryptErr("Could not decrypt the data.")
	}

	keys := append([][]byte{e.key}, e.previous...)
	if !e.spec.aead {
		// Use the first key whose MAC validates; never decrypt with a key whose
		// MAC did not validate (see testItDoesNotDecryptWithAKeyWhoseMacDidNotValidate).
		for _, k := range keys {
			if hmac.Equal([]byte(macHex(p.IV, p.Value, k)), []byte(p.MAC)) {
				out, err := decryptCBC(k, iv, ct)
				if err != nil {
					return nil, decryptErr("Could not decrypt the data.")
				}
				return out, nil
			}
		}
		return nil, decryptErr("The MAC is invalid.")
	}

	for _, k := range keys {
		block, err := aes.NewCipher(k)
		if err != nil {
			continue
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			continue
		}
		if out, err := gcm.Open(nil, iv, append(bytes.Clone(ct), tag...), nil); err == nil {
			return out, nil
		}
	}
	return nil, decryptErr("Could not decrypt the data.")
}

// DecryptString decrypts a payload into a string.
func (e *Encrypter) DecryptString(s string) (string, error) {
	b, err := e.Decrypt(s)
	return string(b), err
}

// EncryptPHPString encrypts s wrapped in PHP's serialize() string format
// (s:N:"...";), the same as the source framework's encrypt($string). Use it
// only for interop with a PHP app that calls decrypt() with unserialize.
func (e *Encrypter) EncryptPHPString(s string) (string, error) {
	return e.EncryptString(PHPSerializeString(s))
}

// DecryptPHPString decrypts a payload made by the source framework's
// encrypt($string) and removes the PHP serialize() wrapper. Other serialized
// PHP types return an error.
func (e *Encrypter) DecryptPHPString(payload string) (string, error) {
	raw, err := e.DecryptString(payload)
	if err != nil {
		return "", err
	}
	return PHPUnserializeString(raw)
}

func (e *Encrypter) parsePayload(s string) (payload, []byte, error) {
	var p payload
	js, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return p, nil, decryptErr("The payload is invalid.")
	}
	var raw map[string]any
	if err := json.Unmarshal(js, &raw); err != nil {
		return p, nil, decryptErr("The payload is invalid.")
	}
	for _, k := range []string{"iv", "value", "mac"} {
		if _, ok := raw[k].(string); !ok {
			return p, nil, decryptErr("The payload is invalid.")
		}
	}
	if t, present := raw["tag"]; present && t != nil {
		if _, ok := t.(string); !ok {
			return p, nil, decryptErr("The payload is invalid.")
		}
		p.Tag = t.(string)
	}
	p.IV, p.Value, p.MAC = raw["iv"].(string), raw["value"].(string), raw["mac"].(string)
	iv, err := base64.StdEncoding.Strict().DecodeString(p.IV)
	if err != nil || len(iv) != e.ivLen() {
		return p, nil, decryptErr("The payload is invalid.")
	}
	return p, iv, nil
}

// AppearsEncrypted reports whether v looks like an encrypted payload: base64
// JSON with iv, value and mac keys. It does not validate anything.
func AppearsEncrypted(v string) bool {
	js, err := base64.StdEncoding.Strict().DecodeString(v)
	if err != nil {
		return false
	}
	var raw map[string]any
	if json.Unmarshal(js, &raw) != nil {
		return false
	}
	for _, k := range []string{"iv", "value", "mac"} {
		if raw[k] == nil {
			return false
		}
	}
	return true
}

func decryptErr(msg string) error { return fmt.Errorf("%w: %s", ErrDecrypt, msg) }

func macHex(iv, value string, key []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(iv))
	m.Write([]byte(value))
	return hex.EncodeToString(m.Sum(nil))
}

func decryptCBC(key, iv, ct []byte) ([]byte, error) {
	if len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, ErrDecrypt
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ct)
	return pkcs7Unpad(out, aes.BlockSize)
}

func pkcs7Pad(b []byte, size int) []byte {
	n := size - len(b)%size
	out := make([]byte, len(b)+n)
	copy(out, b)
	for i := len(b); i < len(out); i++ {
		out[i] = byte(n)
	}
	return out
}

func pkcs7Unpad(b []byte, size int) ([]byte, error) {
	if len(b) == 0 || len(b)%size != 0 {
		return nil, ErrDecrypt
	}
	n := int(b[len(b)-1])
	if n == 0 || n > size || n > len(b) {
		return nil, ErrDecrypt
	}
	for _, c := range b[len(b)-n:] {
		if int(c) != n {
			return nil, ErrDecrypt
		}
	}
	return b[:len(b)-n], nil
}

// marshalPayload encodes the envelope like PHP's json_encode with
// JSON_UNESCAPED_SLASHES: base64 contains no characters that need escaping
// apart from '/', which stays unescaped.
func marshalPayload(p payload) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// PHPSerializeString returns s in PHP's serialize() string format:
// s:<byte length>:"<s>";.
func PHPSerializeString(s string) string {
	return "s:" + strconv.Itoa(len(s)) + `:"` + s + `";`
}

// PHPUnserializeString reverses PHPSerializeString. It accepts only the
// string form.
func PHPUnserializeString(v string) (string, error) {
	rest, ok := strings.CutPrefix(v, "s:")
	if !ok {
		return "", fmt.Errorf("crypt: not a serialized PHP string")
	}
	colon := strings.IndexByte(rest, ':')
	if colon < 0 {
		return "", fmt.Errorf("crypt: not a serialized PHP string")
	}
	n, err := strconv.Atoi(rest[:colon])
	if err != nil || n < 0 {
		return "", fmt.Errorf("crypt: not a serialized PHP string")
	}
	rest = rest[colon+1:]
	if len(rest) != n+3 || rest[0] != '"' || rest[n+1:] != `";` {
		return "", fmt.Errorf("crypt: not a serialized PHP string")
	}
	return rest[1 : n+1], nil
}

// CookiePrefix returns the source framework's cookie value prefix for
// cookie name: hex(HMAC-SHA1(name+"v2", key)) followed by "|". Encrypted
// cookies carry it inside the encrypted value, binding a value to its
// cookie name.
func CookiePrefix(cookieName string, key []byte) string {
	m := hmac.New(sha1New, key)
	m.Write([]byte(cookieName + "v2"))
	return hex.EncodeToString(m.Sum(nil)) + "|"
}

// RemoveCookiePrefix strips the 41-character prefix, as the source does.
func RemoveCookiePrefix(v string) string {
	if len(v) < 41 {
		return ""
	}
	return v[41:]
}

// ValidateCookiePrefix returns the value without its prefix when the prefix
// is valid for cookieName under one of keys.
func ValidateCookiePrefix(cookieName, value string, keys [][]byte) (string, bool) {
	for _, k := range keys {
		if strings.HasPrefix(value, CookiePrefix(cookieName, k)) {
			return RemoveCookiePrefix(value), true
		}
	}
	return "", false
}
