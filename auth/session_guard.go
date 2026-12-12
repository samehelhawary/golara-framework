package auth

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // the source framework's key names use sha1 of the class name
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"math"
	stdhttp "net/http"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
	"github.com/samehelhawary/golara-framework/support/timebox"
)

// sessionGuardClass is the source framework's SessionGuard class name. The
// session and cookie key names hash it, so Golara uses the same string and
// a session or "remember me" cookie written by an application on the
// source framework is recognized.
const sessionGuardClass = `Illuminate\Auth\SessionGuard`

var sessionGuardHash = func() string {
	sum := sha1.Sum([]byte(sessionGuardClass)) //nolint:gosec // a name, not a secret
	return hex.EncodeToString(sum[:])
}()

// DefaultRememberDuration is how long the "remember me" cookie lasts:
// 576000 minutes (400 days), as in the source framework.
const DefaultRememberDuration = 576000 * time.Minute

// DefaultTimebox is the minimum duration of a failed login attempt, the
// source framework's auth.timebox_duration default (200000 microseconds).
const DefaultTimebox = 200 * time.Millisecond

// CookieOptions are the attributes of the cookies a guard sends, from the
// session configuration.
type CookieOptions struct {
	Path     string
	Domain   string
	Secure   bool
	SameSite stdhttp.SameSite
}

// SessionGuardOptions configures a SessionGuard. NewSessionGuard uses the
// values as given; Manager fills them from the configuration.
type SessionGuardOptions struct {
	// Hasher checks the password given to LogoutOtherDevices.
	Hasher Hasher
	// Events receives the auth events; nil uses the request's dispatcher
	// (events.From).
	Events *events.Dispatcher
	// Timebox is the minimum duration of Attempt, AttemptWhen and
	// Validate when the credentials are invalid.
	Timebox time.Duration
	// RehashOnLogin rehashes outdated password hashes on login
	// (hashing.rehash_on_login).
	RehashOnLogin bool
	// HashKey keys the password hash MAC kept in the session and the
	// "remember me" cookie (app.key, used as the raw string).
	HashKey string
	// RememberDuration is the "remember me" cookie lifetime;
	// DefaultRememberDuration when zero.
	RememberDuration time.Duration
	// Cookie gives the cookie attributes.
	Cookie CookieOptions
}

// SessionGuard keeps the user signed in with the session and the
// "remember me" cookie: the source framework's SessionGuard. Build one
// per request with Manager.Guard, or NewSessionGuard.
type SessionGuard struct {
	GuardHelpers
	c    *http.Ctx
	opts SessionGuardOptions

	lastAttempted   Authenticatable
	viaRemember     bool
	loggedOut       bool
	recallAttempted bool
	queuedRecaller  bool
}

var (
	_ StatefulGuard     = (*SessionGuard)(nil)
	_ SupportsBasicAuth = (*SessionGuard)(nil)
)

// NewSessionGuard returns a session guard named name for the request c.
func NewSessionGuard(name string, provider UserProvider, c *http.Ctx, opts SessionGuardOptions) *SessionGuard {
	if opts.RememberDuration == 0 {
		opts.RememberDuration = DefaultRememberDuration
	}
	return &SessionGuard{GuardHelpers: NewGuardHelpers(name, provider), c: c, opts: opts}
}

// SessionKey returns the session key holding the user's identifier:
// login_{name}_{sha1 of the source's SessionGuard class name}.
func (g *SessionGuard) SessionKey() string { return SessionKeyFor(g.name) }

// SessionKeyFor returns the session key of the session guard named name.
func SessionKeyFor(name string) string { return "login_" + name + "_" + sessionGuardHash }

// RecallerName returns the "remember me" cookie name:
// remember_{name}_{sha1 of the source's SessionGuard class name}.
func (g *SessionGuard) RecallerName() string { return RecallerNameFor(g.name) }

// RecallerNameFor returns the "remember me" cookie name of the session
// guard named name.
func RecallerNameFor(name string) string { return "remember_" + name + "_" + sessionGuardHash }

