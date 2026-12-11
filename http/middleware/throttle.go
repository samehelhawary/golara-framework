package middleware

import (
	"crypto/md5"  //nolint:gosec // key derivation compatible with the source framework, not security
	"crypto/sha1" //nolint:gosec // key derivation compatible with the source framework, not security
	"encoding/hex"
	stderrors "errors"
	"fmt"
	"math"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Rate limit headers, spelled in canonical form so setting them does not
// allocate.
const (
	hdrLimit     = "X-Ratelimit-Limit"
	hdrRemaining = "X-Ratelimit-Remaining"
	hdrReset     = "X-Ratelimit-Reset"
)

// ErrNoRequestSignature is returned by the throttle middleware when a
// request has neither a user nor a route to derive its key from.
var ErrNoRequestSignature = stderrors.New("middleware: unable to generate the request signature, route unavailable")

// MissingRateLimiterError is returned when a throttle entry names a rate
// limiter that is not defined and is not a number.
type MissingRateLimiterError struct{ Name string }

func (e *MissingRateLimiterError) Error() string {
	return fmt.Sprintf("middleware: rate limiter [%s] is not defined", e.Name)
}

// Throttle builds rate limiting middleware on a ratelimit.Limiter.
type Throttle struct {
	limiter *ratelimit.Limiter
	hash    bool
	user    func(c *http.Ctx) (string, bool)
	redis   RedisResolver
}

// ThrottleOption configures a Throttle.
type ThrottleOption func(*Throttle)

// ThrottleHashKeys sets whether request signatures and named limiter keys
// are hashed (the default) or kept readable.
func ThrottleHashKeys(hash bool) ThrottleOption { return func(t *Throttle) { t.hash = hash } }

// ThrottleUser sets how the authenticated user's identifier is found. A
// request with a user is limited by that identifier instead of its IP,
// and "guest|user" limits pick the user value.
func ThrottleUser(fn func(c *http.Ctx) (id string, ok bool)) ThrottleOption {
	return func(t *Throttle) { t.user = fn }
}

// NewThrottle returns a Throttle that counts in limiter.
func NewThrottle(limiter *ratelimit.Limiter, opts ...ThrottleOption) *Throttle {
	t := &Throttle{limiter: limiter, hash: true}
	for _, o := range opts {
		o(t)
	}
	return t
}

// With returns middleware allowing maxAttempts requests per decay for
// each client, its keys prefixed with prefix.
func (t *Throttle) With(maxAttempts int, decay time.Duration, prefix string) http.Middleware {
	return t.Factory([]string{strconv.Itoa(maxAttempts), strconv.FormatFloat(decay.Minutes(), 'f', -1, 64), prefix})
}

// Using returns middleware applying the named limiter.
func (t *Throttle) Using(name string) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			fn, ok := t.limiter.Limiter(name)
			if !ok {
				return &MissingRateLimiterError{Name: name}
			}
			return t.named(c, next, name, fn)
		}
	}
}

// Factory builds the middleware for a "throttle:..." entry. Its
// parameters are those of the source framework: a single limiter name, or
// maxAttempts (optionally "guest|user"), decay in minutes and a key
// prefix. It has the routing.MiddlewareFactory signature.
func (t *Throttle) Factory(params []string) http.Middleware {
	maxParam, decayParam, prefix := "60", "1", ""
	if len(params) > 0 && params[0] != "" {
		maxParam = params[0]
	}
	if len(params) > 1 && params[1] != "" {
		decayParam = params[1]
	}
	if len(params) > 2 {
		prefix = params[2]
	}
	single := len(params) == 1
	decayMinutes, decayErr := strconv.ParseFloat(decayParam, 64)
	decay := time.Duration(decayMinutes * float64(time.Minute))
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if single {
				if fn, ok := t.limiter.Limiter(maxParam); ok {
					return t.named(c, next, maxParam, fn)
				}
			}
			if decayErr != nil {
				return fmt.Errorf("middleware: invalid throttle decay %q: %w", decayParam, decayErr)
			}
			maxAttempts, err := t.maxAttempts(c, maxParam)
			if err != nil {
				return err
			}
			sig, err := t.signature(c)
			if err != nil {
				return err
			}
			key := sig
			if prefix != "" {
				key = prefix + sig
			}
			return t.handleOne(c, next, ratelimit.NewLimit(key, maxAttempts, decay))
		}
	}
}

func (t *Throttle) userID(c *http.Ctx) (string, bool) {
	if t.user == nil {
		return "", false
	}
	return t.user(c)
}

func (t *Throttle) maxAttempts(c *http.Ctx, param string) (int, error) {
	if guest, user, ok := strings.Cut(param, "|"); ok {
		param = guest
		if _, authed := t.userID(c); authed {
			param = user
		}
	}
	n, err := strconv.ParseFloat(param, 64)
	if err != nil || math.IsNaN(n) {
		return 0, &MissingRateLimiterError{Name: param}
	}
	return int(n), nil
}

func (t *Throttle) signature(c *http.Ctx) (string, error) {
	if id, ok := t.userID(c); ok {
		if !t.hash {
			return id, nil
		}
		return sha1Hex([]byte(id)), nil
	}
	if r := c.Route(); r != nil {
		domain := ""
		if d, ok := r.(interface{ DomainPattern() string }); ok {
			domain = d.DomainPattern()
		}
		ip := c.IP()
		if !t.hash {
			return domain + "|" + ip, nil
		}
		var buf [128]byte
		return sha1Hex(append(append(append(buf[:0], domain...), '|'), ip...)), nil
	}
	return "", ErrNoRequestSignature
}

