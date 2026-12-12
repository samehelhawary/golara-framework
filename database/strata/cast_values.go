package strata

import (
	"database/sql/driver"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
	"github.com/shopspring/decimal"

	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/str"
	"github.com/samehelhawary/golara-framework/support/uri"

	"github.com/samehelhawary/golara-framework/database/strata/internal/genkit"
)

// jsonTimeLayout is the source framework's date serialization (Carbon's
// toJSON): UTC with microseconds.
const jsonTimeLayout = genkit.TimeLayout

// --- date ------------------------------------------------------------------

// Date is the date cast: a time at the start of its day. Custom formats
// (date:Y-m-d) only change serialization, which API resources handle.
//
// NULL: a NULL column scans into the zero Date, and the zero Date is
// written as NULL. JSON is null for the zero Date, else the source's
// "2024-01-02T00:00:00.000000Z" form.
type Date struct{ time.Time }

// DateOf returns the date of t: midnight of t's day in t's location.
func DateOf(t time.Time) Date {
	if t.IsZero() {
		return Date{}
	}
	y, m, d := t.Date()
	return Date{time.Date(y, m, d, 0, 0, 0, 0, t.Location())}
}

// Scan reads a time or date text.
func (d *Date) Scan(src any) error {
	if x, ok := src.(Date); ok {
		*d = DateOf(x.Time)
		return nil
	}
	t, err := asTime(src)
	*d = DateOf(t)
	return err
}

// Value returns the date as a time at midnight, or nil for the zero Date.
func (d Date) Value() (driver.Value, error) {
	if d.IsZero() {
		return nil, nil
	}
	return DateOf(d.Time).Time, nil
}

// MarshalJSON encodes the date as the source framework serializes dates.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.UTC().Format(jsonTimeLayout))
}

// UnmarshalJSON decodes null or a date text.
func (d *Date) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == nil {
		*d = Date{}
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, *s)
	if err != nil {
		t, err = parseTime(*s)
	}
	*d = DateOf(t)
	return err
}

// --- timestamp ---------------------------------------------------------------

// Timestamp is the timestamp cast: a Unix time in seconds. It scans an
// integer column, or a date-time column converted to its Unix time, and is
// written as the integer. NULL scans as 0; a Timestamp is never NULL.
type Timestamp int64

// Time returns the timestamp as a time.
func (ts Timestamp) Time() time.Time { return time.Unix(int64(ts), 0) }

// Scan reads an integer, a numeric text or a date-time.
func (ts *Timestamp) Scan(src any) error {
	switch x := src.(type) {
	case nil:
		*ts = 0
		return nil
	case time.Time:
		*ts = Timestamp(x.Unix())
		return nil
	case string, []byte:
		s, _ := textOf(x)
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			*ts = Timestamp(n)
			return nil
		}
		t, err := parseTime(s)
		*ts = Timestamp(t.Unix())
		return err
	}
	n, err := asInt(src)
	*ts = Timestamp(n)
	return err
}

// Value returns the Unix time.
func (ts Timestamp) Value() (driver.Value, error) { return int64(ts), nil }

// --- decimal -------------------------------------------------------------------

// Scale gives the number of decimal places of a Decimal (the N of the
// source's decimal:N cast). Define your own for other scales:
//
//	type Scale5 struct{}
//	func (Scale5) Places() int32 { return 5 }
type Scale interface{ Places() int32 }

// The scales of the common decimal:N casts.
type (
	// Scale0 is decimal:0.
	Scale0 struct{}
	// Scale1 is decimal:1.
	Scale1 struct{}
	// Scale2 is decimal:2.
	Scale2 struct{}
	// Scale3 is decimal:3.
	Scale3 struct{}
	// Scale4 is decimal:4.
	Scale4 struct{}
	// Scale6 is decimal:6.
	Scale6 struct{}
	// Scale8 is decimal:8.
	Scale8 struct{}
)

// Places implements Scale.
func (Scale0) Places() int32 { return 0 }

// Places implements Scale.
func (Scale1) Places() int32 { return 1 }

// Places implements Scale.
func (Scale2) Places() int32 { return 2 }