// PasswordHashKey returns the session key holding the password hash MAC:
// password_hash_{name}.
func (g *SessionGuard) PasswordHashKey() string { return "password_hash_" + g.name }

// Request returns the guard's request.
func (g *SessionGuard) Request() *http.Ctx { return g.c }

func (g *SessionGuard) session() http.Session {
	if g.c == nil {
		return nil
	}
	return g.c.Session()
}

// fire dispatches an auth event for the guard.
func fire[E any](g *SessionGuard, e E) error { return Fire(requestOf(g.c), g.opts.Events, e) }

// User returns the authenticated user: the one whose identifier is in the
// session, else the one the "remember me" cookie names. It is resolved
// once per request.
func (g *SessionGuard) User() (Authenticatable, error) {
	if g.loggedOut {
		return nil, nil
	}
	if g.user != nil || g.resolved {
		return g.user, nil
	}
	ctx := requestOf(g.c)
	if s := g.session(); s != nil {
		if id, ok := s.Get(g.SessionKey()); ok && id != nil && g.provider != nil {
			u, err := g.provider.RetrieveByID(ctx, normalizeID(id))
			if err != nil {
				return nil, err
			}
			if u != nil {
				g.user = u
				if err := fire(g, Authenticated{Guard: g.name, User: u}); err != nil {
					return nil, err
				}
			}
		}
	}
	if g.user == nil {
		if r, ok := g.recaller(); ok {
			u, err := g.userFromRecaller(r)
			if err != nil {
				return nil, err
			}
			if u != nil {
				g.user = u
				if err := g.updateSession(u.AuthIdentifier()); err != nil {
					return nil, err
				}
				if err := fire(g, Login{Guard: g.name, User: u, Remember: true}); err != nil {
					return nil, err
				}
			}
		}
	}
	g.resolved = true
	return g.user, nil
}

func (g *SessionGuard) userFromRecaller(r Recaller) (Authenticatable, error) {
	if !r.Valid() || g.recallAttempted || g.provider == nil {
		return nil, nil
	}
	g.recallAttempted = true
	u, err := g.provider.RetrieveByToken(requestOf(g.c), r.ID(), r.Token())
	if err != nil {
		return nil, err
	}
	g.viaRemember = u != nil
	if u == nil {
		return nil, nil
	}
	pw, hash := u.AuthPassword(), r.Hash()
	if constEq(g.HashPasswordForCookie(pw), hash) || constEq(pw, hash) {
		return u, nil
	}
	return nil, nil
}

// recaller returns the request's "remember me" cookie.
func (g *SessionGuard) recaller() (Recaller, bool) {
	if g.c == nil {
		return Recaller{}, false
	}
	v, ok := g.c.Cookie(g.RecallerName())
	if !ok || v == "" {
		return Recaller{}, false
	}
	return NewRecaller(v), true
}

// Check reports whether a user is authenticated.
func (g *SessionGuard) Check() bool { return check(g) }

// Guest reports whether no user is authenticated.
func (g *SessionGuard) Guest() bool { return !g.Check() }

// Authenticate returns the user or an *AuthenticationError.
func (g *SessionGuard) Authenticate() (Authenticatable, error) { return authenticate(g) }

// ID returns the user's identifier, or the one in the session when the
// user cannot be loaded.
func (g *SessionGuard) ID() any {
	if g.loggedOut {
		return nil
	}
	if u, err := g.User(); err == nil && u != nil {
		return u.AuthIdentifier()
	}
	if s := g.session(); s != nil {
		if id, ok := s.Get(g.SessionKey()); ok {
			return normalizeID(id)
		}
	}
	return nil
}

// SetUser sets the user and dispatches Authenticated.
func (g *SessionGuard) SetUser(u Authenticatable) error {
	g.user = u
	g.loggedOut = false
	return fire(g, Authenticated{Guard: g.name, User: u})
}

// LastAttempted returns the user found by the last Attempt, Once or
// Validate.
func (g *SessionGuard) LastAttempted() Authenticatable { return g.lastAttempted }

// ViaRemember reports whether the user came from the "remember me"
// cookie.
func (g *SessionGuard) ViaRemember() bool { return g.viaRemember }

