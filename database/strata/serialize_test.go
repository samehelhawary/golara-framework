package strata

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// The serialization tests use hand-written Metas, as the generator writes
// them: users with posts and a profile; posts with an author.

type srRole string

type srUser struct {
	Model
	ID        int64
	Name      string
	Password  string
	Bio       *string
	Score     float64
	Admin     bool
	Born      Date
	LastLogin *time.Time
	Settings  JSON[map[string]any]
	Role      srRole
	CreatedAt time.Time
	Posts     []*srPost
	Profile   *srProfile
}

type srPost struct {
	Model
	ID     int64
	UserID int64
	Title  string
	Secret string
	Author *srUser
}

type srProfile struct {
	Model
	ID     int64
	UserID int64
	Bio    string
	Phone  string
}

func (m srUser) MarshalJSON() ([]byte, error) { return MarshalJSON(&m) }
func (m srPost) MarshalJSON() ([]byte, error) { return MarshalJSON(&m) }

var srUserRel = struct {
	Posts   *Relation[*srUser, *srPost]
	Profile *Relation[*srUser, *srProfile]
}{
	Posts:   &Relation[*srUser, *srPost]{Name: "posts", Kind: HasMany, Many: func(m *srUser) *[]*srPost { return &m.Posts }},
	Profile: &Relation[*srUser, *srProfile]{Name: "profileCard", Kind: HasOne, One: func(m *srUser) **srProfile { return &m.Profile }},
}

var srPostRel = struct {
	Author *Relation[*srPost, *srUser]
}{
	Author: &Relation[*srPost, *srUser]{Name: "author", Kind: BelongsTo, ForeignKey: "user_id", One: func(m *srPost) **srUser { return &m.Author }},
}

func init() {
	Register(&Meta[*srUser]{
		Name: "User", Table: "sr_users", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:     []string{"id", "name", "password", "bio", "score", "admin", "born", "last_login", "settings", "role", "created_at"},
		Hidden:      []string{"password"},
		DateFormats: map[string]string{"born": "2006-01-02"},
		Appends: []Append[*srUser]{
			{Name: "display_name", Value: func(m *srUser) any { return strings.ToUpper(m.Name) }},
			{Name: "is_admin", Value: func(m *srUser) any { return m.Admin }},
		},
		Relations: []Relationship[*srUser]{srUserRel.Posts, srUserRel.Profile},
		Ptr: func(m *srUser, i int) any {
			return []any{&m.ID, &m.Name, &m.Password, &m.Bio, &m.Score, &m.Admin, &m.Born, &m.LastLogin, &m.Settings, &m.Role, &m.CreatedAt}[i]
		},
		Value: func(m *srUser, i int) any {
			switch i {
			case 0:
				return m.ID
			case 1:
				return m.Name
			case 2:
				return m.Password
			case 3:
				return m.Bio
			case 4:
				return m.Score
			case 5:
				return m.Admin
			case 6:
				return m.Born
			case 7:
				return m.LastLogin
			case 8:
				return m.Settings
			case 9:
				return string(m.Role)
			}
			return m.CreatedAt
		},
		// The fast path covers the basic columns, as generated code does.
		AppendJSON: func(b []byte, m *srUser, i int, layout string) ([]byte, error) {
			switch i {
			case 0:
				return strconv.AppendInt(b, m.ID, 10), nil
			case 1:
				return AppendJSONString(b, m.Name), nil
			case 2:
				return AppendJSONString(b, m.Password), nil
			case 3:
				if m.Bio == nil {
					return append(b, "null"...), nil
				}
				return AppendJSONString(b, *m.Bio), nil
			case 4:
				return AppendJSONFloat(b, m.Score, 64)
			case 5:
				return strconv.AppendBool(b, m.Admin), nil
			case 7:
				if m.LastLogin == nil {
					return append(b, "null"...), nil
				}
				return AppendJSONTime(b, *m.LastLogin, layout), nil
			case 9:
				return AppendJSONString(b, string(m.Role)), nil
			case 10:
				return AppendJSONTime(b, m.CreatedAt, layout), nil
			}
			if i == 6 {
				return AppendJSONValue(b, m.Born, layout)
			}
			return AppendJSONValue(b, &m.Settings, layout)
		},
		State: func(m *srUser) *State { return m.StrataState() },
	})
	Register(&Meta[*srPost]{
		Name: "Post", Table: "sr_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:   []string{"id", "user_id", "title", "secret"},
		Hidden:    []string{"secret"},
		Relations: []Relationship[*srPost]{srPostRel.Author},
		Ptr:       func(m *srPost, i int) any { return []any{&m.ID, &m.UserID, &m.Title, &m.Secret}[i] },
		Value:     func(m *srPost, i int) any { return []any{m.ID, m.UserID, m.Title, m.Secret}[i] },
		AppendJSON: func(b []byte, m *srPost, i int, _ string) ([]byte, error) {
			switch i {
			case 0:
				return strconv.AppendInt(b, m.ID, 10), nil
			case 1:
				return strconv.AppendInt(b, m.UserID, 10), nil
			case 2:
				return AppendJSONString(b, m.Title), nil
			}
			return AppendJSONString(b, m.Secret), nil
		},
		State: func(m *srPost) *State { return m.StrataState() },
	})
	Register(&Meta[*srProfile]{
		Name: "Profile", Table: "sr_profiles", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id", "user_id", "bio", "phone"},
		Visible: []string{"bio"},
		Ptr:     func(m *srProfile, i int) any { return []any{&m.ID, &m.UserID, &m.Bio, &m.Phone}[i] },
		Value:   func(m *srProfile, i int) any { return []any{m.ID, m.UserID, m.Bio, m.Phone}[i] },
		State:   func(m *srProfile) *State { return m.StrataState() },
	})
}

