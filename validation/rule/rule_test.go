package rule

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/validation"
)

// String forms ported from tests/Validation/Validation*RuleTest.php in the
// source framework.
func TestStrings(t *testing.T) {
	type status string
	const (
		draft     status = "draft"
		published status = "published"
		archived  status = "archived"
	)
	cases := []struct {
		got  interface{ String() string }
		want string
	}{
		// ValidationInRuleTest
		{In("Golara", "Framework", "PHP"), `in:"Golara","Framework","PHP"`},
		{In("Life, the Universe and Everything", `this is a "quote"`), `in:"Life, the Universe and Everything","this is a ""quote"""`},
		{In(1, 2, 3, 4), `in:"1","2","3","4"`},
		{In("a,b\nc,d"), "in:\"a,b\nc,d\""},
		{In(draft), `in:"draft"`},
		// ValidationNotInRuleTest
		{NotIn("Golara", "Framework"), `not_in:"Golara","Framework"`},
		{NotIn[any](1.5, true), `not_in:"1.5","1"`},
		// ValidationEnumRuleTest (Go: cases are listed)
		{Enum(draft, published, archived), `in:"draft","published","archived"`},
		{Enum(draft, published, archived).Only(draft, archived), `in:"draft","archived"`},
		{Enum(draft, published, archived).Except(draft), `in:"published","archived"`},
		// ValidationArrayRuleTest
		{Array(), "array"},
		{Array("key_1", "key_2", "key_3"), "array:key_1,key_2,key_3"},
		{Array("1", "2", "3"), "array:1,2,3"},
		{Array().Min(1), "array|min:1"},
		{Array().Max(5), "array|max:5"},
		{Array().Between(1, 5), "array|between:1,5"},
		{Array().Exactly(3), "array|size:3"},
		{Array().Min(1).Max(5), "array|min:1|max:5"},
		{Array().Min(1).Min(1), "array|min:1"},
		// ValidationDateRuleTest
		{Date(), "date"},
		{Date().Format("d/m/Y"), "date_format:d/m/Y"},
		{Date().Equals(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)), "date|date_equals:2024-01-01"},
		{Date().Format("d/m/Y").Equals(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)), "date_format:d/m/Y|date_equals:01/01/2024"},
		{Date().AfterToday(), "date|after:today"},
		{Date().TodayOrAfter(), "date|after_or_equal:today"},
		{Date().BeforeToday(), "date|before:today"},
		{Date().TodayOrBefore(), "date|before_or_equal:today"},
		{Date().Past(), "date|before:now"},
		{Date().NowOrPast(), "date|before_or_equal:now"},
		{Date().Future(), "date|after:now"},
		{Date().NowOrFuture(), "date|after_or_equal:now"},
		{Date().After(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)), "date|after:2024-01-01"},
		{Date().Between("2024-01-01", "2024-02-01"), "date|after:2024-01-01|before:2024-02-01"},
		{Date().BetweenOrEqual("2024-01-01", "end"), "date|after_or_equal:2024-01-01|before_or_equal:end"},
		{DateTime(), "date_format:Y-m-d H:i:s"},
		// ValidationNumericRuleTest
		{Numeric(), "numeric"},
		{Numeric(true), "numeric:strict"},
		{Numeric().Between(1, 10), "numeric|between:1,10"},
		{Numeric().Between(1.5, 10.5), "numeric|between:1.5,10.5"},
		{Numeric().Decimal(2, 4), "numeric|decimal:2,4"},
		{Numeric().Decimal(2), "numeric|decimal:2"},
		{Numeric().Different("some_field"), "numeric|different:some_field"},
		{Numeric().Digits(10), "numeric|integer|digits:10"},
		{Numeric().DigitsBetween(2, 10), "numeric|integer|digits_between:2,10"},
		{Numeric().GreaterThan("some_field"), "numeric|gt:some_field"},
		{Numeric().GreaterThanOrEqualTo("some_field"), "numeric|gte:some_field"},
		{Numeric().Integer(), "numeric|integer"},
		{Numeric().Integer(true), "numeric|integer:strict"},
		{Numeric().LessThan("f"), "numeric|lt:f"},
		{Numeric().LessThanOrEqualTo("f"), "numeric|lte:f"},
		{Numeric().Max(10).Min(1), "numeric|max:10|min:1"},
		{Numeric().MaxDigits(10).MinDigits(2), "numeric|max_digits:10|min_digits:2"},
		{Numeric().MultipleOf(5), "numeric|multiple_of:5"},
		{Numeric().Same("f"), "numeric|same:f"},
		{Numeric().Exactly(10), "numeric|integer|size:10"},
		{Numeric().Integer().Digits(3), "numeric|integer|digits:3"},
		// ValidationStringRuleTest
		{String(), "string"},
		{String().Min(3), "string|min:3"},
		{String().Max(255), "string|max:255"},
		{String().Between(3, 255), "string|between:3,255"},
		{String().Exactly(10), "string|size:10"},
		{String().Alpha(), "string|alpha"},
		{String().Alpha(true), "string|alpha:ascii"},
		{String().AlphaNumeric(), "string|alpha_num"},
		{String().AlphaNumeric(true), "string|alpha_num:ascii"},
		{String().AlphaDash(), "string|alpha_dash"},
		{String().AlphaDash(true), "string|alpha_dash:ascii"},
		{String().ASCII(), "string|ascii"},
		{String().Uppercase(), "string|uppercase"},
		{String().Lowercase(), "string|lowercase"},
		{String().StartsWith("a", "b"), "string|starts_with:a,b"},
		{String().EndsWith("a"), "string|ends_with:a"},
		{String().DoesntStartWith("a"), "string|doesnt_start_with:a"},
		{String().DoesntEndWith("a"), "string|doesnt_end_with:a"},
		// ValidationDimensionsRuleTest
		{Dimensions().MinWidth(100).MinHeight(100), "dimensions:min_width=100,min_height=100"},
		{Dimensions().Width(200).Height(100), "dimensions:width=200,height=100"},
		{Dimensions().MaxWidth(1000).MaxHeight(500).Ratio(1.5), "dimensions:max_width=1000,max_height=500,ratio=1.5"},
		{Dimensions().Ratio("2/3"), "dimensions:ratio=2/3"},
		{Dimensions().Height(50).Height(100), "dimensions:height=100"},
		{Dimensions().RatioBetween(0.5, 1.0/3), "dimensions:min_ratio=0.5,max_ratio=0.33333333333333"},
		{Dimensions(), "dimensions:"},
		{Dimensions().Width(-100).Height(-200), "dimensions:width=-100,height=-200"},
		// ValidationEmailRuleTest
		{Email(), "email"},
		{Email().RFCCompliant(false), "email:rfc"},
		{Email().Strict(), "email:strict"},
		{Email().ValidateMXRecord().PreventSpoofing(), "email:dns,spoof"},
		{Email().WithNativeValidation(false), "email:filter"},
		{Email().WithNativeValidation(true).WithNativeValidation(true), "email:filter_unicode"},
		// ValidationFileRuleTest / ValidationImageFileRuleTest
		{File(), "file"},
		{File().Types("png", "image/jpeg"), "file|mimetypes:image/jpeg|mimes:png"},
		{File().Extensions("PNG", "jpg"), "file|extensions:png,jpg"},
		{File().Size(1024), "file|size:1024"},
		{File().Size("1mb"), "file|size:1000"},
		{File().Between("1kb", "1.5gb"), "file|between:1,1500000"},
		{File().Between(5, 5), "file|size:5"},
		{File().Min("2tb"), "file|min:2000000000"},
		{File().Max(" 10 KB "), "file|max:10"},
		{File().Encoding("utf-8").Rules("required"), "file|encoding:utf-8|required"},
		{ImageFile(), "file|image"},
		{ImageFile(true), "file|image:allow_svg"},
		{ImageFile().Dimensions(Dimensions().MaxWidth(10)), "file|image|dimensions:max_width=10"},
		{ImageFile().Dimensions(Dimensions()), "file|image"},
		// Rule::url / Rule::uuid
		{URL(), "url"},
		{URL().Protocols("http", "https"), "url:http,https"},
		{UUID(), "uuid"},
		{UUID().Version(4), "uuid:4"},
		{UUID().Version("max"), "uuid:max"},
	}
	for i, c := range cases {
		if got := c.got.String(); got != c.want {
			t.Errorf("#%d: got %q, want %q", i, got, c.want)
		}
	}
}

