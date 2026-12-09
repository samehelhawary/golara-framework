package rule

import (
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/validation"
)

// PasswordRule is the password rule, the source framework's
// Rules\Password: a string of a minimum length with optional letter, case,
// number and symbol requirements, and an optional check against known data
// leaks. Each unmet requirement is its own failure (validation.password.*
// messages). A PasswordRule is safe for concurrent use once built.
type PasswordRule struct {
	min, max            int
	required, sometimes bool
	mixedCase, letters  bool
	numbers, symbols    bool
	uncompromised       bool
	threshold           int
	custom              []any

	sets sync.Map // attribute -> *validation.Set
}

// Password returns a password rule requiring at least min characters (8
// when omitted; at least 1), the source framework's Password::min.
func Password(minLength ...int) *PasswordRule {
	n := 8
	if len(minLength) > 0 {
		n = max(minLength[0], 1)
	}
	return &PasswordRule{min: n}
}

var passwordDefault atomic.Pointer[func() *PasswordRule]

// PasswordDefaults sets the rule PasswordDefault returns, the source
// framework's Password::defaults(fn). fn is called each time, so it may
// depend on the environment. nil restores Password(8). It is package
// state, set at boot.
func PasswordDefaults(fn func() *PasswordRule) {
	if fn == nil {
		passwordDefault.Store(nil)
		return
	}
	passwordDefault.Store(&fn)
}

// PasswordDefault returns the default password rule, the source framework's
// Password::defaults() / Password::default().
func PasswordDefault() *PasswordRule {
	if fn := passwordDefault.Load(); fn != nil {
		if r := (*fn)(); r != nil {
			return r
		}
	}
	return Password(8)
}

// Min sets the minimum length.
func (r *PasswordRule) Min(n int) *PasswordRule { r.min = max(n, 1); return r }

// Max sets the maximum length.
func (r *PasswordRule) Max(n int) *PasswordRule { r.max = n; return r }

// Required makes the password required (Password::required()).
func (r *PasswordRule) Required() *PasswordRule { r.required = true; return r }

// Sometimes validates the password only when present (Password::sometimes()).
func (r *PasswordRule) Sometimes() *PasswordRule { r.sometimes = true; return r }

// MixedCase requires an uppercase and a lowercase letter.
func (r *PasswordRule) MixedCase() *PasswordRule { r.mixedCase = true; return r }

// Letters requires a letter.
func (r *PasswordRule) Letters() *PasswordRule { r.letters = true; return r }

// Numbers requires a number.
func (r *PasswordRule) Numbers() *PasswordRule { r.numbers = true; return r }

// Symbols requires a symbol (punctuation, symbol or separator).
func (r *PasswordRule) Symbols() *PasswordRule { r.symbols = true; return r }

// Uncompromised requires that the password appeared in at most threshold
// known data leaks (0 when omitted), checked with
// validation.DefaultUncompromisedVerifier.
func (r *PasswordRule) Uncompromised(threshold ...int) *PasswordRule {
	r.uncompromised = true
	if len(threshold) > 0 {
		r.threshold = threshold[0]
	}
	return r
}

// Rules adds more rules (strings or rule objects) checked with the length
// rules, the source framework's rules().
func (r *PasswordRule) Rules(more ...any) *PasswordRule {
	r.custom = append(r.custom, more...)
	return r
}

// Implicit makes the rule run for missing values, so Required works.
func (r *PasswordRule) Implicit() bool { return true }

// RuleName names failures of the rule object itself.
func (r *PasswordRule) RuleName() string { return "password" }

// AppliedRules returns the configuration, the source framework's
// appliedRules().
func (r *PasswordRule) AppliedRules() map[string]any {
	return map[string]any{
		"min": r.min, "max": r.max, "mixedCase": r.mixedCase, "letters": r.letters,
		"numbers": r.numbers, "symbols": r.symbols, "uncompromised": r.uncompromised,
		"compromisedThreshold": r.threshold, "customRules": r.custom,
	}
}

var (
	reMixed   = regexp.MustCompile(`(\p{Ll}+.*\p{Lu})|(\p{Lu}+.*\p{Ll})`)
	reLetter  = regexp.MustCompile(`\pL`)
	reSymbol  = regexp.MustCompile(`\p{Z}|\p{S}|\p{P}`)
	reNumbers = regexp.MustCompile(`\pN`)
)

// Validate implements validation.Rule. Failures are returned as
// validation.Failures: the length rules' own failures, then
// password.mixed, password.letters, password.symbols and password.numbers,
// or password.uncompromised.
func (r *PasswordRule) Validate(v *validation.Value) error {
	if !r.required && !r.sometimes && !v.Present {
		return nil
	}
	if !r.required && blank(v.Value) && v.HasRule("nullable") {
		return nil
	}
	res := r.set(v.Attribute).Validate(v.Context(), v.Data(), validation.After(func(res *validation.Result) {
		s, ok := v.Value.(string)
		if !ok {
			return
		}
		if r.mixedCase && !reMixed.MatchString(s) {
			res.AddFailure(v.Attribute, "password.mixed")
		}
		if r.letters && !reLetter.MatchString(s) {
			res.AddFailure(v.Attribute, "password.letters")
		}
		if r.symbols && !reSymbol.MatchString(s) {
			res.AddFailure(v.Attribute, "password.symbols")
		}
		if r.numbers && !reNumbers.MatchString(s) {
			res.AddFailure(v.Attribute, "password.numbers")
		}
	}))
	if res.Fails() {
		return validation.Failures(res.FailuresFor(v.Attribute))
	}
	if r.uncompromised {
		s, _ := v.Value.(string)
		if !validation.DefaultUncompromisedVerifier().Verify(v.Context(), s, r.threshold) {
			return validation.Failures{{Rule: "password.uncompromised"}}
		}
	}
	return nil
}

// set compiles the length rules for an attribute once.
func (r *PasswordRule) set(attr string) *validation.Set {
	if s, ok := r.sets.Load(attr); ok {
		return s.(*validation.Set)
	}
	items := make([]any, 0, 5+len(r.custom))
	if r.required {
		items = append(items, "required")
	}
	if r.sometimes {
		items = append(items, "sometimes")
	}
	items = append(items, "string", "min:"+strconv.Itoa(r.min))
	if r.max > 0 {
		items = append(items, "max:"+strconv.Itoa(r.max))
	}
	items = append(items, r.custom...)
	s := validation.RuleList{{Attribute: attr, Rules: items}}.MustCompile()
	actual, _ := r.sets.LoadOrStore(attr, s)
	return actual.(*validation.Set)
}

// blank reports whether v is null, an empty or whitespace string, or an
// empty list or map, as the source framework's blank() does.
func blank(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		for _, c := range t {
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\v' && c != '\f' {
				return false
			}
		}
		return true
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}