func srTaylor() srUser {
	return srUser{
		ID: 1, Name: "taylor", Password: "secret", Score: 1.5, Admin: true,
		Born:      DateOf(time.Date(1990, 5, 6, 0, 0, 0, 0, time.UTC)),
		Settings:  NewJSON(map[string]any{"theme": "dark"}),
		Role:      "admin",
		CreatedAt: time.Date(2026, 12, 10, 8, 30, 0, 0, time.FixedZone("EET", 2*3600)),
	}
}

func srJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const srTaylorAttrs = `{"id":1,"name":"taylor","bio":null,"score":1.5,"admin":true,"born":"1990-05-06",` +
	`"last_login":null,"settings":{"theme":"dark"},"role":"admin","created_at":"2026-12-10T06:30:00.000000Z",` +
	`"display_name":"TAYLOR","is_admin":true`

// Source: DatabaseEloquentModelTest::testToArray, testHidden, appends and
// serializeDate (ISO-8601 in UTC with microseconds).
func TestMarshalAttributes(t *testing.T) {
	u := srTaylor()
	if got := srJSON(t, u); got != srTaylorAttrs+"}" {
		t.Errorf("json =\n%s\nwant\n%s}", got, srTaylorAttrs)
	}
	// Through a pointer and a slice, and MarshalJSONMany, the same.
	if got := srJSON(t, &u); got != srTaylorAttrs+"}" {
		t.Errorf("pointer json = %s", got)
	}
	us := []*srUser{&u, &u}
	b, err := MarshalJSONMany(us)
	must(t, err)
	if want := srJSON(t, us); string(b) != want || want != "["+srTaylorAttrs+"},"+srTaylorAttrs+"}]" {
		t.Errorf("slice = %s\nwant %s", b, want)
	}
	if b, err := MarshalJSONMany([]*srUser{}); err != nil || string(b) != "[]" {
		t.Errorf("empty slice = %s, %v", b, err)
	}
	bio := "hi <there>"
	login := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	u.Bio, u.LastLogin = &bio, &login
	got := srJSON(t, u)
	if !strings.Contains(got, `"bio":"hi \u003cthere\u003e"`) || !strings.Contains(got, `"last_login":"2026-01-02T03:04:05.123456Z"`) {
		t.Errorf("json = %s", got)
	}
	// MarshalJSON itself does not escape HTML; encoding/json does when it
	// embeds the output.
	direct, err := MarshalJSON(&u)
	must(t, err)
	if !bytes.Contains(direct, []byte(`"bio":"hi <there>"`)) {
		t.Errorf("direct = %s", direct)
	}
}

// Source: relationsToArray: loaded relations only, snake-cased keys, null
// for an empty one relation, [] for an empty many relation; each related
// model applies its own hidden and visible keys.
func TestMarshalRelations(t *testing.T) {
	u := srTaylor()
	attrs := srTaylorAttrs
	must(t, RelSet(srUserRel.Posts, &u))
	must(t, RelSet(srUserRel.Profile, &u))
	if got := srJSON(t, u); got != attrs+`,"posts":[],"profile_card":null}` {
		t.Errorf("empty relations = %s", got)
	}
	must(t, RelSet(srUserRel.Posts, &u, &srPost{ID: 7, UserID: 1, Title: "a", Secret: "x"}, &srPost{ID: 8, UserID: 1, Title: "b"}))
	must(t, RelSet(srUserRel.Profile, &u, &srProfile{ID: 3, UserID: 1, Bio: "dev", Phone: "555"}))
	want := attrs + `,"posts":[{"id":7,"user_id":1,"title":"a"},{"id":8,"user_id":1,"title":"b"}],"profile_card":{"bio":"dev"}}`
	if got := srJSON(t, u); got != want {
		t.Errorf("relations =\n%s\nwant\n%s", got, want)
	}
	RelUnset(srUserRel.Posts, &u)
	if got := srJSON(t, u); strings.Contains(got, "posts") {
		t.Errorf("unloaded relation serialized: %s", got)
	}
}

