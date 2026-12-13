package foundation

import (
	"context"
	"os"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/translation"
)

// Translator returns the application's translator: the source framework's
// Lang facade. It reads the framework's own English lines and, over them,
// the JSON files of the lang directory (see LangPath), in the app.locale
// locale with app.fallback_locale as the fallback.
//
// It is also the translation package's default, so translation.T, the
// view helpers, validation messages and pagination labels use it. A
// provider may replace it with translation.SetDefault.
func (a *App) Translator() *translation.Translator { return a.translator }

// registerTranslation builds the translator and makes it the package
// default. Language files are read on first use, so an application
// without a lang directory pays nothing.
func (a *App) registerTranslation() error {
	loader := translation.NewFileLoader(translation.DefaultLang(), os.DirFS(a.LangPath()))
	t, err := translation.New(loader,
		config.Get(a.config, "app.locale", "en"),
		translation.WithFallback(config.Get(a.config, "app.fallback_locale", "en")),
		translation.WithLoadErrorHandler(func(err error) { a.Report(WithApp(context.Background(), a), err) }),
	)
	if err != nil {
		return err
	}
	a.translator = t
	translation.SetDefault(t)
	container.Instance(a.container, t)
	return nil
}