func sha1Hex(b []byte) string {
	sum := sha1.Sum(b) //nolint:gosec // see import
	return hex.EncodeToString(sum[:])
}

func md5Hex(name, key string) string {
	var buf [128]byte
	sum := md5.Sum(append(append(buf[:0], name...), key...)) //nolint:gosec // see import
	return hex.EncodeToString(sum[:])
}

func (t *Throttle) named(c *http.Ctx, next http.Handler, name string, fn ratelimit.NamedLimiter) error {
	limits := fn(c)
	active := make([]ratelimit.Limit, 0, len(limits))
	for _, lim := range limits {
		if lim.Unlimited() {
			continue
		}
		if t.hash {
			lim.Key = md5Hex(name, lim.Key)
		} else {
			lim.Key = name + ":" + lim.Key
		}
		active = append(active, lim)
	}
	if len(active) == 0 {
		return next(c)
	}
	return t.handle(c, next, active)
}

// throttleState is what the header hook needs, in one allocation. The
// inline arrays hold the common single-limit case.
type throttleState struct {
	t         *Throttle
	c         *http.Ctx
	limits    []ratelimit.Limit
	remaining []int
	limit1    [1]ratelimit.Limit
	rem1      [1]int
}

func (s *throttleState) writeHeaders() {
	h := s.c.W.Header()
	for i := range s.limits {
		rem := s.remaining[i]
		if rem < 0 {
			var err error
			if rem, err = s.t.limiter.Remaining(s.c, s.limits[i].Key, s.limits[i].MaxAttempts); err != nil {
				continue
			}
		}
		setLimitHeaders(h, s.limits[i].MaxAttempts, rem)
	}
}

func (t *Throttle) handleOne(c *http.Ctx, next http.Handler, lim ratelimit.Limit) error {
	s := &throttleState{t: t, c: c}
	s.limit1[0] = lim
	s.limits, s.remaining = s.limit1[:], s.rem1[:]
	return t.run(c, next, s)
}

func (t *Throttle) handle(c *http.Ctx, next http.Handler, limits []ratelimit.Limit) error {
	s := &throttleState{t: t, c: c, limits: limits, remaining: make([]int, len(limits))}
	return t.run(c, next, s)
}

func (t *Throttle) run(c *http.Ctx, next http.Handler, s *throttleState) error {
	if t.redis != nil {
		return t.runRedis(c, next, s)
	}
	limits, remaining := s.limits, s.remaining
	for i := range limits {
		lim := &limits[i]
		limited, err := t.limiter.TooManyAttempts(c, lim.Key, lim.MaxAttempts)
		if err != nil {
			return err
		}
		if limited {
			return t.tooMany(c, lim)
		}
	}
	// remaining[i] is known after an unconditional hit; -1 means the limit
	// has an After callback and is read from the store when headers go out.
	for i := range limits {
		lim := &limits[i]
		if lim.AfterFunc != nil {
			remaining[i] = -1
			continue
		}
		hits, err := t.limiter.Hit(c, lim.Key, lim.Decay)
		if err != nil {
			return err
		}
		remaining[i] = max(0, lim.MaxAttempts-hits)
	}
	c.W.BeforeWriteHeader(s.writeHeaders)
	err := next(c)
	var status int
	for i := range limits {
		lim := &limits[i]
		if lim.AfterFunc == nil {
			continue
		}
		if status == 0 {
			status = responseStatus(c, err)
		}
		if lim.AfterFunc(status) {
			if _, herr := t.limiter.Hit(c, lim.Key, lim.Decay); herr != nil && err == nil {
				err = herr
			}
		}
	}
	return err
}

// responseStatus is the status the response was or will be sent with.
func responseStatus(c *http.Ctx, err error) int {
	if c.W.Written() {
		return c.W.Status()
	}
	if err != nil {
		return errors.StatusOf(err)
	}
	return stdhttp.StatusOK
}

// setLimitHeaders adds the rate limit headers unless a stricter limit
// already set a lower remaining count.
func setLimitHeaders(h stdhttp.Header, maxAttempts, remaining int) {
	if cur := h.Get(hdrRemaining); cur != "" {
		if n, err := strconv.Atoi(cur); err == nil && n <= remaining {
			return
		}
	}
	h.Set(hdrLimit, strconv.Itoa(maxAttempts))
	h.Set(hdrRemaining, strconv.Itoa(remaining))
}

func (t *Throttle) tooMany(c *http.Ctx, lim *ratelimit.Limit) error {
	retry, err := t.limiter.AvailableIn(c, lim.Key)
	if err != nil {
		return err
	}
	return tooManyIn(c, lim, int64(retry/time.Second))
}

// tooManyIn is the response for a limited request that may retry in secs
// seconds.
func tooManyIn(c *http.Ctx, lim *ratelimit.Limit, secs int64) error {
	headers := stdhttp.Header{}
	headers.Set(hdrLimit, strconv.Itoa(lim.MaxAttempts))
	headers.Set(hdrRemaining, "0")
	headers.Set("Retry-After", strconv.FormatInt(secs, 10))
	headers.Set(hdrReset, strconv.FormatInt(chrono.Now(c).Unix()+secs, 10))
	if lim.ResponseFunc != nil {
		return lim.ResponseFunc(c, headers)
	}
	e := errors.HTTP(stdhttp.StatusTooManyRequests, "Too Many Attempts.")
	e.Headers = headers
	return e
}