// Source: Model::toArray's withoutRecursion: a model met again below
// itself is written without its relations.
func TestMarshalRecursion(t *testing.T) {
	u := srTaylor()
	p := srPost{ID: 7, UserID: 1, Title: "a"}
	must(t, RelSet(srUserRel.Posts, &u, &p))
	must(t, RelSet(srPostRel.Author, u.Posts[0], &u))
	u.Posts[0].Author = &u // a loop: u → posts[0] → u
	b, err := MarshalJSON(&u)
	must(t, err)
	if strings.Count(string(b), `"posts"`) != 1 || !strings.HasSuffix(string(b), `"is_admin":true}}]}`) {
		t.Errorf("recursion = %s", b)
	}
	m, err := ToMap(&u)
	must(t, err)
	if b2, _ := json.Marshal(m); string(b2) != string(b) {
		t.Errorf("ToMap recursion = %s\nwant %s", b2, b)
	}
}

// Source: testDynamicHidden, testDynamicVisible, testMakeVisibleIf,
// testMakeHiddenIf, setAppends and append.
func TestSerializationOverrides(t *testing.T) {
	u := srTaylor()
	before := u
	must(t, MakeVisible(&u, "password"))
	must(t, MakeHidden(&u, "score", "admin", "is_admin"))
	got := srJSON(t, u)
	if !strings.Contains(got, `"password":"secret"`) || strings.Contains(got, `"score"`) || strings.Contains(got, `"is_admin"`) {
		t.Errorf("make visible/hidden = %s", got)
	}
	if srJSON(t, before) != srTaylorAttrs+"}" {
		t.Error("an earlier copy changed")
	}
	if h := Hidden(&u); strings.Join(h, ",") != "score,admin,is_admin" {
		t.Errorf("hidden = %v", h)
	}
	must(t, SetVisible(&u, "id", "name", "display_name"))
	if got := srJSON(t, u); got != `{"id":1,"name":"taylor","display_name":"TAYLOR"}` {
		t.Errorf("visible = %s", got)
	}
	must(t, MakeVisible(&u, "role"))
	if v := Visible(&u); strings.Join(v, ",") != "id,name,display_name,role" {
		t.Errorf("visible after make visible = %v", v)
	}
	must(t, MergeVisible(&u, "bio"))
	must(t, SetAppends(&u))
	if got := srJSON(t, u); got != `{"id":1,"name":"taylor","bio":null,"role":"admin"}` {
		t.Errorf("no appends = %s", got)
	}
	must(t, AddAppends(&u, "display_name"))
	if a := Appends(&u); strings.Join(a, ",") != "display_name" {
		t.Errorf("appends = %v", a)
	}
	if err := AddAppends(&u, "nope"); err == nil || !strings.Contains(err.Error(), `no append "nope"`) {
		t.Errorf("unknown append = %v", err)
	}
	if err := SetAppends(&u, "nope"); err == nil {
		t.Error("unknown append set")
	}
	must(t, SetVisible(&u))
	must(t, SetHidden(&u))
	must(t, MergeHidden(&u, "id"))
	must(t, MakeHiddenIf(false, &u, "name"))
	must(t, MakeHiddenIf(true, &u, "bio"))
	must(t, MakeVisibleIf(false, &u, "bio"))
	must(t, MakeVisibleIf(true, &u, "password"))
	got = srJSON(t, u)
	if strings.Contains(got, `"id"`) || strings.Contains(got, `"bio"`) || !strings.Contains(got, `"name"`) || !strings.Contains(got, `"password"`) {
		t.Errorf("merged = %s", got)
	}
	if strings.Join(Appends(&before), ",") != "display_name,is_admin" || strings.Join(Hidden(&before), ",") != "password" || len(Visible(&before)) != 0 {
		t.Error("defaults of an untouched model")
	}

	// Relations and the many helpers.
	us := []*srUser{ptrTo(srTaylor()), ptrTo(srTaylor())}
	must(t, RelSet(srUserRel.Profile, us[0], &srProfile{Bio: "dev"}))
	must(t, MakeHiddenMany(us, "profile_card", "settings"))
	must(t, MakeVisibleMany(us, "password"))
	must(t, AddAppendsMany(us, "is_admin"))
	for _, m := range us {
		if got := srJSON(t, m); strings.Contains(got, "profile_card") || strings.Contains(got, "settings") || !strings.Contains(got, "password") {
			t.Errorf("many = %s", got)
		}
	}
	must(t, SetVisibleMany(us, "id"))
	must(t, SetHiddenMany(us))
	if got := srJSON(t, us); got != `[{"id":1},{"id":1}]` {
		t.Errorf("many visible = %s", got)
	}

	var unregistered struct{ Model }
	for _, err := range []error{MakeHidden(&unregistered, "x"), MakeHiddenMany([]struct{ Model }{{}}, "x")} {
		if err == nil {
			t.Error("unregistered model")
		}
	}
	if Hidden(&unregistered) != nil || Visible(&unregistered) != nil || Appends(&unregistered) != nil {
		t.Error("lists of an unregistered model")
	}
	if _, err := MarshalJSON(&unregistered); err == nil {
		t.Error("marshal of an unregistered model")
	}
	if _, err := MarshalJSONMany([]struct{ Model }{}); err == nil {
		t.Error("marshal slice of an unregistered model")
	}
	if _, err := ToMap(&unregistered); err == nil {
		t.Error("ToMap of an unregistered model")
	}
	if _, err := ToMapMany([]struct{ Model }{}); err == nil {
		t.Error("ToMapMany of an unregistered model")
	}
}

