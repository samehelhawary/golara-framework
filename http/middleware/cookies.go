package middleware

import (
	stdhttp "net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/http"
)

// EncryptCookiesOptions configures EncryptCookies.
type EncryptCookiesOptions struct {
	// Except lists cookie names that are sent and read as plain text.
	Except []string
	// Serialize lists cookie names whose encrypted value is a PHP-serialized
	// string, for cookies shared with applications that serialize them.
	Serialize []string
}

// EncryptCookies encrypts every outgoing cookie and decrypts every request
// cookie, as the source framework's EncryptCookies middleware does. Values
// are wire-compatible with the source: the plain value carries the cookie
// name prefix (crypt.CookiePrefix), is encrypted with enc and is sent
// URL-escaped like rawurlencode.
//
// Request cookies that do not decrypt, or whose prefix does not match
// their name under one of enc's keys, are hidden from http.Ctx.Cookie.
// Register it before StartSession and PreventRequestForgery.
func EncryptCookies(enc *crypt.Encrypter, opts EncryptCookiesOptions) http.Middleware {
	key := enc.Key()
	keys := enc.AllKeys()
	except := slices.Clone(opts.Except)
	serialize := slices.Clone(opts.Serialize)
	disabled := func(name string) bool { return slices.Contains(except, name) }
	serialized := func(name string) bool { return slices.Contains(serialize, name) }

	decode := func(name, raw string) (string, bool) {
		if strings.IndexByte(raw, '%') >= 0 {
			if u, err := url.PathUnescape(raw); err == nil {
				raw = u
			}
		}
		var (
			plain string
			err   error
		)
		if serialized(name) {
			plain, err = enc.DecryptPHPString(raw)
		} else {
			plain, err = enc.DecryptString(raw)
		}
		if err != nil {
			return "", false
		}
		return crypt.ValidateCookiePrefix(name, plain, keys)
	}
	encode := func(ck *stdhttp.Cookie) {
		if disabled(ck.Name) || ck.MaxAge < 0 {
			return // deletion cookies carry no value worth encrypting
		}
		plain := crypt.CookiePrefix(ck.Name, key) + ck.Value
		var (
			v   string
			err error
		)
		if serialized(ck.Name) {
			v, err = enc.EncryptPHPString(plain)
		} else {
			v, err = enc.EncryptString(plain)
		}
		if err != nil {
			ck.Value = "" // never send the plain value
			return
		}
		ck.Value = url.QueryEscape(v)
	}

	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			var cache map[string]decoded
			httpKit.SetCookieDecoder(c, func(name, raw string) (string, bool) {
				if disabled(name) {
					return raw, true
				}
				if d, ok := cache[name]; ok && d.raw == raw {
					return d.value, d.ok
				}
				v, ok := decode(name, raw)
				if cache == nil {
					cache = make(map[string]decoded, 4)
				}
				cache[name] = decoded{raw: raw, value: v, ok: ok}
				return v, ok
			})
			httpKit.SetCookieEncoder(c, encode)
			return next(c)
		}
	}
}

type decoded struct {
	raw, value string
	ok         bool
}
