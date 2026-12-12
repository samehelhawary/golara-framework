package http

import (
	stdhttp "net/http"
	"time"
)

// NewCookie returns a cookie named name with value, using the source
// framework's defaults: path "/", HttpOnly and SameSite=Lax. minutes is
// its lifetime; 0 makes a session cookie that the browser drops when it
// closes. Change the other fields, such as Domain or Secure, on the
// result before passing it to Ctx.SetCookie.
func NewCookie(name, value string, minutes int) *stdhttp.Cookie {
	ck := &stdhttp.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: stdhttp.SameSiteLaxMode,
	}
	if minutes > 0 {
		ck.MaxAge = minutes * 60
		ck.Expires = time.Now().Add(time.Duration(minutes) * time.Minute)
	}
	return ck
}

// SetCookie adds a Set-Cookie header to the response. When a cookie encoder
// is installed (the EncryptCookies middleware), it runs first. It is the
// equivalent of queueing a cookie with the source framework's cookie jar:
// the header is added immediately, so call it before the response is
// written.
func (c *Ctx) SetCookie(ck *stdhttp.Cookie) {
	if c.cookieEnc != nil {
		c.cookieEnc(ck)
	}
	stdhttp.SetCookie(c.W, ck)
}

// ExpireCookie sends a cookie that deletes name in the browser, the
// equivalent of the source framework's Cookie::expire / forget.
func (c *Ctx) ExpireCookie(name, path, domain string) {
	if path == "" {
		path = "/"
	}
	c.SetCookie(&stdhttp.Cookie{Name: name, Value: "", Path: path, Domain: domain, MaxAge: -1})
}

// setCookieEncoder installs a function that transforms every outgoing cookie
// before it is sent, for example to encrypt its value. The EncryptCookies
// middleware sets it through internal/httpkit; it pairs with
// setCookieDecoder.
func (c *Ctx) setCookieEncoder(enc func(ck *stdhttp.Cookie)) { c.cookieEnc = enc }