func TestToKilobytesPanics(t *testing.T) {
	for _, bad := range []any{"10", "10xb", struct{}{}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("toKilobytes(%v) did not panic", bad)
				}
			}()
			toKilobytes(bad)
		}()
	}
}

func check(t *testing.T, rules validation.Rules, data map[string]any) bool {
	t.Helper()
	set, err := rules.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return set.Validate(context.Background(), data).Passes()
}

// The builders compile and validate through the engine.
func TestBuildersValidate(t *testing.T) {
	cases := []struct {
		rule any
		v    any
		want bool
	}{
		{In("a", "b,c"), "b,c", true},
		{In("a", "b"), "c", false},
		{NotIn("a"), "a", false},
		{Enum("x", "y").Except("y"), "y", false},
		{Array("a"), map[string]any{"a": 1.0}, true},
		{Array("a"), map[string]any{"b": 1.0}, false},
		{Date().BeforeToday(), "2000-01-01", true},
		{Date().AfterToday(), "2000-01-01", false},
		{Email().WithNativeValidation(false), "a@b.co", true},
		{Email().WithNativeValidation(false), "a@b", false},
		{Numeric().Integer().Between(1, 5), 3.0, true},
		{Numeric().Integer().Between(1, 5), 6.0, false},
		{String().Alpha(true).Max(3), "abc", true},
		{String().Alpha(true).Max(3), "abcd", false},
		{URL().Protocols("https"), "https://example.com", true},
		{URL().Protocols("https"), "http://example.com", false},
		{UUID().Version(4), "a0a2a2d2-0b87-4a18-83f2-2529882be2de", true},
		{File(), "not a file", false},
	}
	for i, c := range cases {
		if got := check(t, validation.Rules{"x": c.rule}, map[string]any{"x": c.v}); got != c.want {
			t.Errorf("#%d %v: passes = %v, want %v", i, c.rule, got, c.want)
		}
	}
}