// ToMap holds the same keys and order as MarshalJSON, so encoding it gives
// the same JSON.
func TestToMap(t *testing.T) {
	u := srTaylor()
	bio := "x"
	u.Bio = &bio
	must(t, RelSet(srUserRel.Posts, &u, &srPost{ID: 7, UserID: 1, Title: "a"}))
	must(t, RelSet(srUserRel.Profile, &u))
	m, err := ToMap(&u)
	must(t, err)
	b, _ := json.Marshal(m)
	if want := srJSON(t, u); string(b) != want {
		t.Errorf("ToMap json = %s\nwant %s", b, want)
	}
	if v, _ := m.Get("born"); v != "1990-05-06" {
		t.Errorf("born = %#v", v)
	}
	if v, _ := m.Get("bio"); v != "x" {
		t.Errorf("bio = %#v", v)
	}
	if v, ok := m.Get("profile_card"); !ok || v != nil {
		t.Errorf("empty one relation = %#v", v)
	}
	posts, _ := m.Get("posts")
	if ps, ok := posts.([]*omap.Map[string, any]); !ok || len(ps) != 1 {
		t.Errorf("posts = %#v", posts)
	}
	ms, err := ToMapMany([]*srUser{&u, ptrTo(srTaylor())})
	must(t, err)
	if len(ms) != 2 || ms[1].Has("posts") {
		t.Errorf("ToMapMany = %v", ms)
	}
}

func TestMapValue(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	s, i, n, f, bo := "s", int64(2), 3, 1.5, true
	var nilTime *time.Time
	var nilDate *Date
	d := DateOf(now)
	for _, c := range []struct {
		in, want any
		layout   string
	}{
		{now, "2026-12-10T08:00:00.000000Z", ""},
		{now, "2026", "2006"},
		{&now, "2026-12-10T08:00:00.000000Z", ""},
		{nilTime, nil, ""},
		{time.Time{}, nil, ""},
		{d, "2026-12-10", "2006-01-02"},
		{&d, "2026-12-10T00:00:00.000000Z", ""},
		{nilDate, nil, ""},
		{[]byte("txt"), "txt", ""},
		{[]byte(nil), nil, ""},
		{&s, "s", ""}, {&i, int64(2), ""}, {&n, 3, ""}, {&f, 1.5, ""}, {&bo, true, ""},
		{(*string)(nil), nil, ""}, {(*int64)(nil), nil, ""}, {(*int)(nil), nil, ""}, {(*float64)(nil), nil, ""}, {(*bool)(nil), nil, ""},
		{int8(1), int8(1), ""},
	} {
		if got := mapValue(c.in, c.layout); got != c.want {
			t.Errorf("mapValue(%#v) = %#v, want %#v", c.in, got, c.want)
		}
	}
	if b, ok := mapValue([]byte{0xff}, "").([]byte); !ok || b[0] != 0xff {
		t.Error("binary bytes")
	}
}

