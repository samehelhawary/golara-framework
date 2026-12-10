package queue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// HandlerMarker is the "job" field of payloads pushed by Golara; the
// source framework writes `Illuminate\Queue\CallQueuedHandler@call`.
const HandlerMarker = "golara"

// PHPHandler is the "job" field of payloads pushed by the source framework.
const PHPHandler = `Illuminate\Queue\CallQueuedHandler@call`

// Payload is a job's envelope, in the source framework's shape, so that
// tools reading the outer fields work with both. Data.Command holds the
// job as JSON; in a payload from the source framework it is a JSON string
// with the PHP-serialized command.
type Payload struct {
	UUID                     string  `json:"uuid"`
	DisplayName              string  `json:"displayName"`
	Job                      string  `json:"job"`
	MaxTries                 *int    `json:"maxTries"`
	MaxExceptions            *int    `json:"maxExceptions"`
	FailOnTimeout            bool    `json:"failOnTimeout"`
	CountCrashesAsExceptions bool    `json:"countCrashesAsExceptions"`
	Backoff                  *string `json:"backoff"`
	Timeout                  *int    `json:"timeout"`
	RetryUntil               *int64  `json:"retryUntil"`
	DeleteWhenMissingModels  bool    `json:"deleteWhenMissingModels"`
	Data                     JobData `json:"data"`
	CreatedAt                int64   `json:"createdAt"`
	Delay                    *int    `json:"delay"`
	// ID and Attempts are added by some drivers (redis).
	ID       string `json:"id,omitempty"`
	Attempts *int   `json:"attempts,omitempty"`
	// Extra holds the other top-level fields, such as those added by
	// payload hooks ("illuminate:log:context"), in their order.
	Extra []Field `json:"-"`
}

// JobData is the payload's "data".
type JobData struct {
	CommandName string          `json:"commandName"`
	Command     json.RawMessage `json:"command"`
	BatchID     *string         `json:"batchId"`
}

// Field is an extra top-level payload field.
type Field struct {
	Key   string
	Value json.RawMessage
}

// Get returns the extra field key.
func (p *Payload) Get(key string) (json.RawMessage, bool) {
	for _, f := range p.Extra {
		if f.Key == key {
			return f.Value, true
		}
	}
	return nil, false
}

// Set adds or replaces the extra field key.
func (p *Payload) Set(key string, value json.RawMessage) {
	for i, f := range p.Extra {
		if f.Key == key {
			p.Extra[i].Value = value
			return
		}
	}
	p.Extra = append(p.Extra, Field{key, value})
}

// IsPHP reports whether the command was serialized by PHP.
func (p *Payload) IsPHP() bool {
	c := bytes.TrimSpace(p.Data.Command)
	return len(c) > 0 && c[0] == '"'
}

// BackoffDurations parses Backoff ("10,20", seconds).
func (p *Payload) BackoffDurations() []time.Duration {
	if p.Backoff == nil || *p.Backoff == "" {
		return nil
	}
	return parseBackoff(*p.Backoff)
}

func parseBackoff(s string) []time.Duration {
	var out []time.Duration
	for part := range strings.SplitSeq(s, ",") {
		n, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			n = 0
		}
		out = append(out, time.Duration(n*float64(time.Second)))
	}
	return out
}

func formatBackoff(ds []time.Duration) *string {
	if len(ds) == 0 {
		return nil
	}
	parts := make([]string, len(ds))
	for i, d := range ds {
		parts[i] = strconv.FormatInt(int64(d.Round(time.Second)/time.Second), 10)
	}
	s := strings.Join(parts, ",")
	return &s
}

// known lists the fields MarshalJSON writes, in the source's order.
var known = map[string]bool{
	"uuid": true, "displayName": true, "job": true, "maxTries": true, "maxExceptions": true,
	"failOnTimeout": true, "countCrashesAsExceptions": true, "backoff": true, "timeout": true,
	"retryUntil": true, "deleteWhenMissingModels": true, "data": true, "createdAt": true,
	"delay": true, "id": true, "attempts": true,
}

