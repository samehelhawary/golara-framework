package strata

import (
	"context"
	"database/sql/driver"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
	"github.com/shopspring/decimal"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/collection"
	"github.com/samehelhawary/golara-framework/support/fluent"
	"github.com/samehelhawary/golara-framework/support/str"
	"github.com/samehelhawary/golara-framework/support/uri"
)

type castRole string

// point is a custom cast: any Scanner and Valuer.
type point struct{ X, Y int }

func (p *point) Scan(src any) error {
	s, _ := textOf(src)
	if s == "" {
		*p = point{}
		return nil
	}
	_, err := fmtSscanf(s, p)
	return err
}

func (p point) Value() (driver.Value, error) { return pointText(p), nil }

func pointText(p point) string {
	b, _ := json.Marshal([]int{p.X, p.Y})
	return string(b)
}

func fmtSscanf(s string, p *point) (int, error) {
	var xy []int
	if err := json.Unmarshal([]byte(s), &xy); err != nil || len(xy) != 2 {
		return 0, errors.New("bad point")
	}
	p.X, p.Y = xy[0], xy[1]
	return 2, nil
}

// castModel uses every cast.
type castModel struct {
	Model
	ID      int64
	Options JSON[map[string]any]
	Tags    JSON[[]string]
	Secret  Encrypted[string]
	Secrets Encrypted[map[string]any]
	Price   Decimal[Scale2]
	Born    Date
	Link    URI
	Title   Stringable
	Ref     BinaryUUID
	Emb     Vector
	Roles   JSON[[]castRole]
	Seen    Timestamp
	Where   point
}

const castTable = `create table casts (id integer primary key autoincrement, options text, tags text, secret text,
	secrets text, price numeric, born date, link text, title text, ref blob, emb text, roles text, seen integer, "where" text)`

func init() {
	Register(&Meta[castModel]{
		Name: "Cast", Table: "casts", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "options", "tags", "secret", "secrets", "price", "born", "link", "title", "ref", "emb", "roles", "seen", "where"},
		Ptr: func(m *castModel, i int) any {
			return []any{&m.ID, &m.Options, &m.Tags, &m.Secret, &m.Secrets, &m.Price, &m.Born, &m.Link, &m.Title, &m.Ref, &m.Emb, &m.Roles, &m.Seen, &m.Where}[i]
		},
		Value: func(m *castModel, i int) any {
			return []any{m.ID, m.Options, m.Tags, m.Secret, m.Secrets, m.Price, m.Born, m.Link, m.Title, m.Ref, m.Emb, m.Roles, m.Seen, m.Where}[i]
		},
		State: func(m *castModel) *State { return m.StrataState() },
	})
	registerIntCast()
}

func withEncrypter(t testing.TB, e *crypt.Encrypter) {
	t.Helper()
	prev := CurrentEncrypter()
	SetEncrypter(e)
	t.Cleanup(func() { SetEncrypter(prev) })
}

func testEncrypter() *crypt.Encrypter {
	return crypt.MustNew([]byte(strings.Repeat("k", 32)), crypt.AES256CBC)
}

func setupCasts(t *testing.T) context.Context {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	must(t, conn.Statement(ctx, castTable))
	withEncrypter(t, testEncrypter())
	return ctx
}

func fullCast(t *testing.T) castModel {
	t.Helper()
	price, err := NewDecimal[Scale2]("12.345")
	must(t, err)
	return castModel{
		Options: NewJSON(map[string]any{"a": 1.0, "b": []any{"x"}}),
		Tags:    NewJSON([]string{"go", "php"}),
		Secret:  NewEncrypted("s3cret"),
		Secrets: NewEncrypted(map[string]any{"pin": "1234"}),
		Price:   price,
		Born:    DateOf(time.Date(1990, 5, 6, 13, 14, 15, 0, time.UTC)),
		Link:    URIOf("https://example.com/a?b=c"),
		Title:   StringableOf("hello world"),
		Ref:     BinaryUUID{uuid.MustParse("0190d6a4-5a3b-7c2e-9f00-0123456789ab")},
		Emb:     Vector{1, 2.5, -3},
		Roles:   NewJSON([]castRole{"admin", "editor"}),
		Seen:    Timestamp(1700000000),
		Where:   point{3, 4},
	}
}