// The value encoder agrees with encoding/json for the types it writes
// itself.
func TestJSONValue(t *testing.T) {
	s, i, n, f, bo := "s", int64(2), 3, 1.5, true
	d := DateOf(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, c := range []struct {
		in   any
		want string
	}{
		{nil, "null"}, {"a\"b", `"a\"b"`}, {true, "true"},
		{int64(-1), "-1"}, {7, "7"}, {int32(3), "3"}, {int16(3), "3"}, {int8(3), "3"},
		{uint64(9), "9"}, {uint(9), "9"}, {uint32(9), "9"}, {uint16(9), "9"}, {uint8(9), "9"},
		{2.5, "2.5"}, {float32(0.1), "0.1"}, {1e21, "1e+21"}, {1e-7, "1e-7"}, {float32(1e-7), "1e-7"}, {0.0, "0"},
		{now, `"2026-01-02T03:04:05.000000Z"`}, {&now, `"2026-01-02T03:04:05.000000Z"`}, {(*time.Time)(nil), "null"},
		{d, `"2026-01-02T00:00:00.000000Z"`}, {&d, `"2026-01-02T00:00:00.000000Z"`}, {(*Date)(nil), "null"}, {Date{}, "null"},
		{[]byte("hi"), `"hi"`}, {[]byte{0xff, 0x00}, `"/wA="`}, {[]byte(nil), "null"},
		{&s, `"s"`}, {&i, "2"}, {&n, "3"}, {&f, "1.5"}, {&bo, "true"},
		{(*string)(nil), "null"}, {(*int64)(nil), "null"}, {(*int)(nil), "null"}, {(*float64)(nil), "null"}, {(*bool)(nil), "null"},
		{srDec(t), `"1.50"`},
		{map[string]int{"a": 1}, `{"a":1}`},
		{srRole("x"), `"x"`},
	} {
		var e jsonEnc
		if err := e.value(c.in, ""); err != nil || string(e.b) != c.want {
			t.Errorf("value(%#v) = %s, %v; want %s", c.in, e.b, err, c.want)
		}
	}
	for _, bad := range []any{math.NaN(), math.Inf(1), float32(math.Inf(-1)), func() {}} {
		var e jsonEnc
		if err := e.value(bad, ""); err == nil {
			t.Errorf("value(%T) has no error", bad)
		}
	}
	if _, err := AppendJSONFloat(nil, math.NaN(), 64); err == nil {
		t.Error("NaN float")
	}
	if b, err := AppendJSONValue([]byte("x"), int64(5), ""); err != nil || string(b) != "x5" {
		t.Errorf("AppendJSONValue = %s, %v", b, err)
	}
	// Floats are written as encoding/json writes them.
	for _, f := range []float64{0, 1, -1.25, 1e20, 1e21, 123456789.125, 1e-6, 1e-7, 5e-324, math.MaxFloat64} {
		b, _ := appendJSONFloat(nil, f, 64)
		want, _ := json.Marshal(f)
		if string(b) != string(want) {
			t.Errorf("float %v = %s, want %s", f, b, want)
		}
		b32, _ := appendJSONFloat(nil, float64(float32(f)), 32)
		want32, _ := json.Marshal(float32(f))
		if !math.IsInf(float64(float32(f)), 0) && string(b32) != string(want32) {
			t.Errorf("float32 %v = %s, want %s", f, b32, want32)
		}
	}
}

// Strings are escaped as encoding/json escapes them without HTML
// escaping.
func TestJSONString(t *testing.T) {
	for _, s := range []string{"", "plain", `q"b\s`, "\n\r\t\b\f\x00\x1f", "<a&b>", "é中🙂", "  ", "bad\xffutf8", "end\xe2\x82"} {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(s)
		want := strings.TrimSuffix(buf.String(), "\n")
		if got := string(AppendJSONString(nil, s)); got != want {
			t.Errorf("string %q = %s, want %s", s, got, want)
		}
	}
}

func TestAppendJSONTime(t *testing.T) {
	cairo := time.FixedZone("EET", 2*3600)
	tm := time.Date(2026, 12, 10, 10, 0, 0, 0, cairo)
	if got := string(AppendJSONTime(nil, tm, "")); got != `"2026-12-10T08:00:00.000000Z"` {
		t.Errorf("default = %s", got)
	}
	// A set layout keeps the time's own location, as the source's date
	// format casts.
	if got := string(AppendJSONTime(nil, tm, "2006-01-02 15:04")); got != `"2026-12-10 10:00"` {
		t.Errorf("layout = %s", got)
	}
	if got := string(AppendJSONTime(nil, time.Time{}, "")); got != "null" {
		t.Errorf("zero = %s", got)
	}
}

// Model-wide DateFormat and the error of a column that cannot encode.
func TestMarshalDateFormatAndErrors(t *testing.T) {
	type dfModel struct {
		Model
		ID int64
		At time.Time
		F  float64
	}
	Register(&Meta[*dfModel]{
		Name: "DF", Table: "dfs", PrimaryKey: "id", Columns: []string{"id", "at", "f"},
		DateFormat: "2006/01/02",
		Appends: []Append[*dfModel]{{Name: "when", Value: func(m *dfModel) any { return m.At }},
			{Name: "bad", Value: func(m *dfModel) any { return m.F }}},
		Ptr:   func(m *dfModel, i int) any { return []any{&m.ID, &m.At, &m.F}[i] },
		Value: func(m *dfModel, i int) any { return []any{m.ID, m.At, m.F}[i] },
		State: func(m *dfModel) *State { return m.StrataState() },
	})
	m := dfModel{ID: 1, At: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)}
	b, err := MarshalJSON(&m)
	must(t, err)
	if string(b) != `{"id":1,"at":"2026/03/04","f":0,"when":"2026/03/04","bad":0}` {
		t.Errorf("json = %s", b)
	}
	m.F = math.NaN()
	if _, err := MarshalJSON(&m); !errors.Is(err, ErrUnsupportedValue) || !strings.Contains(err.Error(), "DF.f") {
		t.Errorf("NaN column = %v", err)
	}
	if _, err := MarshalJSONMany([]*dfModel{&m}); err == nil {
		t.Error("NaN in slice")
	}
	must(t, SetHidden(&m, "f"))
	if _, err := MarshalJSON(&m); err == nil || !strings.Contains(err.Error(), "DF.bad") {
		t.Errorf("NaN append = %v", err)
	}
	// A failing related model fails its parent.
	u := srTaylor()
	u.Score = math.Inf(1)
	p := srPost{ID: 1}
	must(t, RelSet(srPostRel.Author, &p, &u))
	if _, err := MarshalJSON(&p); err == nil {
		t.Error("failing related model")
	}
	us := srTaylor()
	must(t, RelSet(srUserRel.Posts, &us, &srPost{ID: 1}))
	us.Posts[0].Author = &u
	relMarkLoaded(srPostRel.Author, us.Posts[0])
	if _, err := MarshalJSON(&us); err == nil {
		t.Error("failing nested model")
	}
}

