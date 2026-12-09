package maintenance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// DefaultStatus is the HTTP status returned while the application is down.
const DefaultStatus = http.StatusServiceUnavailable

// Payload is the data written when maintenance mode is activated. Its JSON
// form matches the source framework's down file key for key: every key is
// always present, with null for absent values, and except is always a list.
type Payload struct {
	// Except lists URIs that stay reachable during maintenance.
	Except []string
	// Redirect is the path every request is redirected to, if set.
	Redirect *string
	// Retry is the value of the Retry-After header, if set.
	Retry *Retry
	// Refresh is the number of seconds for the Refresh header, if set.
	Refresh *int
	// Secret is the bypass secret: visiting /{secret} sets the bypass cookie.
	Secret *string
	// Status is the HTTP status of maintenance responses; 0 means 503.
	Status int
	// Template is a pre-rendered response body, if set.
	Template *string
}

// payloadJSON fixes the key order and names of the source down file.
type payloadJSON struct {
	Except   []string        `json:"except"`
	Redirect *string         `json:"redirect"`
	Retry    *Retry          `json:"retry"`
	Refresh  json.RawMessage `json:"refresh"`
	Secret   *string         `json:"secret"`
	Status   int             `json:"status"`
	Template *string         `json:"template"`
}

// StatusCode returns Status, or DefaultStatus when Status is 0.
func (p Payload) StatusCode() int {
	if p.Status == 0 {
		return DefaultStatus
	}
	return p.Status
}

// MarshalJSON writes the payload in the source framework's down file shape.
func (p Payload) MarshalJSON() ([]byte, error) {
	out := payloadJSON{
		Except:   p.Except,
		Redirect: p.Redirect,
		Retry:    p.Retry,
		Refresh:  json.RawMessage("null"),
		Secret:   p.Secret,
		Status:   p.StatusCode(),
		Template: p.Template,
	}
	if out.Except == nil {
		out.Except = []string{}
	}
	if p.Refresh != nil {
		out.Refresh = json.RawMessage(strconv.Itoa(*p.Refresh))
	}
	return json.Marshal(out)
}

// UnmarshalJSON reads a down file. It accepts files written by the source
// framework, where refresh is a numeric string and keys may be missing.
func (p *Payload) UnmarshalJSON(data []byte) error {
	var in payloadJSON
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	refresh, err := parseRefresh(in.Refresh)
	if err != nil {
		return err
	}
	*p = Payload{
		Except:   in.Except,
		Redirect: in.Redirect,
		Retry:    in.Retry,
		Refresh:  refresh,
		Secret:   in.Secret,
		Status:   in.Status,
		Template: in.Template,
	}
	return nil
}

func parseRefresh(raw json.RawMessage) (*int, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	s := string(raw)
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		if s == "" {
			return nil, nil
		}
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("maintenance: invalid refresh value %s", raw)
	}
	return &n, nil
}

// Retry is the Retry-After value of a payload: either a number of seconds or
// a point in time. The source framework stores it as an integer or as an
// RFC 7231 date string in GMT, and so does Retry's JSON form.
type Retry struct {
	// Seconds is used when greater than zero.
	Seconds int
	// At is used when Seconds is zero.
	At time.Time
}

// RetryAfter returns a Retry of the given number of seconds.
func RetryAfter(seconds int) *Retry { return &Retry{Seconds: seconds} }

// RetryAt returns a Retry at the given time.
func RetryAt(t time.Time) *Retry { return &Retry{At: t} }

// HeaderValue returns the Retry-After header value: the seconds, or the time
// formatted as an HTTP date in GMT.
func (r Retry) HeaderValue() string {
	if r.Seconds > 0 {
		return strconv.Itoa(r.Seconds)
	}
	if r.At.IsZero() {
		return ""
	}
	return r.At.UTC().Format(http.TimeFormat)
}

// MarshalJSON writes the seconds as a number, or the time as an RFC 7231
// string.
func (r Retry) MarshalJSON() ([]byte, error) {
	if r.Seconds > 0 {
		return []byte(strconv.Itoa(r.Seconds)), nil
	}
	if r.At.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(r.HeaderValue())
}

// UnmarshalJSON reads a number of seconds or an RFC 7231 date string.
func (r *Retry) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if string(data) == "null" {
		return nil
	}
	if len(data) > 0 && data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		if n, err := strconv.Atoi(s); err == nil {
			*r = Retry{Seconds: n}
			return nil
		}
		t, err := http.ParseTime(s)
		if err != nil {
			return fmt.Errorf("maintenance: invalid retry value %q", s)
		}
		*r = Retry{At: t}
		return nil
	}
	n, err := strconv.Atoi(string(data))
	if err != nil {
		return fmt.Errorf("maintenance: invalid retry value %s", data)
	}
	*r = Retry{Seconds: n}
	return nil
}

// ErrInvalidRetry is returned by ParseRetry for a value that is neither a
// positive number nor a recognised time.
var ErrInvalidRetry = errors.New("maintenance: invalid retry value")

// ParseRetry converts the down command's --retry option, as the source
// framework's DownCommand::getRetryTime does. A positive number is seconds;
// any other non-empty string is parsed as a time with chrono.Parse (times
// without a zone use the clock in ctx). An empty string returns nil.
//
// The source silently stores null for an unparsable time; ParseRetry
// returns ErrInvalidRetry so the command can decide.
func ParseRetry(ctx context.Context, s string) (*Retry, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
		if n > 0 {
			return RetryAfter(int(n)), nil
		}
		return nil, nil
	}
	t, err := chrono.Parse(ctx, s)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrInvalidRetry, s)
	}
	return RetryAt(t), nil
}