// MarshalJSON writes the fields in the source framework's order, the
// extra fields after createdAt (where payload hooks put them). Strings
// are written like PHP's JSON_UNESCAPED_UNICODE, without HTML escaping.
func (p *Payload) MarshalJSON() ([]byte, error) {
	b := make([]byte, 0, 320+len(p.Data.Command))
	b = append(b, `{"uuid":`...)
	b = appendString(b, p.UUID)
	b = append(b, `,"displayName":`...)
	b = appendString(b, p.DisplayName)
	b = append(b, `,"job":`...)
	b = appendString(b, p.Job)
	b = append(b, `,"maxTries":`...)
	b = appendIntPtr(b, p.MaxTries)
	b = append(b, `,"maxExceptions":`...)
	b = appendIntPtr(b, p.MaxExceptions)
	b = append(b, `,"failOnTimeout":`...)
	b = strconv.AppendBool(b, p.FailOnTimeout)
	b = append(b, `,"countCrashesAsExceptions":`...)
	b = strconv.AppendBool(b, p.CountCrashesAsExceptions)
	b = append(b, `,"backoff":`...)
	if p.Backoff == nil {
		b = append(b, "null"...)
	} else {
		b = appendString(b, *p.Backoff)
	}
	b = append(b, `,"timeout":`...)
	b = appendIntPtr(b, p.Timeout)
	b = append(b, `,"retryUntil":`...)
	if p.RetryUntil == nil {
		b = append(b, "null"...)
	} else {
		b = strconv.AppendInt(b, *p.RetryUntil, 10)
	}
	b = append(b, `,"deleteWhenMissingModels":`...)
	b = strconv.AppendBool(b, p.DeleteWhenMissingModels)
	b = append(b, `,"data":{"commandName":`...)
	b = appendString(b, p.Data.CommandName)
	b = append(b, `,"command":`...)
	var err error
	if b, err = appendRaw(b, p.Data.Command); err != nil {
		return nil, err
	}
	b = append(b, `,"batchId":`...)
	if p.Data.BatchID == nil {
		b = append(b, "null"...)
	} else {
		b = appendString(b, *p.Data.BatchID)
	}
	b = append(b, `},"createdAt":`...)
	b = strconv.AppendInt(b, p.CreatedAt, 10)
	for _, f := range p.Extra {
		if known[f.Key] {
			continue
		}
		b = append(b, ',')
		b = appendString(b, f.Key)
		b = append(b, ':')
		if b, err = appendRaw(b, f.Value); err != nil {
			return nil, err
		}
	}
	b = append(b, `,"delay":`...)
	b = appendIntPtr(b, p.Delay)
	if p.ID != "" {
		b = append(b, `,"id":`...)
		b = appendString(b, p.ID)
	}
	if p.Attempts != nil {
		b = append(b, `,"attempts":`...)
		b = strconv.AppendInt(b, int64(*p.Attempts), 10)
	}
	return append(b, '}'), nil
}

func appendIntPtr(b []byte, n *int) []byte {
	if n == nil {
		return append(b, "null"...)
	}
	return strconv.AppendInt(b, int64(*n), 10)
}

func appendRaw(b []byte, raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 {
		return append(b, "null"...), nil
	}
	if !json.Valid(raw) {
		return nil, fmt.Errorf("queue: invalid JSON in payload: %.40s", raw)
	}
	return append(b, raw...), nil
}

const hexDigits = "0123456789abcdef"

// appendString writes s as a JSON string: quotes, backslashes and control
// characters escaped, other characters (and invalid UTF-8) as they are.
func appendString(b []byte, s string) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		b = append(b, s[start:i]...)
		switch c {
		case '"', '\\':
			b = append(b, '\\', c)
		case '\n':
			b = append(b, '\\', 'n')
		case '\r':
			b = append(b, '\\', 'r')
		case '\t':
			b = append(b, '\\', 't')
		default:
			b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
		}
		start = i + 1
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}