// Aggregates the model has no field for and the through key are
// attributes, after the columns, in select order.
func TestMarshalAggregates(t *testing.T) {
	meta, _ := MetaOf[*srPost]()
	p := srPost{ID: 1, Title: "a"}
	must(t, meta.setAggregate(&p, "comments_count", int64(3)))
	must(t, meta.setAggregate(&p, "comments_max_votes", nil))
	must(t, meta.setAggregate(&p, "comments_count", int64(4)))
	p.StrataState().extra.throughKey = int64(9)
	want := `{"id":1,"user_id":0,"title":"a","comments_count":4,"comments_max_votes":null,"laravel_through_key":9}`
	if got := srJSON(t, p); got != want {
		t.Errorf("aggregates = %s", got)
	}
	m, err := ToMap(&p)
	must(t, err)
	if b, _ := json.Marshal(m); string(b) != want {
		t.Errorf("ToMap aggregates = %s", b)
	}
	must(t, MakeHidden(&p, "comments_count", "laravel_through_key"))
	if got := srJSON(t, p); strings.Contains(got, "comments_count") || strings.Contains(got, "through") {
		t.Errorf("hidden aggregates = %s", got)
	}
	// Keys set without an order are sorted after the ordered ones.
	x := &stateExtra{aggregates: map[string]any{"b": 1, "a": 2, "c": 3}, aggKeys: []string{"c"}}
	if k := aggregateKeys(x); strings.Join(k, ",") != "c,a,b" {
		t.Errorf("keys = %v", k)
	}
	if aggregateKeys(&stateExtra{}) != nil {
		t.Error("no aggregates")
	}
	if pivotAccessor(&stateExtra{}) != "pivot" {
		t.Error("default accessor")
	}
	if k := pivotKeyOrder(&stateExtra{pivot: map[string]any{"b": 1, "a": 2}}); strings.Join(k, ",") != "a,b" {
		t.Errorf("pivot keys = %v", k)
	}
}

// The Marshal1k benchmarks encode 1,000 users with two loaded posts
// each: through json.Marshal (the generated method), MarshalJSONMany, and
// encoding/json on equivalent plain structs, the baseline.
func BenchmarkMarshal1k(b *testing.B) {
	users, _ := marshalFixture()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := json.Marshal(users); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMarshal1kSlice(b *testing.B) {
	users, _ := marshalFixture()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := MarshalJSONMany(users); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMarshal1kEncodingJSON(b *testing.B) {
	_, plain := marshalFixture()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := json.Marshal(plain); err != nil {
			b.Fatal(err)
		}
	}
}

type plainPost struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Title  string `json:"title"`
}

