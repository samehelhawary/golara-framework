package http

import stdhttp "net/http"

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

// SetCookieEncoder installs a function that transforms every outgoing cookie
// before it is sent, for example to encrypt its value. The EncryptCookies
// middleware calls it; it pairs with SetCookieDecoder.
func (c *Ctx) SetCookieEncoder(enc func(ck *stdhttp.Cookie)) { c.cookieEnc = enc }
