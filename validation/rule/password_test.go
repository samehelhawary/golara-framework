package rule

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/validation"
)

// Ports ValidationPasswordRuleTest of the source framework.

func pwRules(t *testing.T, r *PasswordRule, value any, extra ...any) []string {
	t.Helper()
	data := map[string]any{}
	if value != nil {
		data["password"] = value
	}
	rules := append(slices.Clone(extra), r)
	res := validation.RuleList{{Attribute: "password", Rules: rules}}.MustCompile().Validate(context.Background(), data)
	var out []string
	for _, f := range res.FailuresFor("password") {
		out = append(out, f.Rule)
	}
	return out
}

func expectPw(t *testing.T, r *PasswordRule, values []any, want ...string) {
	t.Helper()
	for _, v := range values {
		if got := pwRules(t, r, v); !slices.Equal(got, want) {
			t.Errorf("%v: failures %v, want %v", v, got, want)
		}
	}
}

func TestPasswordString(t *testing.T) {
	expectPw(t, Password(), []any{[]any{1, 2, 3}, map[string]any{"foo": "bar"}}, "string", "min")
	expectPw(t, Password(), []any{1234567890, 12345678.9}, "string")
	expectPw(t, Password(), []any{"abcdefgh", "12345678"})
}

func TestPasswordMinMax(t *testing.T) {
	expectPw(t, Password().Min(8), []any{"a", "abcdefg"}, "min")
	expectPw(t, Password(8), []any{"abcdefgh", "abcdefghij"})
	expectPw(t, Password(0), []any{"a"}) // at least 1
	expectPw(t, Password(2).Max(4), []any{"abcde"}, "max")
	expectPw(t, Password(2).Max(4), []any{"abcd"})
}

func TestPasswordMixedCase(t *testing.T) {
	expectPw(t, Password().MixedCase(), []any{"nonpassing", "NONPASSING"}, "password.mixed")
	expectPw(t, Password().MixedCase(), []any{"Nn", "Mn", "âA", "Äa"}, "min")
	expectPw(t, Password().MixedCase(), []any{"PasSwOrd", "aBcdefgh", "ÀBCDEFGa", "ÄÄÄÄÄÄÄa"})
}

func TestPasswordLetters(t *testing.T) {
	expectPw(t, Password().Letters(), []any{"12345678", "!@#$%^&*"}, "password.letters")
	expectPw(t, Password().Letters(), []any{"abc12345", "ÀBC12345", "日本語12345"})
}

func TestPasswordNumbers(t *testing.T) {
	expectPw(t, Password().Numbers(), []any{"abcdefgh", "!@#$%^&*"}, "password.numbers")
	expectPw(t, Password().Numbers(), []any{"abc12345", "abcdefg٣"})
}

func TestPasswordSymbols(t *testing.T) {
	expectPw(t, Password().Symbols(), []any{"abcdefgh", "12345678"}, "password.symbols")
	expectPw(t, Password().Symbols(), []any{"abc!defg", "abc defg", "abc€defg", "abc«defg"})
}

func TestPasswordMultipleFailuresOrder(t *testing.T) {
	r := Password(10).MixedCase().Letters().Symbols().Numbers()
	expectPw(t, r, []any{"12345"}, "min", "password.mixed", "password.letters", "password.symbols")
	expectPw(t, r, []any{"abcdefghij"}, "password.mixed", "password.symbols", "password.numbers")
	// A non-string skips the character checks, as in the source.
	expectPw(t, r, []any{1234567890}, "string")
}

func TestPasswordPresence(t *testing.T) {
	// Not present and not required: passes.
	if got := pwRules(t, Password(), nil); got != nil {
		t.Errorf("missing: %v", got)
	}
	if got := pwRules(t, Password().Required(), nil); !slices.Equal(got, []string{"required"}) {
		t.Errorf("required missing: %v", got)
	}
	if got := pwRules(t, Password().Sometimes(), nil); got != nil {
		t.Errorf("sometimes missing: %v", got)
	}
	if got := pwRules(t, Password().Sometimes(), "a"); !slices.Equal(got, []string{"min"}) {
		t.Errorf("sometimes present: %v", got)
	}
	// Nullable: blank values pass.
	res := validation.Rules{"password": []any{"nullable", Password()}}.MustCompile().
		Validate(context.Background(), map[string]any{"password": nil})
	if res.Fails() {
		t.Errorf("nullable null: %v", res.Failures())
	}
	res = validation.Rules{"password": []any{"nullable", Password()}}.MustCompile().
		Validate(context.Background(), map[string]any{"password": " "})
	if res.Fails() {
		t.Errorf("nullable blank: %v", res.Failures())
	}
}

