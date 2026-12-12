package translation

import (
	"context"
	"sync/atomic"
)

var defaultTranslator atomic.Pointer[Translator]

// SetDefault sets the translator used by the package-level functions. The
// application sets it at boot; tests that change it must not run in
// parallel.
// It returns the previous default, so a test can put it back.
func SetDefault(t *Translator) *Translator { return defaultTranslator.Swap(t) }

// Default returns the default translator, or nil.
func Default() *Translator { return defaultTranslator.Load() }

// T translates key with the default translator, the source framework's
// __() helper. Without a default translator it returns the key with its
// replacements.
func T(ctx context.Context, key string, args ...Args) string {
	var a Args
	if len(args) > 0 {
		a = args[0]
	}
	t := Default()
	if t == nil {
		return (&Translator{}).makeReplacements(key, a)
	}
	return t.Get(ctx, key, a)
}

// Choice translates key with the default translator and picks the plural
// form for number, the source framework's trans_choice() helper.
func Choice(ctx context.Context, key string, number any, args ...Args) string {
	var a Args
	if len(args) > 0 {
		a = args[0]
	}
	t := Default()
	if t == nil {
		count, n := countOf(number)
		if _, ok := a["count"]; !ok {
			b := Args{"count": count}
			for k, v := range a {
				b[k] = v
			}
			a = b
		}
		return (&Translator{}).makeReplacements(MessageSelector{}.Choose(key, n, "en"), a)
	}
	return t.Choice(ctx, key, number, a)
}
