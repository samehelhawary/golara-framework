package vite

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
)

// fontsManifest is a fonts manifest as the Vite plugin writes it
// (version 1): families keyed by alias, font preloads and the
// @font-face style.
type fontsManifest struct {
	raw      map[string]json.RawMessage
	families []string // aliases, in file order
	preloads []map[string]any
	style    map[string]json.RawMessage // nil when there is no style
}

// Fonts returns the font preloads and @font-face style of the fonts
// manifest (fonts()): for aliases, or every font when none is given.
// While the dev server runs the manifest is fonts-manifest.dev.json next
// to the hot file. It returns "" when there is no manifest.
func (v *Vite) Fonts(ctx context.Context, aliases ...string) (katana.HTML, error) {
	if v.fake {
		return "", nil
	}
	hot := v.IsRunningHot()
	m, err := v.fontsManifest(hot)
	if err != nil || m == nil {
		return "", err
	}
	if err := m.validate(); err != nil {
		return "", err
	}
	type indexed struct {
		i int
		p map[string]any
	}
	var preloads []indexed
	for i, p := range m.preloads {
		preloads = append(preloads, indexed{i, p})
	}
	if aliases != nil {
		for _, a := range aliases {
			if !contains(m.families, a) {
				return "", errorf("Font alias [%s] is not defined in the font manifest. Available aliases: %s.", a, strings.Join(m.families, ", "))
			}
		}
		kept := preloads[:0]
		for _, p := range preloads {
			if a, ok := p.p["alias"].(string); ok && contains(aliases, a) {
				kept = append(kept, p)
			}
		}
		preloads = kept
	}
	urlKey := "file"
	if hot {
		urlKey = "url"
	}
	for _, p := range preloads {
		alias, ok := p.p["alias"]
		if !ok || alias == nil {
			return "", errorf("Font manifest preload entry [%d] is missing the [alias] key.", p.i)
		}
		if u, ok := p.p[urlKey]; !ok || u == nil {
			return "", errorf("Font manifest preload entry [%d] for alias [%v] is missing the [%s] key.", p.i, alias, urlKey)
		}
	}

	r := v.render(ctx)
	var links []string
	for _, p := range preloads {
		url, _ := p.p["url"].(string)
		if _, has := p.p["url"]; !has || p.p["url"] == nil {
			file, _ := p.p["file"].(string)
			url = v.assetPath(v.cfg.BuildDirectory + "/" + file)
		}
		if r.preloads.Has(url) {
			continue
		}
		as := p.p["as"]
		if as == nil {
			as = "font"
		}
		attrs := Attrs{{"rel", "preload"}, {"as", as}, {"href", url}, {"type", orFalse(p.p["type"])}, {"crossorigin", orFalse(p.p["crossorigin"])}, {"nonce", r.nonceValue()}}
		suppressed := false
		for _, fn := range v.cfg.PreloadAttributes {
			extra, ok := fn("fonts", url, nil, nil)
			if !ok {
				suppressed = true
				break
			}
			attrs = attrs.merge(extra)
		}
		if suppressed {
			continue
		}
		r.preloads.Add(url, attrs.without("href").rendered())
		links = append(links, tag("link", attrs, " />"))
	}
	preloadHTML := strings.Join(links, "\n")

	css, err := m.styleContent(aliases, v)
	if err != nil {
		return "", err
	}
	styleHTML := ""
	if css != "" {
		attrs := Attrs{{"nonce", r.nonceValue()}}.rendered()
		open := "<style"
		if len(attrs) > 0 {
			open += " " + strings.Join(attrs, " ")
		}
		styleHTML = open + ">\n" + strings.Trim(css, "\n") + "\n</style>"
	}
	if preloadHTML != "" && styleHTML != "" {
		return katana.HTML(preloadHTML + "\n" + styleHTML), nil
	}
	return katana.HTML(preloadHTML + styleHTML), nil
}

func orFalse(v any) any {
	if v == nil {
		return false
	}
	return v
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// fontsManifest reads the fonts manifest: nil when there is none. Build
// manifests are cached like those of Manifest; the dev one is read on
// every call.
func (v *Vite) fontsManifest(hot bool) (*fontsManifest, error) {
	if hot {
		return readFontsManifest(filepath.Join(filepath.Dir(v.cfg.HotFile), "fonts-manifest.dev.json"))
	}
	path := v.publicPath(v.cfg.BuildDirectory + "/" + v.cfg.FontsManifestFilename)
	m, err := load(&v.fonts, path, v.cfg.NoHotFile, func() (*fontsManifest, error) {
		m, err := readFontsManifest(path)
		if m == nil && err == nil {
			err = errNoFonts
		}
		return m, err
	})
	if err == errNoFonts { //nolint:errorlint // the sentinel above, never wrapped
		return nil, nil // not cached: a later build can add it
	}
	return m, err
}

// errNoFonts keeps a missing fonts manifest out of the cache.
var errNoFonts = errorf("no fonts manifest")

func readFontsManifest(path string) (*fontsManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil //nolint:nilerr // no manifest renders nothing, as in the source framework
	}
	m, err := parseFontsManifest(data)
	if err != nil {
		return nil, errorf("The font manifest at [%s] is not valid JSON.", path)
	}
	return m, nil
}