// Places implements Scale.
func (Scale3) Places() int32 { return 3 }

// Places implements Scale.
func (Scale4) Places() int32 { return 4 }

// Places implements Scale.
func (Scale6) Places() int32 { return 6 }

// Places implements Scale.
func (Scale8) Places() int32 { return 8 }

// Decimal is the decimal:N cast, with N given by S: an exact decimal
// rounded half up to S's places, written and serialized as a string with
// exactly that many places ("12.30"), as the source's asDecimal does.
//
// NULL: like sql.NullString, Valid is false for NULL; the zero Decimal is
// NULL. Build values with NewDecimal or DecimalOf.
type Decimal[S Scale] struct {
	D     decimal.Decimal
	Valid bool
}

var hugeExponent = regexp.MustCompile(`(?i)e([+-]?\d+)$`)

// NewDecimal parses s (a number in decimal or exponent form) as a Decimal.
func NewDecimal[S Scale](s string) (Decimal[S], error) {
	var d Decimal[S]
	err := d.Scan(s)
	return d, err
}

// DecimalOf returns d as a Decimal rounded to S's places.
func DecimalOf[S Scale](d decimal.Decimal) Decimal[S] {
	var s S
	return Decimal[S]{D: d.Round(s.Places()), Valid: true}
}

// String returns the decimal with exactly S's places, or "" for NULL.
func (d Decimal[S]) String() string {
	if !d.Valid {
		return ""
	}
	var s S
	return d.D.StringFixed(s.Places())
}

// Scan reads a number or numeric text, rounding it half up to S's places.
// As in the source, a text with an exponent beyond ±1000 is an error.
func (d *Decimal[S]) Scan(src any) error {
	*d = Decimal[S]{}
	var v decimal.Decimal
	switch x := src.(type) {
	case nil:
		return nil
	case Decimal[S]:
		*d = x
		return nil
	case decimal.Decimal:
		v = x
	case string, []byte:
		s, _ := textOf(x)
		s = strings.TrimSpace(s)
		if m := hugeExponent.FindStringSubmatch(s); m != nil {
			if e, err := strconv.Atoi(m[1]); err != nil || e > 1000 || e < -1000 {
				return fmt.Errorf("strata: unable to cast value to a decimal")
			}
		}
		p, err := decimal.NewFromString(s)
		if err != nil {
			return fmt.Errorf("strata: unable to cast value to a decimal: %w", err)
		}
		v = p
	case float64:
		v = decimal.NewFromFloat(x)
	case float32:
		v = decimal.NewFromFloat32(x)
	default:
		n, err := asInt(src)
		if err != nil {
			return fmt.Errorf("strata: unable to cast value to a decimal: %w", err)
		}
		v = decimal.NewFromInt(n)
	}
	*d = DecimalOf[S](v)
	return nil
}

// Value returns the fixed-places text, or nil for NULL.
func (d Decimal[S]) Value() (driver.Value, error) {
	if !d.Valid {
		return nil, nil
	}
	return d.String(), nil
}

// MarshalJSON encodes the decimal as a string, or null.
func (d Decimal[S]) MarshalJSON() ([]byte, error) {
	if !d.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(d.String())
}

// UnmarshalJSON decodes null, a number or a numeric string.
func (d *Decimal[S]) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" {
		*d = Decimal[S]{}
		return nil
	}
	return d.Scan(s)
}

// --- uri and stringable ------------------------------------------------------------

// URI is the AsUri cast: a uri.URI. NULL scans into the empty URI, and an
// empty URI is written and serialized as NULL.
type URI struct{ uri.URI }

// URIOf returns s as a URI cast.
func URIOf(s string) URI { return URI{uri.Of(s)} }

// Scan reads a URI text.
func (u *URI) Scan(src any) error {
	switch x := src.(type) {
	case nil:
		*u = URI{}
		return nil
	case URI:
		*u = x
		return nil
	case uri.URI:
		*u = URI{x}
		return nil
	}
	s, err := asString(src)
	*u = URIOf(s)
	return err
}

