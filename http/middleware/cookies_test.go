package middleware

import (
	stdhttp "net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/http"
)

func readCookies(names ...string) http.Handler {
	return func(c *http.Ctx) error {
		var out []string
		for _, n := range names {
			v, ok := c.Cookie(n)
			if !ok {
				v = "<none>"
			}
			out = append(out, n+"="+v)
		}
		return c.String(200, strings.Join(out, ";"))
	}
}

func TestEncryptCookiesEncryptsResponseCookies(t *testing.T) {
	m := EncryptCookies(testEnc(), EncryptCookiesOptions{Except: []string{"plain"}})
	res := run(t, m, func(c *http.Ctx) error {
		c.SetCookie(&stdhttp.Cookie{Name: "secret", Value: "value", Path: "/"})
		c.SetCookie(&stdhttp.Cookie{Name: "plain", Value: "visible"})
		c.ExpireCookie("gone", "", "")
		return nil
	}, req("GET", "/"))
	ck := cookieNamed(res, "secret")
	if ck == nil || ck.Value == "value" || strings.ContainsAny(ck.Value, "+/=") {
		t.Fatalf("secret cookie: %+v", ck)
	}
	if got := decryptCookie(t, "secret", ck.Value); got != "value" {
		t.Errorf("decrypted %q", got)
	}
	if ck := cookieNamed(res, "plain"); ck == nil || ck.Value != "visible" {
		t.Errorf("plain cookie: %+v", ck)
	}
	if ck := cookieNamed(res, "gone"); ck == nil || ck.Value != "" || ck.MaxAge != -1 {
		t.Errorf("deletion cookie: %+v", ck)
	}
}

func TestEncryptCookiesDecryptsRequestCookies(t *testing.T) {
	enc := testEnc()
	m := EncryptCookies(enc, EncryptCookiesOptions{Except: []string{"plain"}})
	good := encryptCookie(t, enc, "a", "1")
	unescaped, _ := url.QueryUnescape(good)
	r := req("GET", "/")
	for _, ck := range []*stdhttp.Cookie{
		{Name: "a", Value: good},
		{Name: "moved", Value: good},                            // prefix is for "a"
		{Name: "junk", Value: "not-encrypted"},                  // fails to decrypt
		{Name: "plain", Value: "as-is"},                         // excepted
		{Name: "noprefix", Value: mustEnc(t, enc, "no prefix")}, // no prefix at all
	} {
		r.AddCookie(ck)
	}
	h := readCookies("a", "a", "moved", "junk", "plain", "noprefix", "missing")
	res := run(t, m, h, r)
	want := "a=1;a=1;moved=<none>;junk=<none>;plain=as-is;noprefix=<none>;missing=<none>"
	if res.Body.String() != want {
		t.Fatalf("got  %s\nwant %s", res.Body, want)
	}
	// An unescaped value (as some clients send it) is read too.
	r2 := req("GET", "/")
	r2.Header.Set("Cookie", "a="+unescaped)
	if res := run(t, m, readCookies("a"), r2); res.Body.String() != "a=1" {
		t.Errorf("unescaped: %s", res.Body)
	}
}

func mustEnc(t *testing.T, enc *crypt.Encrypter, s string) string {
	t.Helper()
	v, err := enc.EncryptString(s)
	if err != nil {
		t.Fatal(err)
	}
	return url.QueryEscape(v)
}

func TestEncryptCookiesPreviousKeys(t *testing.T) {
	old := crypt.MustNew([]byte(strings.Repeat("o", 32)), crypt.AES256CBC)
	opt := crypt.WithPreviousKeys(old.Key())
	enc := crypt.MustNew(testKey, crypt.AES256CBC, opt)
	r := req("GET", "/")
	r.AddCookie(&stdhttp.Cookie{Name: "a", Value: encryptCookie(t, old, "a", "legacy")})
	if res := run(t, EncryptCookies(enc, EncryptCookiesOptions{}), readCookies("a"), r); res.Body.String() != "a=legacy" {
		t.Fatalf("got %s", res.Body)
	}
}

func TestEncryptCookiesSerialized(t *testing.T) {
	enc := testEnc()
	m := EncryptCookies(enc, EncryptCookiesOptions{Serialize: []string{"s"}})
	res := run(t, m, func(c *http.Ctx) error {
		c.SetCookie(&stdhttp.Cookie{Name: "s", Value: "v"})
		return nil
	}, req("GET", "/"))
	ck := cookieNamed(res, "s")
	raw, _ := url.QueryUnescape(ck.Value)
	plain, err := enc.DecryptPHPString(raw)
	if err != nil || plain != crypt.CookiePrefix("s", testKey)+"v" {
		t.Fatalf("serialized cookie: %q %v", plain, err)
	}
	r := req("GET", "/")
	r.AddCookie(&stdhttp.Cookie{Name: "s", Value: ck.Value})
	if res := run(t, m, readCookies("s"), r); res.Body.String() != "s=v" {
		t.Errorf("read back: %s", res.Body)
	}
}