// Source: DatabaseEloquentModelTest::testModelAttributesAreCastedWhenPresentInCastsArray
// and the EloquentModel*CastingTest integration cases: every cast round-trips.
func TestCastsRoundTrip(t *testing.T) {
	ctx := setupCasts(t)
	m := fullCast(t)
	must(t, Create(ctx, &m))

	var raw struct {
		secret, secrets, price, emb, tags string
		ref                               []byte
	}
	c, err := Query[castModel](ctx).Connection().Select(ctx, "select secret, secrets, price, emb, tags, ref from casts")
	must(t, err)
	r := c[0]
	raw.secret, _ = textOf(col(r, "secret"))
	raw.secrets, _ = textOf(col(r, "secrets"))
	raw.emb, _ = textOf(col(r, "emb"))
	raw.tags, _ = textOf(col(r, "tags"))
	ref, _ := textOf(col(r, "ref"))
	raw.ref = []byte(ref)
	if strings.Contains(raw.secret, "s3cret") || !strings.HasPrefix(raw.secret, "eyJ") {
		t.Errorf("secret stored in clear: %q", raw.secret)
	}
	if p, err := testEncrypter().DecryptString(raw.secrets); err != nil || p != `{"pin":"1234"}` {
		t.Errorf("encrypted:array payload = %q, %v", p, err)
	}
	if raw.emb != "[1,2.5,-3]" || raw.tags != `["go","php"]` || len(raw.ref) != 16 {
		t.Errorf("raw = %+v", raw)
	}

	got, err := FindOrFail[castModel](ctx, m.ID)
	must(t, err)
	if got.Options.V["a"] != 1.0 || got.Tags.V[1] != "php" || got.Secret.V != "s3cret" || got.Secrets.V["pin"] != "1234" {
		t.Errorf("got %+v", got)
	}
	if got.Price.String() != "12.35" || !got.Born.Equal(time.Date(1990, 5, 6, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("price %s born %v", got.Price, got.Born)
	}
	if got.Link.Host() != "example.com" || got.Title.Upper().String() != "HELLO WORLD" || got.Ref.String() != "0190d6a4-5a3b-7c2e-9f00-0123456789ab" {
		t.Errorf("link %v title %v ref %v", got.Link, got.Title, got.Ref)
	}
	if len(got.Emb) != 3 || got.Emb[1] != 2.5 || got.Roles.V[0] != "admin" || got.Seen.Time().Unix() != 1700000000 || got.Where != (point{3, 4}) {
		t.Errorf("emb %v roles %v seen %v where %v", got.Emb, got.Roles, got.Seen, got.Where)
	}
	if IsDirty(&got) {
		t.Errorf("freshly loaded model is dirty: %v", GetDirty(&got))
	}
}

// Source: DatabaseEloquentModelTest::testModelAttributeCastingPreservesNull
func TestCastsNull(t *testing.T) {
	ctx := setupCasts(t)
	var m castModel
	must(t, Create(ctx, &m))
	rows, err := Query[castModel](ctx).Connection().Select(ctx, "select * from casts")
	must(t, err)
	for _, c := range []string{"options", "tags", "secrets", "price", "born", "link", "ref", "emb", "roles"} {
		if v := col(rows[0], c); v != nil {
			t.Errorf("%s = %#v, want NULL", c, v)
		}
	}
	// A string is never NULL: it is encrypted as is.
	if s, _ := textOf(col(rows[0], "secret")); s == "" {
		t.Error("empty string secret was not encrypted")
	}
	got, err := FindOrFail[castModel](ctx, m.ID)
	must(t, err)
	if got.Options.V != nil || got.Tags.V != nil || got.Price.Valid || !got.Born.IsZero() || got.Emb != nil || got.Secrets.V != nil {
		t.Errorf("got %+v", got)
	}
	if IsDirty(&got) {
		t.Errorf("dirty: %v", GetDirty(&got))
	}
}

// Source: DatabaseEloquentModelTest::testDirtyOnCastOrDateAttributes,
// testDirtyOnCastedObjects, testDirtyOnCastedCollection, testDirtyOnCastedEncryptedCollection.
func TestCastsDirty(t *testing.T) {
	ctx := setupCasts(t)
	m := fullCast(t)
	must(t, Create(ctx, &m))
	got, err := FindOrFail[castModel](ctx, m.ID)
	must(t, err)

	// Same content, new values: clean.
	got.Options = NewJSON(map[string]any{"b": []any{"x"}, "a": 1.0})
	got.Secret = NewEncrypted("s3cret")
	got.Secrets = NewEncrypted(map[string]any{"pin": "1234"})
	got.Price, _ = NewDecimal[Scale2]("12.35")
	got.Born = DateOf(time.Date(1990, 5, 6, 23, 0, 0, 0, time.UTC))
	got.Emb = Vector{1, 2.5, -3}
	if IsDirty(&got) {
		t.Fatalf("dirty after same-content assignment: %v", GetDirty(&got))
	}

	// In-place change of a loaded map: dirty.
	got.Options.V["a"] = 2.0
	got.Tags.V[0] = "rust"
	got.Secrets.V["pin"] = "0000"
	dirty := GetDirty(&got)
	for _, c := range []string{"options", "tags", "secrets"} {
		if _, ok := dirty[c]; !ok {
			t.Errorf("%s not dirty: %v", c, dirty)
		}
	}
	if len(dirty) != 3 {
		t.Errorf("dirty = %v", dirty)
	}
	must(t, Save(ctx, &got))
	if IsDirty(&got) {
		t.Fatalf("dirty after save: %v", GetDirty(&got))
	}

	// After a save, in-place changes are still seen.
	got.Options.V["c"] = true
	if !IsDirty(&got, "options") || IsDirty(&got, "tags") {
		t.Errorf("after save: %v", GetDirty(&got))
	}
	must(t, Save(ctx, &got))

	fresh, err := FindOrFail[castModel](ctx, m.ID)
	must(t, err)
	if fresh.Options.V["c"] != true || fresh.Tags.V[0] != "rust" || fresh.Secrets.V["pin"] != "0000" {
		t.Errorf("fresh = %+v", fresh)
	}
}

// Source: DatabaseEloquentModelTest::testDirtyOnEncryptedWithPreviousKeys
// (encrypted columns are rewritten when keys rotate).
func TestEncryptedDirtyWithPreviousKeys(t *testing.T) {
	ctx := setupCasts(t)
	m := castModel{Secret: NewEncrypted("x")}
	must(t, Create(ctx, &m))
	got, err := FindOrFail[castModel](ctx, m.ID)
	must(t, err)
	if IsDirty(&got, "secret") {
		t.Fatal("dirty before rotation")
	}
	withEncrypter(t, crypt.MustNew([]byte(strings.Repeat("n", 32)), crypt.AES256CBC, crypt.WithPreviousKeys([]byte(strings.Repeat("k", 32)))))
	if !IsDirty(&got, "secret") {
		t.Error("not dirty with previous keys")
	}
	must(t, Save(ctx, &got))
	SetEncrypter(crypt.MustNew([]byte(strings.Repeat("n", 32)), crypt.AES256CBC))
	again, err := FindOrFail[castModel](ctx, m.ID)
	must(t, err)
	if again.Secret.V != "x" {
		t.Errorf("re-encrypted = %q", again.Secret.V)
	}
}

// Fill and attribute maps assign Go values and texts to cast fields.
func TestCastsFill(t *testing.T) {
	ctx := setupCasts(t)
	var m castModel
	must(t, Fill(&m, map[string]any{
		"options": map[string]any{"k": "v"},
		"tags":    []string{"a"},
		"roles":   []any{"admin"},
		"secret":  NewEncrypted("p"),
		"secrets": map[string]any{"n": 1},
		"price":   9.999,
		"born":    "2020-02-03",
		"link":    "http://x.test",
		"title":   "t",
		"ref":     "0190d6a4-5a3b-7c2e-9f00-0123456789ab",
		"emb":     []float64{1, 2},
		"seen":    "2023-11-14 22:13:20",
		"where":   "[1,2]",
	}))
	if m.Options.V["k"] != "v" || m.Tags.V[0] != "a" || m.Roles.V[0] != "admin" || m.Secret.V != "p" || m.Secrets.V["n"] != 1 {
		t.Errorf("m = %+v", m)
	}
	if m.Price.String() != "10.00" || m.Born.Day() != 3 || m.Link.Scheme() != "http" || m.Title.String() != "t" || m.Ref.UUID == uuid.Nil || len(m.Emb) != 2 || m.Seen != 1700000000 || m.Where.Y != 2 {
		t.Errorf("m = %+v", m)
	}
	q, err := Query[castModel](ctx).Create(ctx, map[string]any{"options": `{"z":1}`})
	must(t, err)
	if q.Options.V["z"] != 1.0 {
		t.Errorf("options = %v", q.Options.V)
	}
	if err := Fill(&m, map[string]any{"price": "abc"}); err == nil {
		t.Error("bad decimal accepted")
	}
	if err := Fill(&m, map[string]any{"options": `{bad`}); err == nil {
		t.Error("bad json accepted")
	}
}

func TestEncryptedSourcePayload(t *testing.T) {
	// A payload produced by the source framework (key "bbbbbbbbbbbbbbbb",
	// AES-128-CBC, encryptString("foo")).
	const php = "eyJpdiI6Ilg0dFM5TVRibEFqZW54c3lQdWJoVVE9PSIsInZhbHVlIjoiRGJpa2p2ZHI3eUs0dUtRakJneUhUUT09IiwibWFjIjoiMjBjZWYxODdhNThhOTk4MTk1NTc0YTE1MDgzODU1OWE0ZmQ4MDc5ZjMxYThkOGM1ZmM1MzlmYzBkYTBjMWI1ZiIsInRhZyI6IiJ9"
	withEncrypter(t, crypt.MustNew([]byte(strings.Repeat("b", 16)), crypt.AES128CBC))
	var e Encrypted[string]
	must(t, e.Scan(php))
	if e.Get() != "foo" {
		t.Errorf("got %q", e.V)
	}
	var p Encrypted[*string]
	must(t, p.Scan([]byte(php)))
	if p.V == nil || *p.V != "foo" {
		t.Errorf("got %v", p.V)
	}
	must(t, p.Scan(nil))
	if v, err := p.Value(); v != nil || err != nil {
		t.Errorf("nil pointer = %v, %v", v, err)
	}
	var bad Encrypted[map[string]any]
	if err := bad.Scan(php); err == nil {
		t.Error("non-JSON plaintext accepted for a map")
	}
	if err := bad.Scan("garbage"); !errors.Is(err, crypt.ErrDecrypt) {
		t.Errorf("garbage: %v", err)
	}
}

func TestEncryptedWithoutEncrypter(t *testing.T) {
	withEncrypter(t, nil)
	var e Encrypted[string]
	if err := e.Scan("x"); !errors.Is(err, ErrNoEncrypter) {
		t.Errorf("scan: %v", err)
	}
	if _, err := NewEncrypted("x").Value(); !errors.Is(err, ErrNoEncrypter) {
		t.Errorf("value: %v", err)
	}
}

func TestEncryptedMisc(t *testing.T) {
	withEncrypter(t, testEncrypter())
	e := NewEncrypted(map[string]any{"a": 1})
	b, _ := json.Marshal(e)
	if string(b) != `{"a":1}` {
		t.Errorf("json = %s", b)
	}
	var d Encrypted[map[string]any]
	must(t, json.Unmarshal([]byte(`{"x":2}`), &d))
	if d.V["x"] != 2.0 {
		t.Errorf("%v", d.V)
	}
	if e.StrataEquivalent(1) {
		t.Error("equivalent to another type")
	}
	if NewEncrypted[map[string]any](nil).StrataEquivalent(e) || e.StrataEquivalent(NewEncrypted[map[string]any](nil)) {
		t.Error("null equivalent to a value")
	}
	if !NewEncrypted[*string](nil).StrataEquivalent(NewEncrypted[*string](nil)) {
		t.Error("nil pointers differ")
	}
	var c Encrypted[collection.Collection[int]]
	must(t, c.Scan(collection.New(1, 2)))
	if c.V.Count() != 2 {
		t.Errorf("collection = %v", c.V)
	}
	must(t, c.Scan(c))
	if err := c.Scan(func() {}); err == nil {
		t.Error("func accepted")
	}
	var ch Encrypted[chan int]
	if _, err := ch.Value(); err == nil {
		t.Error("chan encoded")
	}
	if ch.StrataEquivalent(ch) {
		t.Error("unencodable value equivalent")
	}
}

// Source: AsCollection, AsFluent, AsEnumCollection, AsArrayObject casts.
func TestJSONCollectionsAndFluent(t *testing.T) {
	var c JSON[collection.Collection[castRole]]
	must(t, c.Scan(`["admin","guest"]`))
	if first, _ := c.V.First(); c.V.Count() != 2 || first != "admin" {
		t.Errorf("collection = %v", c.V)
	}
	v, _ := c.Value()
	if v != `["admin","guest"]` {
		t.Errorf("value = %v", v)
	}
	var f JSON[fluent.Fluent]
	must(t, f.Scan([]byte(`{"name":"taylor","age":30}`)))
	if f.V.Get("name") != "taylor" {
		t.Errorf("fluent = %v", f.V)
	}
	fv, _ := f.Value()
	if fv != `{"age":30,"name":"taylor"}` {
		t.Errorf("fluent value = %v", fv)
	}
	b, _ := json.Marshal(f)
	if string(b) != `{"age":30,"name":"taylor"}` {
		t.Errorf("fluent json = %s", b)
	}
	var obj JSON[*struct{ A int }]
	must(t, obj.Scan(`{"A":5}`))
	if obj.V == nil || obj.V.A != 5 {
		t.Errorf("object = %v", obj.V)
	}
	must(t, obj.Scan("null"))
	if v, _ := obj.Value(); v != nil {
		t.Errorf("null object = %v", v)
	}
	// HTML characters and unicode are stored unescaped.
	s := NewJSON(map[string]string{"h": "<b>é</b>"})
	sv, _ := s.Value()
	if sv != `{"h":"<b>é</b>"}` {
		t.Errorf("escaped: %v", sv)
	}
	var js JSON[string]
	must(t, js.Scan(`"quoted"`))
	if js.Get() != "quoted" {
		t.Errorf("string = %q", js.V)
	}
	must(t, js.Scan(js))
	must(t, json.Unmarshal([]byte(`"u"`), &js))
	if js.V != "u" {
		t.Errorf("unmarshal = %q", js.V)
	}
	var bad JSON[int]
	if err := bad.Scan([]string{"x"}); err == nil {
		t.Error("slice into int accepted")
	}
	if err := bad.Scan(func() {}); err == nil {
		t.Error("func accepted")
	}
	must(t, bad.Scan("  "))
	if _, err := NewJSON(make(chan int)).Value(); err == nil {
		t.Error("chan encoded")
	}
	if NewJSON(1).StrataEquivalent("1") || NewJSON(make(chan int)).StrataEquivalent(NewJSON(make(chan int))) {
		t.Error("bad equivalence")
	}
}

func TestJSONEquivalent(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{`{"a":1,"b":[1,2]}`, `{ "b": [1, 2], "a": 1 }`, true},
		{`{"a":1}`, `{"a":1.0}`, false},
		{`{"a":1}`, `{"a":1,"b":2}`, false},
		{`{"a":1}`, `{"c":1}`, false},
		{`[1,2]`, `[2,1]`, false},
		{`[1]`, `[1,2]`, false},
		{`[1]`, `{"a":1}`, false},
		{`null`, ``, true},
		{`"x"`, `"x"`, true},
		{`true`, `false`, false},
		{`{bad`, `{}`, false},
		{`{}`, `{bad`, false},
	}
	for _, c := range cases {
		if got := jsonEquivalent([]byte(c.a), []byte(c.b)); got != c.want {
			t.Errorf("%s vs %s = %v", c.a, c.b, got)
		}
	}
	if jsonValueEqual(1, 1) {
		t.Error("non-JSON values compared equal")
	}
}

