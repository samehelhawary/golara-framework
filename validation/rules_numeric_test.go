package validation

import (
	"math"
	"testing"
)

// Cases ported from tests/Validation/ValidationValidatorTest.php in the
// source framework; each block names the test it comes from.

func TestNumericRules(t *testing.T) {
	runCases(t, []ruleCase{
		// testValidateNumeric
		{"numeric", X("asdad"), false},
		{"numeric", X("1.23"), true},
		{"numeric", X("-1"), true},
		{"numeric", X("1"), true},
		{"numeric", X(1.5), true},
		{"numeric", X(" 1"), true},
		{"numeric", X("1 "), true},
		{"numeric", X("1e3"), true},
		{"numeric", X("0x1A"), false},
		{"numeric", X(true), false},
		{"numeric", X([]any{1}), false},
		{"numeric:strict", X("1"), false},
		{"numeric:strict", X(1.0), true},
		{"numeric:strict", X(7), true},
		// testValidateInteger
		{"integer", X("asdad"), false},
		{"integer", X("1.23"), false},
		{"integer", X("-1"), true},
		{"integer", X("1"), true},
		{"integer", X(" 1"), true},
		{"integer", X("01"), false},
		{"integer", X("+1"), true},
		{"integer", X(1.0), true},
		{"integer", X(1.5), false},
		{"integer", X("99999999999999999999"), false},
		{"integer", X(int64(5)), true},
		{"integer", X(true), true},
		{"integer", X([]any{}), false}, // only empty strings skip validation
		{"integer:strict", X("1"), false},
		{"integer:strict", X(3), true},
		// testValidateDecimal
		{"decimal:2", X("1.23"), true},
		{"decimal:2", X("1.2"), false},
		{"decimal:2,3", X("1.23"), true},
		{"decimal:2,3", X("1.2"), false},
		{"decimal:0,1", X("1"), true},
		{"decimal:2,3", X("1.2345"), false},
		{"decimal:2", X("-1.23"), true},
		{"decimal:2", X(".23"), true},
		{"decimal:2", X("1.23a"), false},
		{"decimal:2", X(1.25), true},
		{"decimal:0", X("1."), true},
		// testValidateDigits
		{"digits:5", X("12345"), true},
		{"digits:200", X("123"), false},
		{"digits:3", X("+2.37"), false},
		{"digits:3", X("2e7"), false},
		{"digits:3", X(123.0), true},
		{"digits_between:1,6", X("12345"), true},
		{"digits_between:1,10", X("bar"), false},
		{"digits_between:1,10", X("+12.3"), false},
		{"digits_between:1,4", X("12345"), false},
		{"digits_between:2,4", X("12.345"), false},
		{"min_digits:3", X("1"), false},
		{"min_digits:3", X("123"), true},
		{"min_digits:3", X("1a"), false},
		{"max_digits:3", X("1234"), false},
		{"max_digits:3", X("12"), true},
		// testValidateMultipleOf
		{"multiple_of:5", X("10"), true},
		{"multiple_of:5", X("11"), false},
		{"multiple_of:2.5", X("7.5"), true},
		{"multiple_of:0.1", X("0.3"), true},
		{"multiple_of:-3", X("9"), true},
		{"multiple_of:0", X("0"), false},
		{"multiple_of:0", X("5"), false},
		{"multiple_of:3", X("0"), true},
		{"multiple_of:3", X("foo"), false},
		{"multiple_of:foo", X("3"), false},
		{"multiple_of:1e1000", X("3"), false},
		// testValidateBoolean
		{"boolean", X("no"), false},
		{"boolean", X("yes"), false},
		{"boolean", X("false"), false},
		{"boolean", X(false), true},
		{"boolean", X(true), true},
		{"boolean", X("1"), true},
		{"boolean", X(1.0), true},
		{"boolean", X("0"), true},
		{"boolean", X(0), true},
		{"boolean", X(2), false},
		{"boolean:strict", X("1"), false},
		{"boolean:strict", X(true), true},
	})
}

