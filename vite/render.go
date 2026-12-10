package vite

import "github.com/samehelhawary/golara-framework/katana"

// Render writes the tags for entries (@vite): the dev-server client and
// entries while hot, else the built chunks, their CSS and preloads from
// the manifest. Nil entries render the configured entry points;
// buildDirectory overrides the configured one. The Vite used is the one
// in the writer's context, else the default.
func Render(w *katana.Writer, entries []string, buildDirectory ...string) error {
	h, err := FromContext(w.Context()).Tags(w.Context(), entries, buildDirectory...)
	if err != nil {
		return err
	}
	w.Raw(string(h))
	return nil
}

// ReactRefresh writes the React Refresh runtime preamble while hot
// (@viteReactRefresh), nothing otherwise.
func ReactRefresh(w *katana.Writer) error {
	w.Raw(string(FromContext(w.Context()).ReactRefresh(w.Context())))
	return nil
}

// Fonts writes the font preloads and @font-face style of the fonts
// manifest (@fonts), for aliases or every font when none is given.
func Fonts(w *katana.Writer, aliases ...string) error {
	h, err := FromContext(w.Context()).Fonts(w.Context(), aliases...)
	if err != nil {
		return err
	}
	w.Raw(string(h))
	return nil
}