// wirePayload is the decoding shape of a payload.
type wirePayload struct {
	UUID                     string          `json:"uuid"`
	DisplayName              string          `json:"displayName"`
	Job                      string          `json:"job"`
	MaxTries                 *int            `json:"maxTries"`
	MaxExceptions            *int            `json:"maxExceptions"`
	FailOnTimeout            bool            `json:"failOnTimeout"`
	CountCrashesAsExceptions bool            `json:"countCrashesAsExceptions"`
	Backoff                  json.RawMessage `json:"backoff"`
	Timeout                  *int            `json:"timeout"`
	RetryUntil               *float64        `json:"retryUntil"`
	DeleteWhenMissingModels  bool            `json:"deleteWhenMissingModels"`
	Data                     *JobData        `json:"data"`
	CreatedAt                float64         `json:"createdAt"`
	Delay                    *int            `json:"delay"`
	ID                       any             `json:"id"`
	Attempts                 *int            `json:"attempts"`
}

// UnmarshalJSON reads a payload, keeping unknown fields in Extra in the
// order of the document.
func (p *Payload) UnmarshalJSON(b []byte) error {
	var w wirePayload
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*p = Payload{
		UUID: w.UUID, DisplayName: w.DisplayName, Job: w.Job, MaxTries: w.MaxTries,
		MaxExceptions: w.MaxExceptions, FailOnTimeout: w.FailOnTimeout,
		CountCrashesAsExceptions: w.CountCrashesAsExceptions, Timeout: w.Timeout,
		DeleteWhenMissingModels: w.DeleteWhenMissingModels, CreatedAt: int64(w.CreatedAt),
		Delay: w.Delay, Attempts: w.Attempts,
	}
	if len(w.Backoff) > 0 && !isNull(w.Backoff) {
		// The source writes a string ("10,20"); accept a number too.
		var s string
		if json.Unmarshal(w.Backoff, &s) != nil {
			s = string(w.Backoff)
		}
		p.Backoff = &s
	}
	if w.RetryUntil != nil {
		u := int64(*w.RetryUntil)
		p.RetryUntil = &u
	}
	if w.Data != nil {
		p.Data = *w.Data
	}
	switch id := w.ID.(type) {
	case string:
		p.ID = id
	case float64:
		p.ID = strconv.FormatFloat(id, 'f', -1, 64)
	}
	p.Extra = extraFields(b)
	return nil
}

// extraFields returns the top-level fields of a valid JSON object that
// are not payload fields, in order.
func extraFields(b []byte) []Field {
	var out []Field
	i := skipSpace(b, 0)
	if i >= len(b) || b[i] != '{' {
		return nil
	}
	i++
	for {
		i = skipSpace(b, i)
		if i >= len(b) || b[i] != '"' {
			return out
		}
		kEnd := skipString(b, i)
		key := b[i:kEnd]
		i = skipSpace(b, kEnd)
		if i >= len(b) || b[i] != ':' {
			return out
		}
		vStart := skipSpace(b, i+1)
		vEnd := skipValue(b, vStart)
		val := json.RawMessage(bytes.Clone(bytes.TrimRight(b[vStart:vEnd], " \t\r\n")))
		if k, err := strconv.Unquote(string(key)); err == nil && !known[k] {
			out = append(out, Field{k, val})
		} else if err != nil {
			var s string
			if json.Unmarshal(key, &s) == nil && !known[s] {
				out = append(out, Field{s, val})
			}
		}
		i = skipSpace(b, vEnd)
		if i >= len(b) || b[i] != ',' {
			return out
		}
		i++
	}
}

func skipSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// skipString returns the index after the string starting at b[i] ('"').
func skipString(b []byte, i int) int {
	for i++; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(b)
}

// skipValue returns the index after the value starting at b[i].
func skipValue(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '"':
			i = skipString(b, i)
			if depth == 0 {
				return i
			}
			continue
		case '{', '[':
			depth++
		case '}', ']':
			if depth == 0 {
				return i
			}
			depth--
			if depth == 0 {
				return i + 1
			}
		case ',':
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return i
}

func isNull(v json.RawMessage) bool { return string(bytes.TrimSpace(v)) == "null" }

// DecodePayload reads a raw payload.
func DecodePayload(raw []byte) (*Payload, error) {
	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("queue: invalid payload: %w", err)
	}
	return &p, nil
}

func intPtr(n int) *int { return &n }