func TestSizeRules(t *testing.T) {
	runCases(t, []ruleCase{
		// testValidateSize
		{"size:3", X("asdad"), false},
		{"size:3", X("anc"), true},
		{"size:3", X("ñçé"), true},
		{"numeric|size:3", X("123"), false},
		{"numeric|size:3", X("3"), true},
		{"integer|size:3", X(3.0), true},
		{"size:3", X([]any{1, 2, 3}), true},
		{"size:4", X([]any{1, 2, 3}), false},
		{"size:3", X(map[string]any{"a": 1, "b": 2, "c": 3}), true},
		{"size:3", X(3.0), false}, // a number without numeric is sized as a string ("3")
		{"size:1", X(3.0), true},
		{"size:foo", X("abc"), false},
		// testValidateBetween
		{"between:3,4", X("asdad"), false},
		{"between:3,5", X("anc"), true},
		{"between:3,5", X("ancf"), true},
		{"between:3,5", X("ancfs"), true},
		{"numeric|between:0,100", X("101"), false},
		{"numeric|between:0,100", X("100"), true},
		{"between:1,5", X([]any{1, 2, 3}), true},
		{"between:1,2", X([]any{1, 2, 3}), false},
		// testValidateMin / testValidateMax
		{"min:3", X("2"), false},
		{"min:3", X("aslksd"), true},
		{"numeric|min:3", X("2"), false},
		{"numeric|min:3", X("5"), true},
		{"numeric|min:0.1", X("0.15"), true},
		{"min:3", X([]any{1, 2, 3, 4}), true},
		{"min:3", X([]any{1, 2}), false},
		{"max:3", X("aslksd"), false},
		{"max:3", X("anc"), true},
		{"numeric|max:3", X("211"), false},
		{"numeric|max:3", X("22"), false},
		{"numeric|max:3", X("2.001"), true},
		{"numeric|max:3", X(3.0), true},
		{"max:2", X([]any{1, 2, 3}), false},
		{"max:3", X([]any{1, 2, 3}), true},
		// big numbers stay exact
		{"numeric|max:9007199254740993", X("9007199254740994"), false},
		{"numeric|max:9007199254740993", X("9007199254740993"), true},
	})
}

// testValidateGtPlaceHolderIsReplacedProperly and testValidateGt/Gte/Lt/Lte
func TestCompareRules(t *testing.T) {
	d := func(x, y any) map[string]any { return map[string]any{"x": x, "y": y} }
	runCases(t, []ruleCase{
		{"gt:y", d([]any{1, 2, 3}, []any{1, 2}), true},
		{"gt:y", d([]any{1, 2}, []any{1, 2, 3}), false},
		{"gt:y", d([]any{1, 2, 3}, "3"), false}, // types differ
		{"numeric|gt:y", d("5", "3"), true},
		{"numeric|gt:y", d("3", "3"), false},
		{"numeric|gt:y", d(5.0, "foo"), false},
		{"gt:y", d("aslksd", "asd"), true},
		{"gt:y", d("as", "asd"), false},
		{"gt:3", d("5", nil), true},
		{"gt:10", d("5", nil), false},
		{"gt:y", d(10.0, 5.0), true},
		{"gt:4", X("aslksd"), false}, // numeric parameter against a non-numeric value
		{"gte:y", d([]any{1, 2, 3}, []any{1, 2, 3}), true},
		{"numeric|gte:y", d("3", "3"), true},
		{"gte:y", d("asd", "abc"), true},
		{"gte:3", X(3.0), true},
		{"lt:y", d([]any{1, 2}, []any{1, 2, 3}), true},
		{"numeric|lt:y", d("2", "3"), true},
		{"numeric|lt:y", d("3", "3"), false},
		{"lt:y", d("ab", "abc"), true},
		{"lt:10", X(5.0), true},
		{"lte:y", d([]any{1, 2, 3}, []any{1, 2, 3}), true},
		{"numeric|lte:y", d("4", "3"), false},
		{"lte:y", d("abc", "abc"), true},
		{"lte:2", X(3.0), false},
		{"gt:y", d("a", []any{1}), false},
	})
}