// Validate reports whether the credentials are valid, taking at least
// the timebox duration when they are not.
func (g *SessionGuard) Validate(credentials Credentials) (bool, error) {
	return timebox.Call(requestOf(g.c), g.opts.Timebox, func(t *timebox.Timebox) (bool, error) {
		u, err := g.retrieve(credentials)
		if err != nil {
			return false, err
		}
		ok, err := g.hasValidCredentials(u, credentials)
		if ok && err == nil {
			t.ReturnEarly()
		}
		return ok, err
	})
}

func (g *SessionGuard) retrieve(credentials Credentials) (Authenticatable, error) {
	if g.provider == nil {
		return nil, nil
	}
	u, err := g.provider.RetrieveByCredentials(requestOf(g.c), credentials)
	g.lastAttempted = u
	return u, err
}

func (g *SessionGuard) hasValidCredentials(u Authenticatable, credentials Credentials) (bool, error) {
	if u == nil {
		return false, nil
	}
	ok, err := g.provider.ValidateCredentials(requestOf(g.c), u, credentials)
	if err != nil || !ok {
		return false, err
	}
	return true, fire(g, Validated{Guard: g.name, User: u})
}

func (g *SessionGuard) rehashIfRequired(u Authenticatable, credentials Credentials) error {
	if !g.opts.RehashOnLogin {
		return nil
	}
	return g.provider.RehashPasswordIfRequired(requestOf(g.c), u, credentials, false)
}

// Once authenticates the user for this request only.
func (g *SessionGuard) Once(credentials Credentials) (bool, error) {
	if err := fire(g, Attempting{Guard: g.name, Credentials: credentials}); err != nil {
		return false, err
	}
	ok, err := g.Validate(credentials)
	if err != nil {
		return false, err
	}
	if ok {
		if err := g.rehashIfRequired(g.lastAttempted, credentials); err != nil {
			return false, err
		}
		return true, g.SetUser(g.lastAttempted)
	}
	return false, fire(g, Failed{Guard: g.name, User: g.lastAttempted, Credentials: credentials})
}

// OnceUsingID authenticates the user with the identifier for this request
// only.
func (g *SessionGuard) OnceUsingID(id any) (Authenticatable, error) {
	if g.provider == nil {
		return nil, nil
	}
	u, err := g.provider.RetrieveByID(requestOf(g.c), id)
	if err != nil || u == nil {
		return nil, err
	}
	return u, g.SetUser(u)
}

// Attempt signs in the user matching the credentials when the password
// is right. It takes at least the timebox duration when it fails.
func (g *SessionGuard) Attempt(credentials Credentials, remember bool) (bool, error) {
	return g.AttemptWhen(credentials, nil, remember)
}

// AttemptWhen is Attempt with extra checks: the user is signed in only
// when every callback returns true for them.
func (g *SessionGuard) AttemptWhen(credentials Credentials, callbacks []func(u Authenticatable, g *SessionGuard) bool, remember bool) (bool, error) {
	return timebox.Call(requestOf(g.c), g.opts.Timebox, func(t *timebox.Timebox) (bool, error) {
		if err := fire(g, Attempting{Guard: g.name, Credentials: credentials, Remember: remember}); err != nil {
			return false, err
		}
		u, err := g.retrieve(credentials)
		if err != nil {
			return false, err
		}
		ok, err := g.hasValidCredentials(u, credentials)
		if err != nil {
			return false, err
		}
		if ok {
			for _, cb := range callbacks {
				if !cb(u, g) {
					ok = false
					break
				}
			}
		}
		if ok {
			if err := g.rehashIfRequired(u, credentials); err != nil {
				return false, err
			}
			if err := g.Login(u, remember); err != nil {
				return false, err
			}
			t.ReturnEarly()
			return true, nil
		}
		return false, fire(g, Failed{Guard: g.name, User: u, Credentials: credentials})
	})
}

// LoginUsingID signs in the user with the identifier.
func (g *SessionGuard) LoginUsingID(id any, remember bool) (Authenticatable, error) {
	if g.provider == nil {
		return nil, nil
	}
	u, err := g.provider.RetrieveByID(requestOf(g.c), id)
	if err != nil || u == nil {
		return nil, err
	}
	return u, g.Login(u, remember)
}