// Value returns the URI text, or nil when it is empty.
func (u URI) Value() (driver.Value, error) {
	if s := u.String(); s != "" {
		return s, nil
	}
	return nil, nil
}

// MarshalJSON encodes the URI text, or null when it is empty.
func (u URI) MarshalJSON() ([]byte, error) {
	if s := u.String(); s != "" {
		return json.Marshal(s)
	}
	return []byte("null"), nil
}

// UnmarshalJSON decodes null or a URI text.
func (u *URI) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == nil {
		*u = URI{}
		return nil
	}
	*u = URIOf(*s)
	return nil
}

// Stringable is the AsStringable cast: a str.Stringable, with its fluent
// methods. A NULL column scans as the empty string; a Stringable is never
// written as NULL. (str.Stringable's own Value method returns the string,
// so the cast is a separate type.)
type Stringable struct{ str.Stringable }

// StringableOf returns s as a Stringable cast.
func StringableOf(s string) Stringable { return Stringable{str.Of(s)} }

// Scan reads a text.
func (s *Stringable) Scan(src any) error {
	switch x := src.(type) {
	case Stringable:
		*s = x
		return nil
	case str.Stringable:
		*s = Stringable{x}
		return nil
	}
	v, err := asString(src)
	*s = StringableOf(v)
	return err
}

// Value returns the string.
func (s Stringable) Value() (driver.Value, error) { return s.String(), nil }

// UnmarshalJSON decodes a JSON string.
func (s *Stringable) UnmarshalJSON(b []byte) error {
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = StringableOf(v)
	return nil
}

// --- binary identifiers --------------------------------------------------------------

// isBinary reports whether a database value is raw bytes rather than text:
// it contains a NUL or is not valid UTF-8 (the source's BinaryCodec).
func isBinary(b []byte) bool {
	for _, c := range b {
		if c == 0 {
			return true
		}
	}
	return !utf8.Valid(b)
}

// BinaryUUID is the AsBinary::uuid() cast: a UUID stored as its 16 bytes
// and used, and serialized, as text. A NULL scans as the nil UUID, and the
// nil UUID is written and serialized as NULL (the source encodes a blank
// value as null).
type BinaryUUID struct{ uuid.UUID }

// Scan reads 16 bytes or a UUID text.
func (u *BinaryUUID) Scan(src any) error {
	*u = BinaryUUID{}
	switch x := src.(type) {
	case nil:
		return nil
	case BinaryUUID:
		*u = x
		return nil
	case uuid.UUID:
		u.UUID = x
		return nil
	case []byte:
		if len(x) == 16 && isBinary(x) {
			copy(u.UUID[:], x)
			return nil
		}
		if len(x) == 0 {
			return nil
		}
		return u.UnmarshalText(x)
	case string:
		if x == "" {
			return nil
		}
		if len(x) == 16 && isBinary([]byte(x)) {
			copy(u.UUID[:], x)
			return nil
		}
		return u.UnmarshalText([]byte(x))
	}
	return fmt.Errorf("strata: cannot convert %T to a uuid", src)
}

// Value returns the 16 bytes, or nil for the nil UUID.
func (u BinaryUUID) Value() (driver.Value, error) {
	if u.UUID == uuid.Nil {
		return nil, nil
	}
	return u.UUID[:], nil
}

// MarshalJSON encodes the UUID text, or null.
func (u BinaryUUID) MarshalJSON() ([]byte, error) {
	if u.UUID == uuid.Nil {
		return []byte("null"), nil
	}
	return json.Marshal(u.String())
}

// UnmarshalJSON decodes null or a UUID text.
func (u *BinaryUUID) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == nil {
		*u = BinaryUUID{}
		return nil
	}
	return u.Scan(*s)
}

// BinaryULID is the AsBinary::ulid() cast: a ULID stored as its 16 bytes
// and used, and serialized, as text. NULL is the zero ULID, as for
// BinaryUUID.
type BinaryULID struct{ ulid.ULID }