// Source: DatabaseEloquentModelTest::testDecimalCast*, asDecimal.
func TestDecimal(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{"1.005", "1.01"},
		{"-1.005", "-1.01"},
		{"1e3", "1000.00"},
		{[]byte("0.1"), "0.10"},
		{int64(7), "7.00"},
		{3.14159, "3.14"},
		{float32(0.5), "0.50"},
		{decimal.NewFromInt(12), "12.00"},
	}
	for _, c := range cases {
		in, want := c.in, c.want
		var d Decimal[Scale2]
		must(t, d.Scan(in))
		if d.String() != want {
			t.Errorf("%v → %s, want %s", in, d.String(), want)
		}
	}
	for _, bad := range []any{"1e1001", "1e-1001", "abc", struct{}{}} {
		var d Decimal[Scale2]
		if err := d.Scan(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	var d Decimal[Scale0]
	must(t, d.Scan("2.5"))
	if d.String() != "3" {
		t.Errorf("scale 0 = %s", d.String())
	}
	for _, s := range []Scale{Scale0{}, Scale1{}, Scale2{}, Scale3{}, Scale4{}, Scale6{}, Scale8{}} {
		if s.Places() < 0 {
			t.Error(s)
		}
	}
	var n Decimal[Scale4]
	if n.String() != "" {
		t.Error("null string")
	}
	b, _ := json.Marshal(n)
	if string(b) != "null" {
		t.Errorf("null json = %s", b)
	}
	must(t, n.Scan(DecimalOf[Scale4](decimal.RequireFromString("1.23456"))))
	b, _ = json.Marshal(n)
	if string(b) != `"1.2346"` {
		t.Errorf("json = %s", b)
	}
	must(t, json.Unmarshal([]byte(`2.5`), &n))
	if n.String() != "2.5000" {
		t.Errorf("unmarshal = %s", n.String())
	}
	must(t, json.Unmarshal([]byte(`null`), &n))
	if n.Valid {
		t.Error("null unmarshal")
	}
}

func TestDateAndTimestamp(t *testing.T) {
	var d Date
	must(t, d.Scan(time.Date(2024, 1, 2, 15, 4, 5, 0, time.UTC)))
	b, _ := json.Marshal(d)
	if string(b) != `"2024-01-02T00:00:00.000000Z"` {
		t.Errorf("json = %s", b)
	}
	must(t, d.Scan("2024-03-04 10:00:00"))
	if d.Month() != 3 || d.Hour() != 0 {
		t.Errorf("date = %v", d)
	}
	must(t, d.Scan(DateOf(time.Date(2020, 1, 1, 5, 0, 0, 0, time.UTC))))
	must(t, json.Unmarshal([]byte(`"2021-06-07T08:09:10.000000Z"`), &d))
	if d.Year() != 2021 || d.Hour() != 0 {
		t.Errorf("unmarshal = %v", d)
	}
	must(t, json.Unmarshal([]byte(`"2021-06-07"`), &d))
	must(t, json.Unmarshal([]byte(`null`), &d))
	if !d.IsZero() {
		t.Error("null date")
	}
	b, _ = json.Marshal(d)
	if string(b) != "null" {
		t.Errorf("zero json = %s", b)
	}
	if err := json.Unmarshal([]byte(`1`), &d); err == nil {
		t.Error("number accepted")
	}
	if err := d.Scan(true); err == nil {
		t.Error("bool accepted")
	}

	var ts Timestamp
	for _, c := range []struct {
		in   any
		want int64
	}{
		{nil, 0}, {int64(5), 5}, {"42", 42}, {[]byte("7"), 7},
		{time.Unix(99, 0), 99}, {"1970-01-01 00:01:40", 100},
	} {
		in, want := c.in, c.want
		must(t, ts.Scan(in))
		if int64(ts) != want {
			t.Errorf("%v → %d", in, ts)
		}
	}
	if err := ts.Scan("nope"); err == nil {
		t.Error("bad timestamp")
	}
	if v, _ := Timestamp(3).Value(); v != int64(3) {
		t.Error(v)
	}
}

func TestURIAndStringable(t *testing.T) {
	var u URI
	must(t, u.Scan([]byte("https://golara.dev/docs")))
	if u.Path() != "docs" {
		t.Errorf("path = %q", u.Path())
	}
	must(t, u.Scan(uri.Of("http://a.test")))
	must(t, u.Scan(u))
	b, _ := json.Marshal(u)
	if string(b) != `"http://a.test"` {
		t.Errorf("json = %s", b)
	}
	must(t, u.Scan(nil))
	if v, _ := u.Value(); v != nil {
		t.Errorf("empty = %v", v)
	}
	b, _ = json.Marshal(u)
	must(t, json.Unmarshal([]byte(`"http://b.test"`), &u))
	if string(b) != "null" || u.Host() != "b.test" {
		t.Errorf("json %s host %s", b, u.Host())
	}
	must(t, json.Unmarshal([]byte(`null`), &u))
	if err := json.Unmarshal([]byte(`1`), &u); err == nil {
		t.Error("number accepted")
	}

	var s Stringable
	must(t, s.Scan(str.Of("a")))
	must(t, s.Scan(s))
	must(t, s.Scan(nil))
	if v, _ := s.Value(); v != "" {
		t.Errorf("null stringable = %v", v)
	}
	must(t, json.Unmarshal([]byte(`"snake case"`), &s))
	if s.Snake().String() != "snake_case" {
		t.Errorf("snake = %v", s.Snake())
	}
	b, _ = json.Marshal(s)
	if string(b) != `"snake case"` {
		t.Errorf("json = %s", b)
	}
	if err := json.Unmarshal([]byte(`1`), &s); err == nil {
		t.Error("number accepted")
	}
}

// Source: AsBinary / BinaryCodec (uuid and ulid formats).
func TestBinaryIDs(t *testing.T) {
	id := uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")
	var u BinaryUUID
	must(t, u.Scan(id[:]))
	if u.UUID != id {
		t.Errorf("from bytes = %v", u)
	}
	must(t, u.Scan(id.String()))
	must(t, u.Scan([]byte(id.String())))
	must(t, u.Scan(string(id[:])))
	must(t, u.Scan(id))
	must(t, u.Scan(u))
	v, _ := u.Value()
	if bv, ok := v.([]byte); !ok || len(bv) != 16 {
		t.Errorf("value = %v", v)
	}
	b, _ := json.Marshal(u)
	if string(b) != `"`+id.String()+`"` {
		t.Errorf("json = %s", b)
	}
	for _, blank := range []any{nil, "", []byte{}} {
		must(t, u.Scan(blank))
		if v, _ := u.Value(); v != nil {
			t.Errorf("blank = %v", v)
		}
	}
	b, _ = json.Marshal(u)
	if string(b) != "null" {
		t.Errorf("null json = %s", b)
	}
	must(t, json.Unmarshal([]byte(`"`+id.String()+`"`), &u))
	must(t, json.Unmarshal([]byte(`null`), &u))
	if err := json.Unmarshal([]byte(`1`), &u); err == nil {
		t.Error("number accepted")
	}
	if err := u.Scan(1); err == nil {
		t.Error("int accepted")
	}
	if err := u.Scan("not-a-uuid"); err == nil {
		t.Error("bad text accepted")
	}

	lid := ulid.MustParse("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	var l BinaryULID
	must(t, l.Scan(lid[:]))
	if l.ULID != lid {
		t.Errorf("from bytes = %v", l)
	}
	must(t, l.Scan(lid.String()))
	must(t, l.Scan(lid))
	must(t, l.Scan(l))
	v, _ = l.Value()
	if bv, ok := v.([]byte); !ok || len(bv) != 16 {
		t.Errorf("value = %v", v)
	}
	b, _ = json.Marshal(l)
	if string(b) != `"01ARZ3NDEKTSV4RRFFQ69G5FAV"` {
		t.Errorf("json = %s", b)
	}
	must(t, l.Scan(nil))
	must(t, l.Scan([]byte{}))
	if v, _ := l.Value(); v != nil {
		t.Errorf("zero = %v", v)
	}
	b, _ = json.Marshal(l)
	must(t, json.Unmarshal([]byte(`"01ARZ3NDEKTSV4RRFFQ69G5FAV"`), &l))
	must(t, json.Unmarshal([]byte(`null`), &l))
	if string(b) != "null" {
		t.Errorf("null json = %s", b)
	}
	if err := json.Unmarshal([]byte(`1`), &l); err == nil {
		t.Error("number accepted")
	}
	if err := l.Scan(1); err == nil {
		t.Error("int accepted")
	}
}

// Source: AsVector (pgvector text, MariaDB packed float32).
func TestVectors(t *testing.T) {
	var v Vector
	must(t, v.Scan("[1,2.5,-3]"))
	if len(v) != 3 || v[2] != -3 {
		t.Errorf("text = %v", v)
	}
	packed := make([]byte, 12)
	for i, f := range v {
		binary.LittleEndian.PutUint32(packed[4*i:], math.Float32bits(f))
	}
	var w Vector
	must(t, w.Scan(packed))
	if w[1] != 2.5 {
		t.Errorf("from packed = %v", w)
	}
	var mv MariaDBVector
	must(t, mv.Scan("[4]"))
	must(t, mv.Scan(packed))
	if mv[0] != 1 {
		t.Errorf("mariadb scan = %v", mv)
	}
	if sql := mv.Value(nil); sql != "vec_fromtext('[1,2.5,-3]')" {
		t.Errorf("mariadb sql = %s", sql)
	}
	if sql := MariaDBVector(nil).Value(nil); sql != "null" {
		t.Errorf("nil mariadb = %s", sql)
	}
	if !mv.StrataEquivalent(MariaDBVector{1, 2.5, -3}) || mv.StrataEquivalent(MariaDBVector{1, 2.5, 3}) ||
		mv.StrataEquivalent(MariaDBVector{1}) || mv.StrataEquivalent(Vector{1, 2.5, -3}) || !MariaDBVector(nil).StrataEquivalent(MariaDBVector(nil)) {
		t.Error("mariadb equivalence")
	}
	for _, in := range []any{Vector{1}, MariaDBVector{1}, []float32{1}, []float64{1}, nil} {
		must(t, v.Scan(in))
	}
	if x, _ := v.Value(); x != nil {
		t.Errorf("nil vector = %v", x)
	}
	// Packed bytes that happen to start with '[' still decode.
	must(t, v.Scan([]byte{'[', 0x41, 0x42, 0x43}))
	for _, bad := range []any{"[x", []byte{1, 2, 3}, 5} {
		if err := v.Scan(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	if x, _ := (Vector{1e10, 0.1}).Value(); x != "[1e+10,0.1]" {
		t.Errorf("value = %v", x)
	}
}

func TestEquivalentUsesCastComparer(t *testing.T) {
	a := NewJSON(map[string]any{"a": 1})
	if !equivalent(a, NewJSON(map[string]any{"a": 1})) {
		t.Error("same JSON not equivalent")
	}
	if equivalent(a, NewJSON(map[string]any{"a": 2})) {
		t.Error("different JSON equivalent")
	}
}

func col(r database.Record, c string) any {
	v, _ := r.Get(c)
	return v
}