// Login signs the user in: it stores the identifier in a regenerated
// session, keeps a MAC of the password hash for AuthenticateSession and,
// when remember is true, sends the "remember me" cookie.
func (g *SessionGuard) Login(u Authenticatable, remember bool) error {
	if err := g.updateSession(u.AuthIdentifier()); err != nil {
		return err
	}
	s := g.session()
	if pw := u.AuthPassword(); pw != "" {
		s.Put(g.PasswordHashKey(), g.HashPasswordForCookie(pw))
	} else {
		s.Forget(g.PasswordHashKey())
	}
	if remember {
		if u.RememberToken() == "" {
			if err := g.cycleRememberToken(u); err != nil {
				return err
			}
		}
		g.queueRecallerCookie(u)
	}
	if err := fire(g, Login{Guard: g.name, User: u, Remember: remember}); err != nil {
		return err
	}
	return g.SetUser(u)
}

func (g *SessionGuard) updateSession(id any) error {
	s := g.session()
	if s == nil {
		return ErrNoSession
	}
	s.Put(g.SessionKey(), id)
	return s.RegenerateAndDestroy()
}

func (g *SessionGuard) queueRecallerCookie(u Authenticatable) {
	value := stringAttr(u.AuthIdentifier()) + "|" + u.RememberToken() + "|" + g.HashPasswordForCookie(u.AuthPassword())
	g.unqueueRecaller()
	d := g.opts.RememberDuration
	g.c.SetCookie(&stdhttp.Cookie{
		Name:     g.RecallerName(),
		Value:    value,
		Path:     cookiePath(g.opts.Cookie.Path),
		Domain:   g.opts.Cookie.Domain,
		Secure:   g.opts.Cookie.Secure,
		HttpOnly: true,
		SameSite: g.opts.Cookie.SameSite,
		Expires:  chrono.Now(g.c).Add(d),
		MaxAge:   int(math.Min(d.Seconds(), math.MaxInt32)),
	})
	g.queuedRecaller = true
}

// unqueueRecaller removes a "remember me" cookie this request already
// queued, the source's CookieJar::unqueue.
func (g *SessionGuard) unqueueRecaller() {
	if !g.queuedRecaller || g.c == nil || g.c.W == nil || g.c.W.Written() {
		return
	}
	h := g.c.W.Header()
	prefix := g.RecallerName() + "="
	var kept []string
	for _, v := range h.Values("Set-Cookie") {
		if !strings.HasPrefix(v, prefix) {
			kept = append(kept, v)
		}
	}
	h.Del("Set-Cookie")
	for _, v := range kept {
		h.Add("Set-Cookie", v)
	}
	g.queuedRecaller = false
}

func cookiePath(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

// HashPasswordForCookie returns the HMAC-SHA256 (hex) of a password hash,
// keyed with the hash key, that the session and the "remember me" cookie
// hold instead of the hash itself.
func (g *SessionGuard) HashPasswordForCookie(passwordHash string) string {
	return HashPasswordForCookie(g.opts.HashKey, passwordHash)
}

// HashPasswordForCookie returns the HMAC-SHA256 (hex) of passwordHash
// keyed with key ("base-key-for-password-hash-mac" when empty), as the
// source framework's SessionGuard::hashPasswordForCookie.
func HashPasswordForCookie(key, passwordHash string) string {
	if key == "" {
		key = "base-key-for-password-hash-mac"
	}
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(passwordHash))
	return hex.EncodeToString(m.Sum(nil))
}

// Logout signs the user out: it removes the identifier from the session,
// expires the "remember me" cookie and cycles the remember token. It does
// not invalidate the session; applications do that after logging out.
func (g *SessionGuard) Logout() error {
	u, err := g.User()
	if err != nil {
		return err
	}
	g.clearUserData()
	if g.user != nil && u.RememberToken() != "" {
		if err := g.cycleRememberToken(u); err != nil {
			return err
		}
	}
	err = fire(g, Logout{Guard: g.name, User: u})
	g.user = nil
	g.loggedOut = true
	return err
}