func TestPasswordCustomRules(t *testing.T) {
	r := Password().Rules("not_in:password1", noAdmin{})
	expectPw(t, r, []any{"password1"}, "not_in")
	if got := pwRules(t, r, "administrator"); len(got) != 1 {
		t.Errorf("custom rule: %v", got)
	}
	expectPw(t, r, []any{"correct horse"})
}

type noAdmin struct{}

func (noAdmin) Validate(v *validation.Value) error {
	if s, _ := v.Value.(string); strings.Contains(s, "admin") {
		return errAdmin
	}
	return nil
}

type pwError string

func (e pwError) Error() string { return string(e) }

const errAdmin = pwError("no admin")

type fixedVerifier struct {
	ok       bool
	gotValue string
	gotLimit int
	mu       sync.Mutex
}

func (f *fixedVerifier) Verify(_ context.Context, value string, threshold int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gotValue, f.gotLimit = value, threshold
	return f.ok
}

func TestPasswordUncompromised(t *testing.T) {
	v := &fixedVerifier{ok: false}
	prev := validation.SetUncompromisedVerifier(v)
	t.Cleanup(func() { validation.SetUncompromisedVerifier(prev) })

	expectPw(t, Password().Uncompromised(), []any{"password123"}, "password.uncompromised")
	expectPw(t, Password().Uncompromised(3), []any{"password123"}, "password.uncompromised")
	if v.gotValue != "password123" || v.gotLimit != 3 {
		t.Errorf("verifier got %q %d", v.gotValue, v.gotLimit)
	}
	// Length failures stop before the verifier, as in the source.
	v.gotValue = ""
	expectPw(t, Password().Uncompromised(), []any{"a"}, "min")
	if v.gotValue != "" {
		t.Error("verifier called after a failure")
	}
	v.ok = true
	expectPw(t, Password().Uncompromised(), []any{"correct horse"})
}

func TestPasswordDefaults(t *testing.T) {
	t.Cleanup(func() { PasswordDefaults(nil) })
	if got := PasswordDefault().AppliedRules()["min"]; got != 8 {
		t.Errorf("default min = %v", got)
	}
	PasswordDefaults(func() *PasswordRule { return Password(12).MixedCase() })
	d := PasswordDefault()
	if d.AppliedRules()["min"] != 12 || d.AppliedRules()["mixedCase"] != true {
		t.Errorf("applied = %v", d.AppliedRules())
	}
	// Each call is a fresh rule.
	if PasswordDefault() == d {
		t.Error("defaults callback not called again")
	}
	PasswordDefaults(func() *PasswordRule { return nil })
	if PasswordDefault().AppliedRules()["min"] != 8 {
		t.Error("nil from callback should give Password(8)")
	}
	PasswordDefaults(nil)
	if PasswordDefault().AppliedRules()["min"] != 8 {
		t.Error("reset failed")
	}
}

func TestPasswordAppliedRulesAndNames(t *testing.T) {
	r := Password(9).Max(20).Letters().Numbers().Symbols().MixedCase().Uncompromised(2).Rules("alpha_dash")
	got := r.AppliedRules()
	want := map[string]any{"min": 9, "max": 20, "letters": true, "numbers": true, "symbols": true,
		"mixedCase": true, "uncompromised": true, "compromisedThreshold": 2}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if !r.Implicit() || r.RuleName() != "password" {
		t.Error("Implicit/RuleName")
	}
}

func TestPasswordMessages(t *testing.T) {
	r := Password(8).MixedCase().Numbers()
	res := validation.Rules{"password": []any{r}}.MustCompile().
		Validate(context.Background(), map[string]any{"password": "abc"})
	got := res.Messages()["password"]
	want := []string{
		"The password field must be at least 8 characters.",
		"The password field must contain at least one uppercase and one lowercase letter.",
		"The password field must contain at least one number.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("messages = %q", got)
	}
}

func TestPasswordConcurrent(t *testing.T) {
	r := Password().Letters()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				res := validation.Rules{"p": []any{r}}.MustCompile().
					Validate(context.Background(), map[string]any{"p": "12345678"})
				if len(res.FailuresFor("p")) != 1 {
					t.Error("concurrent failure count")
				}
			}
		})
	}
	wg.Wait()
}

func TestBlank(t *testing.T) {
	for v, want := range map[any]bool{nil: true, "": true, " \t\n": true, "a": false, 0: false} {
		if blank(v) != want {
			t.Errorf("blank(%v) != %v", v, want)
		}
	}
	if !blank([]any{}) || !blank(map[string]any{}) || blank([]any{1}) {
		t.Error("blank containers")
	}
}
