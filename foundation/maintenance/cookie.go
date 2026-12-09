package maintenance

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// CookieName is the name of the bypass cookie. The source framework uses
// its own product name; Golara uses golara_maintenance.
const CookieName = "golara_maintenance"

// DefaultCookieTTL is how long a bypass cookie stays valid, as in the source.
const DefaultCookieTTL = 12 * time.Hour

type cookiePayload struct {
	ExpiresAt int64  `json:"expires_at"`
	MAC       string `json:"mac"`
}

// BypassCookie returns the name, value and expiry of a bypass cookie signed
// with secret, the equivalent of MaintenanceModeBypassCookie::create. The
// value is base64 of {"expires_at":<unix>,"mac":<hex HMAC-SHA256 of
// expires_at keyed by secret>}, the same format as the source. A ttl of 0
// or less means DefaultCookieTTL.
func BypassCookie(secret string, now time.Time, ttl time.Duration) (name, value string, expires time.Time) {
	if ttl <= 0 {
		ttl = DefaultCookieTTL
	}
	expires = now.Add(ttl).Truncate(time.Second)
	ts := expires.Unix()
	data, _ := json.Marshal(cookiePayload{ExpiresAt: ts, MAC: sign(strconv.FormatInt(ts, 10), secret)})
	return CookieName, base64.StdEncoding.EncodeToString(data), expires
}

// ValidBypassCookie reports whether value is a bypass cookie signed with
// secret that has not expired at now, the equivalent of
// MaintenanceModeBypassCookie::isValid. The MAC is compared in constant
// time.
func ValidBypassCookie(value, secret string, now time.Time) bool {
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		if raw, err = base64.RawStdEncoding.DecodeString(value); err != nil {
			return false
		}
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	expiresAt, ok := numericString(fields["expires_at"])
	if !ok {
		return false
	}
	var mac string
	if fields["mac"] == nil || json.Unmarshal(fields["mac"], &mac) != nil {
		return false
	}
	if !hmac.Equal([]byte(sign(expiresAt, secret)), []byte(mac)) {
		return false
	}
	ts, err := strconv.ParseInt(expiresAt, 10, 64)
	return err == nil && ts >= now.Unix()
}

// numericString returns the decimal text of an integer JSON value, given as
// a number or a numeric string. Fractional values are rejected.
func numericString(raw json.RawMessage) (string, bool) {
	if raw == nil {
		return "", false
	}
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, `"`) {
		if json.Unmarshal(raw, &s) != nil {
			return "", false
		}
	}
	if _, err := strconv.ParseInt(s, 10, 64); err != nil {
		return "", false
	}
	return s, true
}

func sign(msg, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(msg))
	return hex.EncodeToString(h.Sum(nil))
}

const secretAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// SecretLength is the length of GenerateSecret's result, matching the source
// down command's Str::random() default.
const SecretLength = 16

// GenerateSecret returns a random alphanumeric bypass secret of SecretLength
// characters from crypto/rand, as the down command's --with-secret does.
func GenerateSecret() string {
	b := make([]byte, SecretLength)
	buf := make([]byte, 1)
	for i := 0; i < len(b); {
		if _, err := rand.Read(buf); err != nil {
			panic("maintenance: crypto/rand failed: " + err.Error())
		}
		// Reject values that would bias the distribution.
		if v := buf[0]; v < byte(256-256%len(secretAlphabet)) {
			b[i] = secretAlphabet[int(v)%len(secretAlphabet)]
			i++
		}
	}
	return string(b)
}