func parseFontsManifest(data []byte) (*fontsManifest, error) {
	m := &fontsManifest{}
	if err := json.Unmarshal(data, &m.raw); err != nil {
		return nil, err
	}
	if f, ok := m.raw["families"]; ok {
		m.families = objectKeys(f)
	}
	if p, ok := m.raw["preloads"]; ok {
		dec := json.NewDecoder(bytes.NewReader(p))
		dec.UseNumber()
		_ = dec.Decode(&m.preloads) // a malformed list preloads nothing
	}
	if s, ok := m.raw["style"]; ok {
		_ = json.Unmarshal(s, &m.style)
	}
	return m, nil
}

// objectKeys returns the keys of a JSON object in order; nil for anything
// else.
func objectKeys(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return keys
		}
		keys = append(keys, t.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return keys
		}
	}
	return keys
}

func (m *fontsManifest) validate() error {
	ver, ok := m.raw["version"]
	if !ok || string(bytes.TrimSpace(ver)) == "null" {
		return errorf("The font manifest is missing the [version] key.")
	}
	if v := string(bytes.TrimSpace(ver)); v != "1" {
		return errorf("Unsupported font manifest version [%s]. Supported versions: 1.", strings.Trim(v, `"`))
	}
	fam, ok := m.raw["families"]
	f := bytes.TrimSpace(fam)
	if !ok || len(f) == 0 || (f[0] != '{' && f[0] != '[') {
		return errorf("The font manifest is missing the [families] key.")
	}
	return nil
}

// styleContent returns the CSS to inline: for aliases, their family
// styles and variables; else the inline style or the style file.
func (m *fontsManifest) styleContent(aliases []string, v *Vite) (string, error) {
	if m.style == nil {
		return "", nil
	}
	if aliases != nil {
		return m.filteredStyle(aliases)
	}
	if raw, ok := m.style["inline"]; ok && string(raw) != "null" {
		var s string
		_ = json.Unmarshal(raw, &s)
		return s, nil
	}
	if raw, ok := m.style["file"]; ok && string(raw) != "null" {
		var file string
		_ = json.Unmarshal(raw, &file)
		path := v.publicPath(v.cfg.BuildDirectory + "/" + file)
		b, err := os.ReadFile(path)
		if err != nil {
			return "", errorf("Unable to locate font CSS file from manifest: %s.", path)
		}
		return string(b), nil
	}
	return "", nil
}

func (m *fontsManifest) filteredStyle(aliases []string) (string, error) {
	familyStyles, ok := stringMap(m.style["familyStyles"])
	if !ok {
		return "", errorf("The font manifest [style.familyStyles] must be an object keyed by alias; the manifest was likely produced by an incompatible plugin version.")
	}
	variables, ok := stringMap(m.style["variables"])
	if !ok {
		return "", errorf("The font manifest [style.variables] must be an object keyed by alias; the manifest was likely produced by an incompatible plugin version.")
	}
	var parts []string
	for _, a := range aliases {
		if s, ok := familyStyles[a]; ok {
			parts = append(parts, s)
		}
	}
	if len(variables) > 0 {
		parts = append(parts, filterVariables(variables, aliases))
	}
	return strings.Join(parts, "\n\n"), nil
}

// stringMap decodes a JSON object of strings; a missing value or an
// empty list is an empty map; anything else is not ok.
func stringMap(raw json.RawMessage) (map[string]string, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" || string(t) == "[]" {
		return map[string]string{}, true
	}
	if t[0] != '{' {
		return nil, false
	}
	var m map[string]any
	if err := json.Unmarshal(t, &m); err != nil {
		return nil, false
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out, true
}

// filterVariables returns a :root block of the aliases' variables, in
// alias order; "" when none of them has one.
func filterVariables(variables map[string]string, aliases []string) string {
	var decls []string
	for _, a := range aliases {
		if v, ok := variables[a]; ok {
			decls = append(decls, "  "+v)
		}
	}
	if len(decls) == 0 {
		return ""
	}
	return ":root {\n" + strings.Join(decls, "\n") + "\n}"
}
