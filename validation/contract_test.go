package validation

import "testing"

func TestNormalizeRuleName(t *testing.T) {
	for in, want := range map[string]string{"RequiredIf": "required_if", "required_if": "required_if", "requiredIf": "required_if", " min ": "min", "Ipv4": "ipv4"} {
		if got := normalizeRuleName(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}