type plainUser struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	Bio         *string        `json:"bio"`
	Score       float64        `json:"score"`
	Admin       bool           `json:"admin"`
	Born        string         `json:"born"`
	LastLogin   *time.Time     `json:"last_login"`
	Settings    map[string]any `json:"settings"`
	Role        string         `json:"role"`
	CreatedAt   time.Time      `json:"created_at"`
	DisplayName string         `json:"display_name"`
	IsAdmin     bool           `json:"is_admin"`
	Posts       []plainPost    `json:"posts"`
}

func marshalFixture() ([]*srUser, []plainUser) {
	users := make([]*srUser, 1000)
	plain := make([]plainUser, len(users))
	for i := range users {
		u := srTaylor()
		u.ID = int64(i + 1)
		_ = RelSet(srUserRel.Posts, &u, &srPost{ID: 1, UserID: u.ID, Title: "first post"}, &srPost{ID: 2, UserID: u.ID, Title: "second post"})
		users[i] = &u
		plain[i] = plainUser{ID: u.ID, Name: u.Name, Score: u.Score, Admin: u.Admin, Born: "1990-05-06", Settings: u.Settings.V,
			Role: string(u.Role), CreatedAt: u.CreatedAt, DisplayName: "TAYLOR", IsAdmin: true,
			Posts: []plainPost{{1, u.ID, "first post"}, {2, u.ID, "second post"}}}
	}
	return users, plain
}

func srDec(t *testing.T) Decimal[Scale2] {
	t.Helper()
	d, err := NewDecimal[Scale2]("1.5")
	must(t, err)
	return d
}

// Source: BelongsToMany's pivot in toArray: the pivot columns in select
// order, under the accessor, with the pivot timestamps as times.
func TestMarshalPivot(t *testing.T) {
	ctx, _, _ := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	must(t, pvUserRoles.Attach(ctx, users[0], []*pvRole{roles[0]}, map[string]any{"expires": "2027-01-01"}))
	got, err := Query[*pvUser](ctx).With(pvUserRoles).Where("id", users[0].ID).Get(ctx)
	must(t, err)
	const stamp = `"created_at":"2026-12-09T10:00:00.000000Z","updated_at":"2026-12-09T10:00:00.000000Z"`
	want := `{"id":1,"name":"taylor",` + stamp + `,"roles":[{"id":1,"name":"admin",` + stamp +
		`,"pivot":{"pv_user_id":1,"pv_role_id":1,"expires":"2027-01-01",` + stamp + `}}]}`
	b, err := MarshalJSON(got[0])
	must(t, err)
	if string(b) != want {
		t.Errorf("pivot =\n%s\nwant\n%s", b, want)
	}
	m, err := ToMap(got[0])
	must(t, err)
	if b2, _ := json.Marshal(m); string(b2) != want {
		t.Errorf("ToMap pivot = %s", b2)
	}
	role := got[0].Roles[0]
	must(t, MakeHidden(role, "pivot"))
	if b, _ := MarshalJSON(role); strings.Contains(string(b), "pivot") {
		t.Errorf("hidden pivot = %s", b)
	}
	// A failing pivot value fails the model.
	x := &stateExtra{pivot: map[string]any{"a": math.NaN()}}
	var e jsonEnc
	if err := e.pivot(x); err == nil {
		t.Error("NaN pivot value")
	}
	if pivotAccessor(&stateExtra{pivotInfo: &pivotKeys{accessor: "membership"}}) != "membership" {
		t.Error("accessor")
	}
	// Text timestamps that do not parse stay text.
	x = &stateExtra{pivot: map[string]any{"created_at": "soon"}, pivotInfo: &pivotKeys{timestamps: true, createdAt: "created_at"}}
	if pivotValue(x, "created_at") != "soon" {
		t.Error("unparsed pivot time")
	}
}