func TestNumberHelpers(t *testing.T) {
	if _, ok := parseNumber("1e2000"); ok {
		t.Error("huge exponent accepted")
	}
	for in, want := range map[any]string{
		1.0: "1", 1.5: "1.5", 1e15: "1.0E+15", 1e20: "1.0E+20", 1e-7: "1.0E-7", 123456789012345.0: "1.2345678901234E+14", 0.0001: "0.0001", 1e-5: "1.0E-5",
		math.Inf(1): "INF", math.NaN(): "NAN", true: "1", false: "", nil: "", int8(3): "3", uint(4): "4",
	} {
		if got := phpString(in); got != want {
			t.Errorf("phpString(%v) = %q, want %q", in, got, want)
		}
	}
	eq := []struct {
		a, b any
		want bool
	}{
		{"1", 1.0, true}, {"1e0", "1", true}, {"abc", 0.0, false}, {nil, false, true}, {nil, "", true},
		{"", 0.0, false}, {true, "a", true}, {[]any{1}, []any{1.0}, true}, {[]any{1}, []any{2}, false},
		{map[string]any{"a": 1}, map[string]any{"a": "1"}, true}, {"a", "a", true}, {nil, []any{}, true},
	}
	for _, c := range eq {
		if got := looseEqual(c.a, c.b); got != c.want {
			t.Errorf("looseEqual(%#v, %#v) = %v", c.a, c.b, got)
		}
	}
	if !strictEqual([]any{1.0, "a"}, []any{1.0, "a"}) || strictEqual("1", 1.0) || !strictEqual(nil, nil) {
		t.Error("strictEqual")
	}
}

func TestPHPValueHelpers(t *testing.T) {
	f := upload(t, "a.txt", []byte("x"))
	for v, want := range map[any]string{
		nil: "NULL", true: "boolean", "s": "string", 1.0: "integer", 1.5: "double",
		int32(2): "integer", f: "object", struct{}{}: "object",
	} {
		if got := phpType(v); got != want {
			t.Errorf("phpType(%T) = %q, want %q", v, got, want)
		}
	}
	if phpType([]string{"a"}) != "array" || phpType(map[string]any{}) != "array" {
		t.Error("phpType array")
	}
	ss := []string{"b", "a"}
	if arrayLen(ss) != 2 || arrayLen("x") != 0 || len(arrayValues(ss)) != 2 || arrayValues("x") != nil {
		t.Error("[]string helpers")
	}
	if k := arrayKeys(ss); len(k) != 2 || k[1] != "1" || arrayKeys(1) != nil {
		t.Errorf("arrayKeys = %v", k)
	}
	if k := arrayKeys(map[string]any{"b": 1, "10": 1, "2": 1, "a": 1}); k[0] != "2" || k[1] != "10" {
		t.Errorf("numeric keys first: %v", k)
	}
	for v, want := range map[any]bool{
		nil: false, "": false, "0": false, "a": true, 0.0: false, 2.0: true, int8(0): false,
		uint(3): true, float32(0): false, struct{}{}: true,
	} {
		if truthy(v) != want {
			t.Errorf("truthy(%#v) != %v", v, want)
		}
	}
	if truthy([]any{}) || !truthy([]any{1}) {
		t.Error("truthy array")
	}
	for _, v := range []any{int(1), int8(1), int16(1), int32(1), int64(1), uint(1), uint8(1), uint16(1), uint32(1), uint64(1), float32(1), 1.0} {
		n, ok := goNum(v)
		if !ok || n.float() != 1 {
			t.Errorf("goNum(%T)", v)
		}
		if phpString(v) != "1" {
			t.Errorf("phpString(%T) = %q", v, phpString(v))
		}
	}
	if n, _ := goNum(uint64(math.MaxUint64)); n.isInt {
		t.Error("huge uint as int")
	}
	if _, ok := goNum("1"); ok {
		t.Error("goNum(string)")
	}
	if !looseEqual(int64(5), "5") || !looseEqual(2.0, int8(2)) || looseEqual(int64(5), "5.1") || !looseEqual("1e1", 10.0) {
		t.Error("number/string loose equality")
	}
	if numbersEqual("1", "x") || !numbersEqual("1.0", "1") || !numbersEqual("99999999999999999999", "1e20") || numbersEqual("99999999999999999999", "099999999999999999999") || numbersEqual("1", "99999999999999999999") {
		t.Error("numbersEqual")
	}
	for _, c := range []struct {
		a, b bool
		op   string
		want bool
	}{{true, false, ">", true}, {false, true, "<", true}, {true, true, "<=", true}, {false, true, ">=", false}, {true, true, "=", true}} {
		if compareBools(c.a, c.b, c.op) != c.want {
			t.Errorf("compareBools(%v %s %v)", c.a, c.op, c.b)
		}
	}
}