// Scan reads 16 bytes or a ULID text.
func (u *BinaryULID) Scan(src any) error {
	*u = BinaryULID{}
	switch x := src.(type) {
	case nil:
		return nil
	case BinaryULID:
		*u = x
		return nil
	case ulid.ULID:
		u.ULID = x
		return nil
	case []byte:
		if len(x) == 0 {
			return nil
		}
		if len(x) == 16 && isBinary(x) {
			return u.UnmarshalBinary(x)
		}
		return u.UnmarshalText(x)
	case string:
		return u.Scan([]byte(x))
	}
	return fmt.Errorf("strata: cannot convert %T to a ulid", src)
}

// Value returns the 16 bytes, or nil for the zero ULID.
func (u BinaryULID) Value() (driver.Value, error) {
	if u.IsZero() {
		return nil, nil
	}
	return u.ULID[:], nil
}

// MarshalJSON encodes the ULID text, or null.
func (u BinaryULID) MarshalJSON() ([]byte, error) {
	if u.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(u.String())
}

// UnmarshalJSON decodes null or a ULID text.
func (u *BinaryULID) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == nil {
		*u = BinaryULID{}
		return nil
	}
	return u.Scan(*s)
}

// --- vectors -------------------------------------------------------------------------

// Vector is the AsVector cast for PostgreSQL's pgvector: written as the
// JSON-style text "[1,2.5,3]" pgvector reads, and scanned from that text
// or from the little-endian float32 bytes MariaDB returns. A nil Vector is
// NULL. For MariaDB columns use MariaDBVector.
type Vector []float32

// Scan reads vector text or packed little-endian float32 bytes.
func (v *Vector) Scan(src any) error {
	f, err := scanVector(src)
	*v = f
	return err
}

// Value returns the vector text, or nil.
func (v Vector) Value() (driver.Value, error) {
	if v == nil {
		return nil, nil
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(x), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String(), nil
}

// MariaDBVector is the AsVector cast for MariaDB VECTOR columns. MariaDB
// returns the vector as packed little-endian float32 bytes and does not
// accept bound vector values, so, as the source framework does, the value
// is written inline as vec_fromtext('[1,2.5,-3]') (numbers only, so it is
// safe to inline). A nil MariaDBVector is NULL.
//
// It is a query expression rather than a driver.Valuer, so it can only
// be written through Strata models and the query builder.
type MariaDBVector []float32

// Scan reads packed bytes or vector text.
func (v *MariaDBVector) Scan(src any) error {
	f, err := scanVector(src)
	*v = f
	return err
}

// Value returns the SQL that writes the vector (query.GrammarExpression).
func (v MariaDBVector) Value(query.Grammar) string {
	if v == nil {
		return "null"
	}
	text, _ := Vector(v).Value()
	return "vec_fromtext('" + text.(string) + "')"
}

// StrataEquivalent implements CastComparer.
func (v MariaDBVector) StrataEquivalent(original any) bool {
	o, ok := original.(MariaDBVector)
	if !ok || (v == nil) != (o == nil) || len(v) != len(o) {
		return false
	}
	for i := range v {
		if v[i] != o[i] {
			return false
		}
	}
	return true
}

func scanVector(src any) ([]float32, error) {
	switch x := src.(type) {
	case nil:
		return nil, nil
	case Vector:
		return x, nil
	case MariaDBVector:
		return x, nil
	case []float32:
		return x, nil
	case []float64:
		out := make([]float32, len(x))
		for i, f := range x {
			out[i] = float32(f)
		}
		return out, nil
	case string:
		return scanVector([]byte(x))
	case []byte:
		if len(x) > 0 && x[0] == '[' && !isBinary(x) {
			var f []float32
			err := json.Unmarshal(x, &f)
			if err == nil {
				return f, nil
			}
			if len(x)%4 != 0 {
				return nil, fmt.Errorf("strata: vector cast: %w", err)
			}
		}
		if len(x)%4 != 0 {
			return nil, fmt.Errorf("strata: vector cast: %d bytes is not a float32 vector", len(x))
		}
		out := make([]float32, len(x)/4)
		for i := range out {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(x[4*i:]))
		}
		return out, nil
	}
	return nil, fmt.Errorf("strata: cannot convert %T to a vector", src)
}