func TestConditionalBuilders(t *testing.T) {
	calls := 0
	fn := func() bool { calls++; return calls%2 == 1 }
	set, err := validation.Rules{"x": RequiredIf(fn)}.Compile()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if set.Validate(ctx, map[string]any{}).Passes() {
		t.Error("RequiredIf(true) passed a missing field")
	}
	if !set.Validate(ctx, map[string]any{}).Passes() {
		t.Error("the condition is not evaluated per validation")
	}
	for _, c := range []struct {
		rules validation.Rules
		data  map[string]any
		want  bool
	}{
		{validation.Rules{"x": RequiredIf(true)}, map[string]any{}, false},
		{validation.Rules{"x": RequiredIf(false)}, map[string]any{}, true},
		{validation.Rules{"x": RequiredIf(nil)}, map[string]any{}, true},
		{validation.Rules{"x": RequiredIf(func(d map[string]any) bool { return d["y"] == "a" })}, map[string]any{"y": "a"}, false},
		{validation.Rules{"x": ProhibitedIf(true)}, map[string]any{"x": "v"}, false},
		{validation.Rules{"x": ProhibitedIf(false)}, map[string]any{"x": "v"}, true},
		{validation.Rules{"x": []any{ExcludeIf(true), "integer"}}, map[string]any{"x": "v"}, true},
		{validation.Rules{"x": []any{ExcludeIf(false), "integer"}}, map[string]any{"x": "v"}, false},
	} {
		if got := check(t, c.rules, c.data); got != c.want {
			t.Errorf("%v %v: passes = %v, want %v", c.rules, c.data, got, c.want)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("bad condition did not panic")
		}
	}()
	RequiredIf("yes")
}

// ValidationAnyOfRuleTest (samples).
func TestAnyOf(t *testing.T) {
	r := MustAnyOf("email", []string{"integer", "min:10"}, validation.Rules{"id": "required|integer"})
	for _, c := range []struct {
		v    any
		want bool
	}{
		{"a@b.co", true},
		{12.0, true},
		{5.0, false},
		{"nope", false},
		{map[string]any{"id": 3.0}, true},
		{map[string]any{"id": "x"}, false},
	} {
		if got := check(t, validation.Rules{"x": r}, map[string]any{"x": c.v}); got != c.want {
			t.Errorf("AnyOf %v: passes = %v, want %v", c.v, got, c.want)
		}
	}
	if _, err := AnyOf("no_such_rule"); err == nil {
		t.Error("AnyOf accepted an unknown rule")
	}
	defer func() {
		if recover() == nil {
			t.Error("MustAnyOf did not panic")
		}
	}()
	MustAnyOf("no_such_rule")
}