// LogoutCurrentDevice signs the user out of this session only, leaving
// the remember token, so other devices stay signed in.
func (g *SessionGuard) LogoutCurrentDevice() error {
	u, err := g.User()
	if err != nil {
		return err
	}
	g.clearUserData()
	err = fire(g, CurrentDeviceLogout{Guard: g.name, User: u})
	g.user = nil
	g.loggedOut = true
	return err
}

func (g *SessionGuard) clearUserData() {
	if s := g.session(); s != nil {
		s.Forget(g.SessionKey())
	}
	g.unqueueRecaller()
	if _, ok := g.recaller(); ok {
		g.c.SetCookie(&stdhttp.Cookie{
			Name:   g.RecallerName(),
			Value:  "",
			Path:   cookiePath(g.opts.Cookie.Path),
			Domain: g.opts.Cookie.Domain,
			MaxAge: -1,
		})
	}
}

func (g *SessionGuard) cycleRememberToken(u Authenticatable) error {
	token := str.Random(60)
	u.SetRememberToken(token)
	return g.provider.UpdateRememberToken(requestOf(g.c), u, token)
}

// LogoutOtherDevices signs the user out of their other sessions: it
// checks password, then rehashes it, which invalidates the password hash
// other sessions and "remember me" cookies hold (with the AuthenticateSession
// middleware). It returns ErrPasswordMismatch for a wrong password.
func (g *SessionGuard) LogoutOtherDevices(password string) error {
	u, err := g.User()
	if err != nil || u == nil {
		return err
	}
	if g.opts.Hasher == nil || !g.opts.Hasher.Check(password, u.AuthPassword()) {
		return ErrPasswordMismatch
	}
	if err := g.provider.RehashPasswordIfRequired(requestOf(g.c), u, Credentials{"password": password}, true); err != nil {
		return err
	}
	if _, ok := g.recaller(); ok || g.queuedRecaller {
		g.queueRecallerCookie(u)
	}
	if s := g.session(); s != nil && u.AuthPassword() != "" {
		s.Put(g.PasswordHashKey(), g.HashPasswordForCookie(u.AuthPassword()))
	}
	return fire(g, OtherDeviceLogout{Guard: g.name, User: u})
}

// Basic signs in with the request's HTTP Basic credentials unless a user
// is already authenticated. field is the column matched against the user
// name ("email" when empty).
func (g *SessionGuard) Basic(field string, extra Credentials) error {
	if g.Check() {
		return nil
	}
	creds, ok := g.basicCredentials(field)
	if ok {
		ok, err := g.Attempt(mergeCredentials(creds, extra), false)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}
	return failedBasic()
}

// OnceBasic authenticates with the request's HTTP Basic credentials for
// this request only.
func (g *SessionGuard) OnceBasic(field string, extra Credentials) error {
	creds, _ := g.basicCredentials(field)
	ok, err := g.Once(mergeCredentials(creds, extra))
	if err != nil {
		return err
	}
	if !ok {
		return failedBasic()
	}
	return nil
}

func (g *SessionGuard) basicCredentials(field string) (Credentials, bool) {
	if field == "" {
		field = "email"
	}
	if g.c == nil {
		return Credentials{field: nil, "password": nil}, false
	}
	user, pass, ok := g.c.R.BasicAuth()
	if !ok || user == "" {
		return Credentials{field: nil, "password": nil}, false
	}
	return Credentials{field: user, "password": pass}, true
}

// failedBasic is the source's UnauthorizedHttpException('Basic',
// 'Invalid credentials.').
func failedBasic() error {
	return errors.HTTP(stdhttp.StatusUnauthorized, "Invalid credentials.").WithHeader("WWW-Authenticate", "Basic")
}

func mergeCredentials(a, b Credentials) Credentials {
	out := make(Credentials, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func constEq(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// normalizeID turns an identifier read back from the session, where JSON
// decoding makes numbers float64, into an int64 when it is integral.
func normalizeID(id any) any {
	if f, ok := id.(float64); ok && f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return int64(f)
	}
	return id
}