// Source: MorphTo's toArray: the target model, with its own Meta.
func TestMarshalMorphTo(t *testing.T) {
	ctx, _, _ := mpSetup(t)
	mpSeed(ctx, t)
	comments, err := Query[*mpComment](ctx).With(mpCommentable).OrderBy("id").Get(ctx)
	must(t, err)
	var withTarget, orphan *mpComment
	for i := range comments {
		if comments[i].Commentable != nil && withTarget == nil {
			withTarget = comments[i]
		}
		if comments[i].Commentable == nil {
			orphan = comments[i]
		}
	}
	if withTarget == nil || orphan == nil {
		t.Fatal("fixture lacks a commentable or an orphan comment")
	}
	b, err := MarshalJSON(withTarget)
	must(t, err)
	if !strings.Contains(string(b), `"commentable":{"id":`) {
		t.Errorf("morph = %s", b)
	}
	m, err := ToMap(withTarget)
	must(t, err)
	if b2, _ := json.Marshal(m); string(b2) != string(b) {
		t.Errorf("ToMap morph = %s\nwant %s", b2, b)
	}
	b, err = MarshalJSON(orphan)
	must(t, err)
	if !strings.Contains(string(b), `"commentable":null`) {
		t.Errorf("orphan = %s", b)
	}
	// A Morph without a model is null; an unknown type and a model of
	// the wrong type are errors.
	var e jsonEnc
	must(t, appendMorph(&e, &Morph{Type: "nope"}))
	if string(e.b) != "null" {
		t.Errorf("empty morph = %s", e.b)
	}
	if err := appendMorph(&e, &Morph{Type: "nope", Model: &mpUser{}}); err == nil {
		t.Error("unknown morph type")
	}
	saved := *withTarget.Commentable
	withTarget.Commentable.Model = &mpUser{}
	if _, err := MarshalJSON(withTarget); err == nil {
		t.Error("morph model of the wrong type")
	}
	if _, err := ToMap(withTarget); err == nil {
		t.Error("ToMap morph model of the wrong type")
	}
	withTarget.Commentable.Type = "nope"
	if _, err := ToMap(withTarget); err == nil {
		t.Error("ToMap unknown morph type")
	}
	withTarget.Commentable.Model = nil
	if m, err := ToMap(withTarget); err != nil || m.GetOr("commentable", 1) != nil {
		t.Errorf("ToMap empty morph = %v, %v", m, err)
	}
	*withTarget.Commentable = saved
}

// ToMap errors of related models and nil models.
func TestToMapErrors(t *testing.T) {
	u := srTaylor()
	u.Score = math.NaN()
	if m, err := modelMap[*srUser](&mapEnc{}, nil, nil); m != nil || err != nil {
		t.Error("nil model")
	}
	var e jsonEnc
	must(t, appendModel[*srUser](&e, nil, nil))
	if string(e.b) != "null" {
		t.Errorf("nil model json = %s", e.b)
	}
	// ToMap keeps the NaN (it is not encoding); MarshalJSON fails.
	p := srPost{ID: 1}
	must(t, RelSet(srPostRel.Author, &p, &u))
	if _, err := ToMap(&p); err != nil {
		t.Error(err)
	}
	// A failing nested many relation fails ToMap: an unknown morph type.
	c := mpComment{Commentable: &Morph{Type: "nope", Model: &mpUser{}}}
	must(t, mpCommentable.Resolve())
	relMarkLoaded(mpCommentable, &c)
	if _, err := ToMapMany([]*mpComment{&c}); err == nil {
		t.Error("ToMapMany nested error")
	}
	if _, err := ToMap(&c); err == nil {
		t.Error("ToMap nested error")
	}
}

// JSON cast payloads are written as encoding/json writes them.
func TestJSONGeneric(t *testing.T) {
	big := map[string]any{}
	for i := range 20 {
		big["k"+strconv.Itoa(i)] = i
	}
	for _, v := range []any{
		map[string]any{"b": 1.5, "a": []any{"x", true, nil, int64(3), json.Number("7"), map[string]any{}}, "c": map[string]any(nil)},
		[]any(nil), big, map[string]any{"t": time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "n": json.Number("")},
	} {
		var e jsonEnc
		must(t, e.generic(&v))
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		must(t, enc.Encode(v))
		want := strings.TrimSuffix(buf.String(), "\n")
		if v, ok := v.(map[string]any); ok {
			if _, n := v["n"]; n {
				want = strings.Replace(want, `"n":""`, `"n":0`, 1)
			}
		}
		if string(e.b) != want {
			t.Errorf("generic = %s\nwant %s", e.b, want)
		}
	}
	var e jsonEnc
	m := map[string]any{"x": []any{math.NaN()}}
	if err := e.generic(&m); err == nil {
		t.Error("NaN in a map")
	}
	l := []any{map[string]any{"x": math.Inf(1)}}
	if err := e.generic(&l); err == nil {
		t.Error("Inf in a list")
	}
	j := NewJSON([]any{1.5, "a"})
	if b, err := AppendJSONValue(nil, &j, ""); err != nil || string(b) != `[1.5,"a"]` {
		t.Errorf("JSON cast = %s, %v", b, err)
	}
}

// ptrTo returns a pointer to a copy of v.
func ptrTo[V any](v V) *V { return &v }
