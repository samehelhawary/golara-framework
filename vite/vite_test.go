package vite

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
)

// o is an ordered JSON object for test manifests.
type o []kv

type kv struct {
	k string
	v any
}

func (m o) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteByte('{')
	for i, e := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.k)
		v, err := json.Marshal(e.v)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return []byte(b.String()), nil
}

func ch(src, file string, extra ...kv) o {
	c := o{}
	if src != "" {
		c = append(c, kv{"src", src})
	}
	c = append(c, kv{"file", file})
	return append(c, extra...)
}

// defaultManifest is the source tests' makeViteManifest default.
func defaultManifest() o {
	return o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js")},
		{"resources/js/app-with-css-import.js", ch("resources/js/app-with-css-import.js", "assets/app-with-css-import.versioned.js", kv{"css", []string{"assets/imported-css.versioned.css"}})},
		{"resources/css/imported-css.css", ch("", "assets/imported-css.versioned.css")},
		{"resources/js/app-with-shared-css.js", ch("resources/js/app-with-shared-css.js", "assets/app-with-shared-css.versioned.js", kv{"imports", []string{"_someFile.js"}})},
		{"resources/css/app.css", ch("resources/css/app.css", "assets/app.versioned.css")},
		{"_someFile.js", ch("", "assets/someFile.versioned.js", kv{"css", []string{"assets/shared-css.versioned.css"}})},
		{"resources/css/shared-css", ch("resources/css/shared-css", "assets/shared-css.versioned.css")},
	}
}

type env struct {
	t      *testing.T
	public string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return &env{t: t, public: t.TempDir()}
}

func (e *env) vite(cfg Config) *Vite {
	cfg.PublicPath = e.public
	if cfg.AssetURL == "" && cfg.AssetPath == nil {
		cfg.AssetURL = "https://example.com"
	}
	if cfg.HotFile != "" && !filepath.IsAbs(cfg.HotFile) {
		cfg.HotFile = filepath.Join(e.public, cfg.HotFile)
	}
	return New(cfg)
}

func (e *env) write(rel string, data []byte) {
	e.t.Helper()
	p := filepath.Join(e.public, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		e.t.Fatal(err)
	}
}

// manifest writes a manifest as the source tests do (JSON_PRETTY_PRINT |
// JSON_UNESCAPED_SLASHES).
func (e *env) manifest(m any, dir string) {
	e.t.Helper()
	b, err := json.MarshalIndent(m, "", "    ")
	if err != nil {
		e.t.Fatal(err)
	}
	e.write(dir+"/manifest.json", b)
}

func (e *env) hot(rel string) { e.write(rel, []byte("http://localhost:3000")) }

func (e *env) fixture(name, dir string) {
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		e.t.Fatal(err)
	}
	e.write(dir+"/manifest.json", b)
}

func tags(ctx context.Context, t *testing.T, v *Vite, entries []string, dir ...string) string {
	t.Helper()
	h, err := v.Tags(ctx, entries, dir...)
	if err != nil {
		t.Fatal(err)
	}
	return string(h)
}

func eq[T any](t *testing.T, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%v\nwant\n%v", got, want)
	}
}

func suffix(t *testing.T, got, want string) {
	t.Helper()
	if !strings.HasSuffix(got, want) {
		t.Errorf("got\n%s\nwant suffix\n%s", got, want)
	}
}

func preloaded(ctx context.Context) map[string][]string {
	out := map[string][]string{}
	for _, a := range PreloadsFrom(ctx).All() {
		out[a.URL] = a.Attributes
	}
	return out
}

func TestBuiltTags(t *testing.T) {
	e := newEnv(t)
	e.manifest(defaultManifest(), "build")
	v := e.vite(Config{})
	ctx := context.Background()

	// Source: FoundationViteTest::testViteWithJsOnly
	suffix(t, tags(ctx, t, v, []string{"resources/js/app.js"}), `<script type="module" src="https://example.com/build/assets/app.versioned.js"></script>`)
	// Source: FoundationViteTest::testViteWithCssAndJs
	suffix(t, tags(ctx, t, v, []string{"resources/css/app.css", "resources/js/app.js"}),
		`<link rel="stylesheet" href="https://example.com/build/assets/app.versioned.css" />`+
			`<script type="module" src="https://example.com/build/assets/app.versioned.js"></script>`)
	// Source: FoundationViteTest::testViteWithCssImport
	suffix(t, tags(ctx, t, v, []string{"resources/js/app-with-css-import.js"}),
		`<link rel="stylesheet" href="https://example.com/build/assets/imported-css.versioned.css" />`+
			`<script type="module" src="https://example.com/build/assets/app-with-css-import.versioned.js"></script>`)
	// Source: FoundationViteTest::testViteWithSharedCssImport
	suffix(t, tags(ctx, t, v, []string{"resources/js/app-with-shared-css.js"}),
		`<link rel="stylesheet" href="https://example.com/build/assets/shared-css.versioned.css" />`+
			`<script type="module" src="https://example.com/build/assets/app-with-shared-css.versioned.js"></script>`)
}

// Source: FoundationViteTest::testViteWithNestedCssImport
func TestNestedCSSImport(t *testing.T) {
	e := newEnv(t)
	e.manifest(o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js", kv{"imports", []string{"_layout.js"}})},
		{"_layout.js", ch("", "assets/layout.versioned.js", kv{"css", []string{"assets/layout.versioned.css"}}, kv{"imports", []string{"_header.js"}})},
		{"_header.js", ch("", "assets/header.versioned.js", kv{"css", []string{"assets/header.versioned.css"}})},
	}, "nested")
	suffix(t, tags(context.Background(), t, e.vite(Config{}), []string{"resources/js/app.js"}, "nested"),
		`<link rel="stylesheet" href="https://example.com/nested/assets/layout.versioned.css" />`+
			`<link rel="stylesheet" href="https://example.com/nested/assets/header.versioned.css" />`+
			`<script type="module" src="https://example.com/nested/assets/app.versioned.js"></script>`)
}

func TestDevServer(t *testing.T) {
	e := newEnv(t)
	v := e.vite(Config{})
	// Source: FoundationViteTest::testTheDevServerUrlIsNullWhenNotRunningHot
	eq(t, v.DevServerURL(), "")
	e.hot("hot")
	// Source: FoundationViteTest::testItCanRetrieveTheDevServerUrl
	eq(t, v.DevServerURL(), "http://localhost:3000")
	// Source: FoundationViteTest::testTheDevServerUrlRespectsACustomHotFile
	e.hot("custom-hot")
	eq(t, e.vite(Config{HotFile: "custom-hot"}).DevServerURL(), "http://localhost:3000")

	ctx := context.Background()
	// Source: FoundationViteTest::testViteHotModuleReplacementWithJsOnly
	eq(t, tags(ctx, t, v, []string{"resources/js/app.js"}),
		`<script type="module" src="http://localhost:3000/@vite/client"></script>`+
			`<script type="module" src="http://localhost:3000/resources/js/app.js"></script>`)
	// Source: FoundationViteTest::testViteHotModuleReplacementWithJsAndCss
	eq(t, tags(ctx, t, v, []string{"resources/css/app.css", "resources/js/app.js"}),
		`<script type="module" src="http://localhost:3000/@vite/client"></script>`+
			`<link rel="stylesheet" href="http://localhost:3000/resources/css/app.css" />`+
			`<script type="module" src="http://localhost:3000/resources/js/app.js"></script>`)
	eq(t, e.vite(Config{NoHotFile: true}).IsRunningHot(), false)
	// Source: FoundationViteTest::testViteCanOverrideHotFilePath
	e.hot("cold")
	eq(t, tags(ctx, t, e.vite(Config{HotFile: "cold", EntryPoints: []string{"resources/js/app.js"}}), nil),
		`<script type="module" src="http://localhost:3000/@vite/client"></script>`+
			`<script type="module" src="http://localhost:3000/resources/js/app.js"></script>`)
}

func TestCSPNonce(t *testing.T) {
	e := newEnv(t)
	e.manifest(defaultManifest(), "build")
	v := e.vite(Config{})
	entries := []string{"resources/css/app.css", "resources/js/app.js"}

	// Source: FoundationViteTest::testItCanGenerateCspNonceWithManifest
	ctx, nonce := UseCSPNonce(context.Background())
	if len(nonce) != 40 || Nonce(ctx) != nonce {
		t.Fatalf("nonce %q", nonce)
	}
	// Source: FoundationViteTest::testItCanSpecifyCspNonceWithManifest
	ctx = WithNonce(context.Background(), "expected-nonce")
	eq(t, Nonce(ctx), "expected-nonce")
	suffix(t, tags(ctx, t, v, entries),
		`<link rel="stylesheet" href="https://example.com/build/assets/app.versioned.css" nonce="expected-nonce" />`+
			`<script type="module" src="https://example.com/build/assets/app.versioned.js" nonce="expected-nonce"></script>`)

	// Source: FoundationViteTest::testItCanSpecifyCspNonceWithHotFile
	// Source: FoundationViteTest::testItCanGenerateCspNonceWithHotFile
	e.hot("hot")
	eq(t, tags(ctx, t, v, entries),
		`<script type="module" src="http://localhost:3000/@vite/client" nonce="expected-nonce"></script>`+
			`<link rel="stylesheet" href="http://localhost:3000/resources/css/app.css" nonce="expected-nonce" />`+
			`<script type="module" src="http://localhost:3000/resources/js/app.js" nonce="expected-nonce"></script>`)

	// Source: FoundationViteTest::testReactRefreshWithNoNonce
	plain := string(v.ReactRefresh(context.Background()))
	if strings.Contains(plain, "nonce") || !strings.Contains(plain, "import RefreshRuntime from 'http://localhost:3000/@react-refresh'") {
		t.Errorf("react refresh: %s", plain)
	}
	eq(t, plain, "<script type=\"module\" >\n    import RefreshRuntime from 'http://localhost:3000/@react-refresh'\n"+
		"    RefreshRuntime.injectIntoGlobalHook(window)\n    window.$RefreshReg$ = () => {}\n"+
		"    window.$RefreshSig$ = () => (type) => type\n    window.__vite_plugin_react_preamble_installed__ = true\n</script>")
	// Source: FoundationViteTest::testReactRefreshNonce
	if !strings.Contains(string(v.ReactRefresh(ctx)), `nonce="expected-nonce"`) {
		t.Error("react refresh without the nonce")
	}
	if err := os.Remove(v.HotFile()); err != nil {
		t.Fatal(err)
	}
	eq(t, v.ReactRefresh(ctx), "")
}

func TestIntegrity(t *testing.T) {
	ctx := context.Background()
	// Source: FoundationViteTest::testItCanInjectIntegrityWhenPresentInManifest
	e := newEnv(t)
	e.manifest(o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js", kv{"integrity", "expected-app.js-integrity"})},
		{"resources/css/app.css", ch("resources/css/app.css", "assets/app.versioned.css", kv{"integrity", "expected-app.css-integrity"})},
	}, "b")
	suffix(t, tags(ctx, t, e.vite(Config{}), []string{"resources/css/app.css", "resources/js/app.js"}, "b"),
		`<link rel="stylesheet" href="https://example.com/b/assets/app.versioned.css" integrity="expected-app.css-integrity" />`+
			`<script type="module" src="https://example.com/b/assets/app.versioned.js" integrity="expected-app.js-integrity"></script>`)

	// Source: FoundationViteTest::testItCanInjectIntegrityWhenPresentInManifestForCss
	e = newEnv(t)
	e.manifest(o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js", kv{"css", []string{"assets/direct-css-dependency.aabbcc.css"}}, kv{"integrity", "expected-app.js-integrity"})},
		{"_import.versioned.js", ch("", "assets/import.versioned.js", kv{"css", []string{"assets/imported-css.versioned.css"}}, kv{"integrity", "expected-import.js-integrity"})},
		{"imported-css.css", ch("", "assets/direct-css-dependency.aabbcc.css", kv{"integrity", "expected-imported-css.css-integrity"})},
	}, "b")
	suffix(t, tags(ctx, t, e.vite(Config{}), []string{"resources/js/app.js"}, "b"),
		`<link rel="stylesheet" href="https://example.com/b/assets/direct-css-dependency.aabbcc.css" integrity="expected-imported-css.css-integrity" />`+
			`<script type="module" src="https://example.com/b/assets/app.versioned.js" integrity="expected-app.js-integrity"></script>`)

	// Source: FoundationViteTest::testItCanInjectIntegrityWhenPresentInManifestForImportedCss
	e = newEnv(t)
	e.manifest(o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js", kv{"imports", []string{"_import.versioned.js"}}, kv{"integrity", "expected-app.js-integrity"})},
		{"_import.versioned.js", ch("", "assets/import.versioned.js", kv{"css", []string{"assets/imported-css.versioned.css"}}, kv{"integrity", "expected-import.js-integrity"})},
		{"imported-css.css", ch("", "assets/imported-css.versioned.css", kv{"integrity", "expected-imported-css.css-integrity"})},
	}, "b")
	suffix(t, tags(ctx, t, e.vite(Config{}), []string{"resources/js/app.js"}, "b"),
		`<link rel="stylesheet" href="https://example.com/b/assets/imported-css.versioned.css" integrity="expected-imported-css.css-integrity" />`+
			`<script type="module" src="https://example.com/b/assets/app.versioned.js" integrity="expected-app.js-integrity"></script>`)

	// Source: FoundationViteTest::testItCanSpecifyIntegrityKey
	e = newEnv(t)
	e.manifest(o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js", kv{"different-integrity-key", "expected-app.js-integrity"})},
		{"resources/css/app.css", ch("resources/css/app.css", "assets/app.versioned.css", kv{"different-integrity-key", "expected-app.css-integrity"})},
	}, "b")
	suffix(t, tags(ctx, t, e.vite(Config{IntegrityKey: "different-integrity-key"}), []string{"resources/css/app.css", "resources/js/app.js"}, "b"),
		`<link rel="stylesheet" href="https://example.com/b/assets/app.versioned.css" integrity="expected-app.css-integrity" />`+
			`<script type="module" src="https://example.com/b/assets/app.versioned.js" integrity="expected-app.js-integrity"></script>`)

	// Integrity disabled (useIntegrityKey(false)): no attribute.
	suffix(t, tags(ctx, t, e.vite(Config{NoIntegrity: true, IntegrityKey: "different-integrity-key"}), []string{"resources/js/app.js"}, "b"),
		`<script type="module" src="https://example.com/b/assets/app.versioned.js"></script>`)
}

func testAttrs() Attrs {
	return Attrs{Flag("crossorigin"), {"data-persistent-across-pages", "YES"}, {"remove-me", false}, {"keep-me", true}, {"null", nil}, {"empty-string", ""}, {"zero", 0}}
}

func TestTagAttributes(t *testing.T) {
	e := newEnv(t)
	e.manifest(defaultManifest(), "build")
	ctx := context.Background()
	entries := []string{"resources/css/app.css", "resources/js/app.js"}

	// Source: FoundationViteTest::testItCanSpecifyArbitraryAttributesForScriptTagsWhenBuilt
	var gotSrc, gotURL string
	var gotChunk Chunk
	var gotManifest *Manifest
	v := e.vite(Config{ScriptAttributes: []AttrsFunc{
		Static(Attrs{{"general", "attribute"}}),
		func(src, url string, c Chunk, m *Manifest) Attrs {
			gotSrc, gotURL, gotChunk, gotManifest = src, url, c, m
			return testAttrs()
		},
	}})
	suffix(t, tags(ctx, t, v, entries),
		`<link rel="stylesheet" href="https://example.com/build/assets/app.versioned.css" />`+
			`<script type="module" src="https://example.com/build/assets/app.versioned.js" general="attribute" crossorigin data-persistent-across-pages="YES" keep-me empty-string="" zero="0"></script>`)
	eq(t, gotSrc, "resources/js/app.js")
	eq(t, gotURL, "https://example.com/build/assets/app.versioned.js")
	eq(t, gotChunk, Chunk{"src": "resources/js/app.js", "file": "assets/app.versioned.js"})
	eq(t, gotManifest.Keys(), []string{"resources/js/app.js", "resources/js/app-with-css-import.js", "resources/css/imported-css.css", "resources/js/app-with-shared-css.js", "resources/css/app.css", "_someFile.js", "resources/css/shared-css"})
	eq(t, gotManifest.Len(), 7)

	// Source: FoundationViteTest::testItCanSpecifyArbitraryAttributesForStylesheetTagsWhenBuild
	v = e.vite(Config{StyleAttributes: []AttrsFunc{
		Static(Attrs{{"general", "attribute"}}),
		func(src, url string, c Chunk, _ *Manifest) Attrs {
			eq(t, src, "resources/css/app.css")
			eq(t, url, "https://example.com/build/assets/app.versioned.css")
			eq(t, c, Chunk{"src": "resources/css/app.css", "file": "assets/app.versioned.css"})
			return Attrs{Flag("crossorigin"), {"data-persistent-across-pages", "YES"}, {"remove-me", false}, {"keep-me", true}}
		},
	}})
	suffix(t, tags(ctx, t, v, entries),
		`<link rel="stylesheet" href="https://example.com/build/assets/app.versioned.css" general="attribute" crossorigin data-persistent-across-pages="YES" keep-me />`+
			`<script type="module" src="https://example.com/build/assets/app.versioned.js"></script>`)

	// Source: FoundationViteTest::testItCanOverrideAllAttributes
	v = e.vite(Config{
		StyleAttributes:  []AttrsFunc{Static(Attrs{{"rel", "expected-rel"}, {"href", "expected-href"}})},
		ScriptAttributes: []AttrsFunc{Static(Attrs{{"type", "expected-type"}, {"src", "expected-src"}})},
	})
	suffix(t, tags(ctx, t, v, entries), `<link rel="expected-rel" href="expected-href" /><script type="expected-type" src="expected-src"></script>`)

	e.hot("hot")
	// Source: FoundationViteTest::testItCanSpecifyArbitraryAttributesForScriptTagsWhenHotModuleReloading
	var calls []string
	v = e.vite(Config{ScriptAttributes: []AttrsFunc{
		Static(Attrs{{"general", "attribute"}}),
		func(src, url string, c Chunk, m *Manifest) Attrs {
			calls = append(calls, src+" "+url)
			if c != nil || m != nil {
				t.Error("chunk or manifest while hot")
			}
			return Attrs{Flag("crossorigin"), {"data-persistent-across-pages", "YES"}, {"remove-me", false}, {"keep-me", true}}
		},
	}})
	eq(t, tags(ctx, t, v, entries),
		`<script type="module" src="http://localhost:3000/@vite/client" general="attribute" crossorigin data-persistent-across-pages="YES" keep-me></script>`+
			`<link rel="stylesheet" href="http://localhost:3000/resources/css/app.css" />`+
			`<script type="module" src="http://localhost:3000/resources/js/app.js" general="attribute" crossorigin data-persistent-across-pages="YES" keep-me></script>`)
	eq(t, calls, []string{"@vite/client http://localhost:3000/@vite/client", "resources/js/app.js http://localhost:3000/resources/js/app.js"})

	// Source: FoundationViteTest::testItCanSpecifyArbitraryAttributesForStylesheetTagsWhenHotModuleReloading
	v = e.vite(Config{StyleAttributes: []AttrsFunc{
		Static(Attrs{{"general", "attribute"}}),
		Static(Attrs{Flag("crossorigin"), {"data-persistent-across-pages", "YES"}, {"remove-me", false}, {"keep-me", true}}),
	}})
	eq(t, tags(ctx, t, v, entries),
		`<script type="module" src="http://localhost:3000/@vite/client"></script>`+
			`<link rel="stylesheet" href="http://localhost:3000/resources/css/app.css" general="attribute" crossorigin data-persistent-across-pages="YES" keep-me />`+
			`<script type="module" src="http://localhost:3000/resources/js/app.js"></script>`)
}

func TestAssets(t *testing.T) {
	e := newEnv(t)
	v := e.vite(Config{})

	// Source: FoundationViteTest::testItThrowsWhenUnableToFindAssetManifestInBuildMode
	// Source: FoundationViteTest::testItThrowsDeprecatedExecptionWhenUnableToFindAssetManifestInBuildMode
	_, err := v.Asset("resources/js/app.js")
	var ve *Error
	if !errors.Is(err, ErrManifestNotFound) || !errors.As(err, &ve) ||
		err.Error() != "Vite manifest not found at: "+filepath.Join(e.public, "build", "manifest.json") {
		t.Errorf("err = %v", err)
	}
	if _, err := v.Tags(context.Background(), []string{"a.js"}); !errors.Is(err, ErrManifestNotFound) {
		t.Errorf("tags err = %v", err)
	}

	e.manifest(defaultManifest(), "build")
	// Source: FoundationViteTest::testItCanGenerateIndividualAssetUrlInBuildMode
	url, err := v.Asset("resources/js/app.js")
	eq(t, url, "https://example.com/build/assets/app.versioned.js")
	eq(t, err, nil)
	// Source: FoundationViteTest::testItThrowsWhenUnableToFindAssetChunkInBuildMode
	if _, err := v.Asset("resources/js/missing.js"); err == nil || err.Error() != "Unable to locate file in Vite manifest: resources/js/missing.js." || errors.Is(err, ErrManifestNotFound) {
		t.Errorf("err = %v", err)
	}
	if _, err := v.Tags(context.Background(), []string{"resources/js/missing.js"}); err == nil {
		t.Error("missing entry")
	}

	// Source: FoundationViteTest::testItThrowsWhenUnableToFindFileToRetrieveContent
	if _, err := v.Content("resources/js/app.js"); err == nil || err.Error() != "Unable to locate file from Vite manifest: "+filepath.Join(e.public, "build", "assets", "app.versioned.js")+"." {
		t.Errorf("err = %v", err)
	}
	if _, err := v.Content("missing.js"); err == nil {
		t.Error("content of a missing chunk")
	}
	if _, err := v.Content("x", "none"); err == nil {
		t.Error("content without a manifest")
	}
	// Source: FoundationViteTest::testItRetrievesAssetContent
	e.write("build/assets/app.versioned.js", []byte("some content"))
	b, err := v.Content("resources/js/app.js")
	eq(t, string(b), "some content")
	eq(t, err, nil)

	// Source: FoundationViteTest::testViteCanAssetPath
	e.manifest(o{{"resources/images/profile.png", ch("resources/images/profile.png", "assets/profile.versioned.png")}}, "img")
	cdn := e.vite(Config{BuildDirectory: "img", AssetURL: "https://cdn.app.com/"})
	url, _ = cdn.Asset("resources/images/profile.png")
	eq(t, url, "https://cdn.app.com/img/assets/profile.versioned.png")
	tenant := e.vite(Config{BuildDirectory: "img", AssetPath: func(p string) string { return "https://tenant-cdn.app.com/" + p }})
	url, _ = tenant.Asset("resources/images/profile.png")
	eq(t, url, "https://tenant-cdn.app.com/img/assets/profile.versioned.png")
	root := New(Config{PublicPath: e.public, BuildDirectory: "img"})
	url, _ = root.Asset("resources/images/profile.png")
	eq(t, url, "/img/assets/profile.versioned.png")

	// Source: FoundationViteTest::testItCanGenerateIndividualAssetUrlInHotMode
	e.hot("hot")
	url, _ = v.Asset("resources/js/app.js")
	eq(t, url, "http://localhost:3000/resources/js/app.js")
}

func TestManifestHash(t *testing.T) {
	e := newEnv(t)
	v := e.vite(Config{})
	eq(t, v.ManifestHash(), "")
	// Source: FoundationViteTest::testItGetsHashInBuildMode
	e.manifest(o{{"a.js", o{{"src", "a.js"}}}}, "build")
	eq(t, v.ManifestHash(), "98ca5a789544599b562c9978f3147a0f")
	// Source: FoundationViteTest::testItGetsDifferentHashesForDifferentManifestsInBuildMode
	e.manifest(o{{"b.js", o{{"src", "b.js"}}}}, "admin")
	eq(t, v.ManifestHash("admin"), "928a60835978bae84e5381fbb08a38b2")
	// Source: FoundationViteTest::testItDoesNotReturnHashInDevMode
	e.hot("hot")
	eq(t, v.ManifestHash(), "")
}

func TestEntryPointsAndBuildDirectory(t *testing.T) {
	e := newEnv(t)
	e.manifest(defaultManifest(), "build")
	ctx := context.Background()
	// Source: FoundationViteTest::testViteCanSetEntryPointsWithFluentBuilder
	eq(t, tags(ctx, t, e.vite(Config{}), nil), "")
	suffix(t, tags(ctx, t, e.vite(Config{EntryPoints: []string{"resources/js/app.js"}}), nil),
		`<script type="module" src="https://example.com/build/assets/app.versioned.js"></script>`)
	// Source: FoundationViteTest::testViteCanOverrideBuildDirectory
	e.manifest(defaultManifest(), "custom-build")
	suffix(t, tags(ctx, t, e.vite(Config{EntryPoints: []string{"resources/js/app.js"}, BuildDirectory: "custom-build"}), nil),
		`<script type="module" src="https://example.com/custom-build/assets/app.versioned.js"></script>`)
	// Source: FoundationViteTest::testItCanConfigureTheManifestFilename
	e.write("custom/custom-manifest.json", []byte(`{"resources/js/app.js": {"src": "resources/js/app-from-custom-manifest.js", "file": "assets/app-from-custom-manifest.versioned.js"}}`))
	eq(t, tags(ctx, t, e.vite(Config{ManifestFilename: "custom-manifest.json"}), []string{"resources/js/app.js"}, "custom"),
		`<link rel="modulepreload" as="script" href="https://example.com/custom/assets/app-from-custom-manifest.versioned.js" />`+
			`<script type="module" src="https://example.com/custom/assets/app-from-custom-manifest.versioned.js"></script>`)
}

func TestPreloads(t *testing.T) {
	// Source: FoundationViteTest::testItGeneratesPreloadDirectivesForJsAndCssImports
	e := newEnv(t)
	e.fixture("jetstream-manifest.json", "js")
	ctx, _ := WithPreloads(context.Background())
	got := tags(ctx, t, e.vite(Config{}), []string{"resources/js/Pages/Auth/Login.vue"}, "js")
	base := "https://example.com/js/assets/"
	mod := func(f string) string { return `<link rel="modulepreload" as="script" href="` + base + f + `" />` }
	eq(t, got, `<link rel="preload" as="style" href="`+base+`app.9842b564.css" />`+
		mod("Login.8c52c4a3.js")+mod("app.a26d8e4d.js")+mod("AuthenticationCard.47ef70cc.js")+
		mod("_plugin-vue_export-helper.cdc0426e.js")+mod("AuthenticationCardLogo.9999a373.js")+
		mod("Checkbox.33ba23f3.js")+mod("TextInput.e2f0248c.js")+mod("InputLabel.d245ec4e.js")+mod("PrimaryButton.931d2859.js")+
		`<link rel="stylesheet" href="`+base+`app.9842b564.css" />`+
		`<script type="module" src="`+base+`Login.8c52c4a3.js"></script>`)
	all := PreloadsFrom(ctx).All()
	eq(t, len(all), 10)
	eq(t, all[0], PreloadedAsset{URL: base + "app.9842b564.css", Attributes: []string{`rel="preload"`, `as="style"`}})
	eq(t, all[9], PreloadedAsset{URL: base + "PrimaryButton.931d2859.js", Attributes: []string{`rel="modulepreload"`, `as="script"`}})
	eq(t, e.vite(Config{}).PreloadedAssets(ctx), all)

	// Source: FoundationViteTest::testItCanFlushState
	PreloadsFrom(ctx).Flush()
	eq(t, PreloadsFrom(ctx).Len(), 0)
}

func TestPreloadAttributes(t *testing.T) {
	// Source: FoundationViteTest::testItCanSpecifyAttributesForPreloadedAssets
	e := newEnv(t)
	e.manifest(o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js", kv{"imports", []string{"import.js"}}, kv{"css", []string{"assets/app.versioned.css"}})},
		{"import.js", ch("", "assets/import.versioned.js")},
		{"resources/css/app.css", ch("resources/css/app.css", "assets/app.versioned.css")},
	}, "b")
	seen := map[string]string{}
	v := e.vite(Config{PreloadAttributes: []PreloadAttrsFunc{
		StaticPreload(Attrs{{"general", "attribute"}}),
		func(src, url string, c Chunk, m *Manifest) (Attrs, bool) {
			seen[src] = url + " " + c.File()
			eq(t, m.Len(), 3)
			return testAttrs(), true
		},
	}})
	ctx, _ := WithPreloads(context.Background())
	extra := ` general="attribute" crossorigin data-persistent-across-pages="YES" keep-me empty-string="" zero="0" />`
	eq(t, tags(ctx, t, v, []string{"resources/js/app.js"}, "b"),
		`<link rel="preload" as="style" href="https://example.com/b/assets/app.versioned.css"`+extra+
			`<link rel="modulepreload" as="script" href="https://example.com/b/assets/app.versioned.js"`+extra+
			`<link rel="modulepreload" as="script" href="https://example.com/b/assets/import.versioned.js"`+extra+
			`<link rel="stylesheet" href="https://example.com/b/assets/app.versioned.css" />`+
			`<script type="module" src="https://example.com/b/assets/app.versioned.js"></script>`)
	eq(t, seen, map[string]string{
		"resources/js/app.js":   "https://example.com/b/assets/app.versioned.js assets/app.versioned.js",
		"import.js":             "https://example.com/b/assets/import.versioned.js assets/import.versioned.js",
		"resources/css/app.css": "https://example.com/b/assets/app.versioned.css assets/app.versioned.css",
	})
	rest := []string{`general="attribute"`, `crossorigin`, `data-persistent-across-pages="YES"`, `keep-me`, `empty-string=""`, `zero="0"`}
	eq(t, preloaded(ctx), map[string][]string{
		"https://example.com/b/assets/app.versioned.css":   append([]string{`rel="preload"`, `as="style"`}, rest...),
		"https://example.com/b/assets/app.versioned.js":    append([]string{`rel="modulepreload"`, `as="script"`}, rest...),
		"https://example.com/b/assets/import.versioned.js": append([]string{`rel="modulepreload"`, `as="script"`}, rest...),
	})
}

// Source: FoundationViteTest::testItCanSuppressPreloadTagGeneration
func TestSuppressPreloads(t *testing.T) {
	e := newEnv(t)
	e.manifest(o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js", kv{"imports", []string{"import.js", "import-nopreload.js"}}, kv{"css", []string{"assets/app.versioned.css", "assets/app-nopreload.versioned.css"}})},
		{"resources/js/app-nopreload.js", ch("resources/js/app-nopreload.js", "assets/app-nopreload.versioned.js")},
		{"import.js", ch("", "assets/import.versioned.js")},
		{"import-nopreload.js", ch("", "assets/import-nopreload.versioned.js")},
		{"resources/css/app.css", ch("resources/css/app.css", "assets/app.versioned.css")},
		{"resources/css/app-nopreload.css", ch("resources/css/app-nopreload.css", "assets/app-nopreload.versioned.css")},
	}, "b")
	v := e.vite(Config{PreloadAttributes: []PreloadAttrsFunc{func(src, _ string, _ Chunk, _ *Manifest) (Attrs, bool) {
		return nil, !strings.Contains(src, "-nopreload")
	}}})
	ctx, _ := WithPreloads(context.Background())
	b := "https://example.com/b/assets/"
	eq(t, tags(ctx, t, v, []string{"resources/js/app.js", "resources/js/app-nopreload.js"}, "b"),
		`<link rel="preload" as="style" href="`+b+`app.versioned.css" />`+
			`<link rel="modulepreload" as="script" href="`+b+`app.versioned.js" />`+
			`<link rel="modulepreload" as="script" href="`+b+`import.versioned.js" />`+
			`<link rel="stylesheet" href="`+b+`app.versioned.css" />`+
			`<link rel="stylesheet" href="`+b+`app-nopreload.versioned.css" />`+
			`<script type="module" src="`+b+`app.versioned.js"></script>`+
			`<script type="module" src="`+b+`app-nopreload.versioned.js"></script>`)
	eq(t, preloaded(ctx), map[string][]string{
		b + "app.versioned.css":   {`rel="preload"`, `as="style"`},
		b + "app.versioned.js":    {`rel="modulepreload"`, `as="script"`},
		b + "import.versioned.js": {`rel="modulepreload"`, `as="script"`},
	})
}

func TestPreloadNonceAndCrossorigin(t *testing.T) {
	e := newEnv(t)
	e.manifest(o{
		{"resources/js/app.js", ch("resources/js/app.js", "assets/app.versioned.js", kv{"css", []string{"assets/app.versioned.css"}})},
		{"resources/css/app.css", ch("resources/css/app.css", "assets/app.versioned.css")},
	}, "b")
	b := "https://example.com/b/assets/"

	// Source: FoundationViteTest::testPreloadAssetsGetAssetNonce
	ctx, _ := WithPreloads(WithNonce(context.Background(), "expected-nonce"))
	eq(t, tags(ctx, t, e.vite(Config{}), []string{"resources/js/app.js"}, "b"),
		`<link rel="preload" as="style" href="`+b+`app.versioned.css" nonce="expected-nonce" />`+
			`<link rel="modulepreload" as="script" href="`+b+`app.versioned.js" nonce="expected-nonce" />`+
			`<link rel="stylesheet" href="`+b+`app.versioned.css" nonce="expected-nonce" />`+
			`<script type="module" src="`+b+`app.versioned.js" nonce="expected-nonce"></script>`)
	eq(t, preloaded(ctx), map[string][]string{
		b + "app.versioned.css": {`rel="preload"`, `as="style"`, `nonce="expected-nonce"`},
		b + "app.versioned.js":  {`rel="modulepreload"`, `as="script"`, `nonce="expected-nonce"`},
	})

	// Source: FoundationViteTest::testCrossoriginAttributeIsInheritedByPreloadTags
	ctx, _ = WithPreloads(context.Background())
	v := e.vite(Config{
		ScriptAttributes: []AttrsFunc{Static(Attrs{{"crossorigin", "script-crossorigin"}})},
		StyleAttributes:  []AttrsFunc{Static(Attrs{{"crossorigin", "style-crossorigin"}})},
	})
	eq(t, tags(ctx, t, v, []string{"resources/js/app.js"}, "b"),
		`<link rel="preload" as="style" href="`+b+`app.versioned.css" crossorigin="style-crossorigin" />`+
			`<link rel="modulepreload" as="script" href="`+b+`app.versioned.js" crossorigin="script-crossorigin" />`+
			`<link rel="stylesheet" href="`+b+`app.versioned.css" crossorigin="style-crossorigin" />`+
			`<script type="module" src="`+b+`app.versioned.js" crossorigin="script-crossorigin"></script>`)
	eq(t, preloaded(ctx), map[string][]string{
		b + "app.versioned.css": {`rel="preload"`, `as="style"`, `crossorigin="style-crossorigin"`},
		b + "app.versioned.js":  {`rel="modulepreload"`, `as="script"`, `crossorigin="script-crossorigin"`},
	})
}

// Source: FoundationViteTest::testItOnlyOutputsUniquePreloadTags
func TestUniquePreloads(t *testing.T) {
	e := newEnv(t)
	e.manifest(o{
		{"resources/js/app.css", o{{"file", "assets/app-versioned.css"}, {"src", "resources/js/app.css"}}},
		{"resources/js/Pages/Welcome.vue", o{{"file", "assets/Welcome-versioned.js"}, {"src", "resources/js/Pages/Welcome.vue"}, {"imports", []string{"resources/js/app.js"}}}},
		{"resources/js/app.js", o{{"file", "assets/app-versioned.js"}, {"src", "resources/js/app.js"}, {"css", []string{"assets/app-versioned.css"}}}},
	}, "b")
	ctx, _ := WithPreloads(context.Background())
	b := "https://example.com/b/assets/"
	eq(t, tags(ctx, t, e.vite(Config{}), []string{"resources/js/app.js", "resources/js/Pages/Welcome.vue"}, "b"),
		`<link rel="preload" as="style" href="`+b+`app-versioned.css" />`+
			`<link rel="modulepreload" as="script" href="`+b+`app-versioned.js" />`+
			`<link rel="modulepreload" as="script" href="`+b+`Welcome-versioned.js" />`+
			`<link rel="stylesheet" href="`+b+`app-versioned.css" />`+
			`<script type="module" src="`+b+`app-versioned.js"></script>`+
			`<script type="module" src="`+b+`Welcome-versioned.js"></script>`)
	eq(t, PreloadsFrom(ctx).Len(), 3)
}

func prefetchAssets(b string, files []string, extra Attrs) string {
	var list []Attrs
	for _, f := range files {
		a := Attrs{{"rel", "prefetch"}, {"as", "script"}, {"href", b + f}}
		a = append(a, extra...)
		list = append(list, append(a, Attr{"fetchpriority", "low"}))
	}
	return jsFrom(list)
}

var allPrefetched = []string{
	"ConfirmPassword-CDwcgU8E.js", "GuestLayout-BY3LC-73.js", "TextInput-C8CCB_U_.js", "PrimaryButton-DuXwr-9M.js",
	"ApplicationLogo-BhIZH06z.js", "_plugin-vue_export-helper-DlAUqK2U.js", "ForgotPassword-B0WWE0BO.js", "Login-DAFSdGSW.js",
	"Register-CfYQbTlA.js", "ResetPassword-BNl7a4X1.js", "VerifyEmail-CyukB_SZ.js", "Dashboard-DM_LxQy2.js",
	"AuthenticatedLayout-DfWF52N1.js", "Edit-CYV2sXpe.js", "DeleteUserForm-B1oHFaVP.js", "UpdatePasswordForm-CaeWqGla.js",
	"UpdateProfileInformationForm-CJwkYwQQ.js", "Welcome-D_7l79PQ.js",
}

const waterfallTail = `
<script>
     window.addEventListener('load', () => window.setTimeout(() => {
        const makeLink = (asset) => {
            const link = document.createElement('link')

            Object.keys(asset).forEach((attribute) => {
                link.setAttribute(attribute, asset[attribute])
            })

            return link
        }

        const loadNext = (assets, count) => window.setTimeout(() => {
            if (count > assets.length) {
                count = assets.length

                if (count === 0) {
                    return
                }
            }

            const fragment = new DocumentFragment

            while (count > 0) {
                const link = makeLink(assets.shift())
                fragment.append(link)
                count--

                if (assets.length) {
                    link.onload = () => loadNext(assets, 1)
                    link.onerror = () => loadNext(assets, 1)
                }
            }

            document.head.append(fragment)
        })

        loadNext(ASSETS, 3)
    }))
</script>`

const aggressiveTail = `
<script>
     window.addEventListener('load', () => window.setTimeout(() => {
        const makeLink = (asset) => {
            const link = document.createElement('link')

            Object.keys(asset).forEach((attribute) => {
                link.setAttribute(attribute, asset[attribute])
            })

            return link
        }

        const fragment = new DocumentFragment;
        ASSETS.forEach((asset) => fragment.append(makeLink(asset)))
        document.head.append(fragment)
     }))
</script>`

func TestPrefetch(t *testing.T) {
	e := newEnv(t)
	e.fixture("prefetching-manifest.json", "p")
	b := "https://example.com/p/assets/"
	ctx := context.Background()
	app := []string{"resources/js/app.js"}
	head := `<link rel="preload" as="style" href="` + b + `index-B3s1tYeC.css" /><link rel="modulepreload" as="script" href="` + b + `app-lliD09ip.js" /><link rel="modulepreload" as="script" href="` + b + `index-BSdK3M0e.js" /><link rel="stylesheet" href="` + b + `index-B3s1tYeC.css" /><script type="module" src="` + b + `app-lliD09ip.js"></script>`

	// Source: FoundationViteTest::testItCanPrefetchEntrypoint
	waterfall := e.vite(Config{BuildDirectory: "p", EntryPoints: app, Prefetch: Prefetch{Strategy: PrefetchWaterfall, Concurrency: 3}})
	eq(t, tags(ctx, t, waterfall, nil), head+strings.Replace(waterfallTail, "ASSETS", prefetchAssets(b, allPrefetched, nil), 1))

	// Source: FoundationViteTest::testItHandlesSpecifyingPageWithAppJs
	got := tags(ctx, t, waterfall, []string{"resources/js/app.js", "resources/js/Pages/Auth/Login.vue"})
	want := "loadNext(" + prefetchAssets(b, []string{"ConfirmPassword-CDwcgU8E.js", "ForgotPassword-B0WWE0BO.js", "Register-CfYQbTlA.js", "ResetPassword-BNl7a4X1.js", "VerifyEmail-CyukB_SZ.js", "Dashboard-DM_LxQy2.js", "AuthenticatedLayout-DfWF52N1.js", "Edit-CYV2sXpe.js", "DeleteUserForm-B1oHFaVP.js", "UpdatePasswordForm-CaeWqGla.js", "UpdateProfileInformationForm-CJwkYwQQ.js", "Welcome-D_7l79PQ.js"}, nil) + ", 3)"
	if !strings.Contains(got, want) {
		t.Errorf("page with app.js:\n%s\nwant\n%s", got, want)
	}

	// Source: FoundationViteTest::testItCanSpecifyWaterfallChunks
	got = tags(ctx, t, e.vite(Config{BuildDirectory: "p", EntryPoints: app, Prefetch: Prefetch{Strategy: PrefetchWaterfall, Concurrency: 10}}), nil)
	if !strings.Contains(got, "loadNext("+prefetchAssets(b, allPrefetched, nil)+", 10)") {
		t.Errorf("concurrency 10: %s", got)
	}

	// Source: FoundationViteTest::testItCanPrefetchAggressively
	aggressive := e.vite(Config{BuildDirectory: "p", EntryPoints: app, Prefetch: Prefetch{Strategy: PrefetchAggressive}})
	eq(t, tags(ctx, t, aggressive, nil), head+strings.Replace(aggressiveTail, "ASSETS", prefetchAssets(b, allPrefetched, nil), 1))

	// Source: FoundationViteTest::testAddsAttributesToPrefetchTags
	got = tags(WithNonce(ctx, "abc123"), t, waterfall, nil)
	if !strings.Contains(got, "loadNext("+prefetchAssets(b, allPrefetched, Attrs{{"nonce", "abc123"}})+", 3)") {
		t.Errorf("nonce: %s", got)
	}
	// Source: FoundationViteTest::testSupportCspNonceInPrefetchScript
	for _, v := range []*Vite{waterfall, aggressive} {
		if !strings.Contains(tags(WithNonce(ctx, "abc123"), t, v, nil), `<script nonce="abc123">`) {
			t.Error("script without nonce")
		}
	}

	// Source: FoundationViteTest::testItNormalisesAttributes
	norm := e.vite(Config{BuildDirectory: "p", EntryPoints: app, Prefetch: Prefetch{Strategy: PrefetchWaterfall},
		PreloadAttributes: []PreloadAttrsFunc{StaticPreload(Attrs{{"key", "value"}, Flag("key-only"), {"true-value", true}, {"false-value", false}, {"null-value", nil}})}})
	got = tags(ctx, t, norm, nil)
	if !strings.Contains(got, "loadNext("+prefetchAssets(b, allPrefetched, Attrs{{"key", "value"}, {"key-only", "key-only"}, {"true-value", "true-value"}})+", 3)") {
		t.Errorf("normalised: %s", got)
	}

	// Source: FoundationViteTest::testItPrefetchesCss
	got = tags(ctx, t, e.vite(Config{BuildDirectory: "p", Prefetch: Prefetch{Strategy: PrefetchWaterfall}}), []string{"resources/js/admin.js"})
	adminHead := `<link rel="preload" as="style" href="` + b + `index-B3s1tYeC.css" /><link rel="preload" as="style" href="` + b + `admin-BctAalm_.css" /><link rel="modulepreload" as="script" href="` + b + `admin-Sefg0Q45.js" /><link rel="modulepreload" as="script" href="` + b + `index-BSdK3M0e.js" /><link rel="stylesheet" href="` + b + `index-B3s1tYeC.css" /><link rel="stylesheet" href="` + b + `admin-BctAalm_.css" /><script type="module" src="` + b + `admin-Sefg0Q45.js"></script>`
	var adminAssets []Attrs
	for _, f := range append(append([]string{}, allPrefetched...), "admin-runtime-import-CRvLQy6v.js", "admin-runtime-import-import-DKMIaPXC.js") {
		adminAssets = append(adminAssets, Attrs{{"rel", "prefetch"}, {"as", "script"}, {"href", b + f}, {"fetchpriority", "low"}})
	}
	adminAssets = append(adminAssets, Attrs{{"rel", "prefetch"}, {"as", "style"}, {"href", b + "admin-runtime-import-BlmN0T4U.css"}, {"fetchpriority", "low"}})
	eq(t, got, adminHead+strings.Replace(waterfallTail, "ASSETS", jsFrom(adminAssets), 1))

	// Source: FoundationViteTest::testItCanConfigureThePrefetchTriggerEvent
	got = tags(ctx, t, e.vite(Config{BuildDirectory: "p", EntryPoints: app, Prefetch: Prefetch{Strategy: PrefetchAggressive, Event: "vite:prefetch"}}), nil)
	if strings.Contains(got, "window.addEventListener('load', ") || !strings.Contains(got, "window.addEventListener('vite:prefetch', ") {
		t.Errorf("event: %s", got)
	}
}

func sharedChunksManifest() o {
	return o{
		{"resources/js/app.js", o{{"src", "resources/js/app.js"}, {"file", "assets/app.versioned.js"}, {"imports", []string{"_a.js", "_b.js"}}, {"dynamicImports", []string{"resources/js/Pages/Show.vue"}}, {"isEntry", true}}},
		{"resources/js/Pages/Show.vue", o{{"src", "resources/js/Pages/Show.vue"}, {"file", "assets/Show.versioned.js"}, {"imports", []string{"_a.js", "_shared.js"}}, {"isDynamicEntry", true}}},
		{"_a.js", o{{"file", "assets/a.versioned.js"}, {"imports", []string{"_shared.js"}}}},
		{"_b.js", o{{"file", "assets/b.versioned.js"}, {"imports", []string{"_shared.js"}}}},
		{"_shared.js", o{{"file", "assets/shared.versioned.js"}, {"imports", []string{"_leaf.js"}}, {"css", []string{"assets/shared.versioned.css"}}}},
		{"_leaf.js", o{{"file", "assets/leaf.versioned.js"}, {"css", []string{"assets/leaf.versioned.css"}}}},
		{"resources/css/shared.css", o{{"src", "resources/css/shared.css"}, {"file", "assets/shared.versioned.css"}}},
	}
}

func TestSharedChunks(t *testing.T) {
	e := newEnv(t)
	e.manifest(sharedChunksManifest(), "s")
	v := e.vite(Config{BuildDirectory: "s", Prefetch: Prefetch{Strategy: PrefetchAggressive}})
	m, err := v.Manifest()
	if err != nil {
		t.Fatal(err)
	}
	// Source: FoundationViteTest::testResolveImportsVisitsSharedChunksOnlyOnce
	app, _ := m.Get("resources/js/app.js")
	eq(t, resolveImports(m, app), []string{"_a.js", "_shared.js", "_leaf.js", "_b.js"})

	// Source: FoundationViteTest::testItRendersSharedChunksOnlyOnce
	b := "https://example.com/s/assets/"
	assets := jsFrom([]Attrs{
		{{"rel", "prefetch"}, {"as", "script"}, {"href", b + "Show.versioned.js"}, {"fetchpriority", "low"}},
	})
	eq(t, tags(context.Background(), t, v, []string{"resources/js/app.js"}),
		`<link rel="preload" as="style" href="`+b+`shared.versioned.css" /><link rel="preload" as="style" href="`+b+`leaf.versioned.css" /><link rel="modulepreload" as="script" href="`+b+`app.versioned.js" /><link rel="modulepreload" as="script" href="`+b+`a.versioned.js" /><link rel="modulepreload" as="script" href="`+b+`shared.versioned.js" /><link rel="modulepreload" as="script" href="`+b+`leaf.versioned.js" /><link rel="modulepreload" as="script" href="`+b+`b.versioned.js" /><link rel="stylesheet" href="`+b+`shared.versioned.css" /><link rel="stylesheet" href="`+b+`leaf.versioned.css" /><script type="module" src="`+b+`app.versioned.js"></script>`+
			strings.Replace(aggressiveTail, "ASSETS", assets, 1))
}

func TestJsFrom(t *testing.T) {
	// Matches the source framework's Js::from output byte for byte.
	eq(t, jsFrom(nil), "[]")
	eq(t, jsFrom([]Attrs{{{"rel", "prefetch"}, {"href", "https://a.b/c.js"}}}),
		`JSON.parse('[{"rel":"prefetch","href":"https:\\\/\\\/a.b\\\/c.js"}]')`)
	eq(t, string(phpString(nil, "<a href='x'>&\"\\\n\t\r\b\f\x01é \xff")),
		`"<a href='x'>&"\\\n\t\r\b\f\u0001é �"`)
	eq(t, string(phpValue(nil, nil)), "null")
	eq(t, string(phpValue(nil, true)), "true")
	eq(t, string(phpValue(nil, int64(2))), "2")
	eq(t, string(phpValue(nil, 1.5)), "1.5")
	eq(t, string(phpValue(nil, json.Number("7"))), `"7"`)
	eq(t, string(phpValue(nil, flag{})), "null")
}

func TestAttrValues(t *testing.T) {
	eq(t, Attrs{{"a", int64(1)}, {"b", 1.5}, {"c", json.Number("2")}, {"d", []int{1}}, {"e", stringer{}}, {"q", `x"y`}, {"f", func() {}}}.rendered(),
		[]string{`a="1"`, `b="1.5"`, `c="2"`, `d="[1]"`, `e="s"`, `q="x&quot;y"`, `f=""`})
	eq(t, Attrs{{"a", 1}}.merge(Attrs{Flag("x"), Flag("x"), {"a", 2}}).rendered(), []string{`a="2"`, "x", "x"})
	eq(t, Attrs{Flag("a"), {"b", 1}}.without("a").rendered(), []string{"a", `b="1"`})
}

type stringer struct{}

func (stringer) String() string { return "s" }

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest([]byte(`[]`))
	eq(t, err, nil)
	eq(t, m.Len(), 0)
	for _, bad := range []string{``, `"x"`, `{"a": 1}`, `{"a": {}`, `{1: {}}`} {
		if _, err := ParseManifest([]byte(bad)); err == nil {
			t.Errorf("ParseManifest(%q) succeeded", bad)
		}
	}
	m, _ = ParseManifest([]byte(`{"a": {"file": "x.js"}, "a": {"file": "y.js"}}`))
	eq(t, m.Keys(), []string{"a"})
	var nilM *Manifest
	eq(t, nilM.Len(), 0)
	eq(t, nilM.Keys(), []string(nil))
	if _, ok := nilM.Get("a"); ok {
		t.Error("nil manifest has a chunk")
	}

	e := newEnv(t)
	e.write("build/manifest.json", []byte(`not json`))
	if _, err := e.vite(Config{}).Manifest(); err == nil || errors.Is(err, ErrManifestNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestDefaultAndContext(t *testing.T) {
	old := defaultVite.Load()
	t.Cleanup(func() { defaultVite.Store(old) })
	defaultVite.Store(nil)
	d := Default()
	if d == nil || Default() != d || d.Config().PublicPath != "public" || d.HotFile() != filepath.Join("public", "hot") {
		t.Fatal("default")
	}
	v := New(Config{})
	SetDefault(v)
	if From(context.Background()) != v || From(nil) != v { //nolint:staticcheck // nil ctx is handled
		t.Error("FromContext default")
	}
	w := New(Config{})
	if From(WithVite(context.Background(), w)) != w {
		t.Error("FromContext ctx")
	}
	eq(t, Nonce(nil), "")         //nolint:staticcheck // nil ctx is handled
	if PreloadsFrom(nil) != nil { //nolint:staticcheck // nil ctx is handled
		t.Error("preloads of nil")
	}
	var p *Preloads
	eq(t, p.Has("x"), false)
	eq(t, p.Len(), 0)
	eq(t, p.All(), []PreloadedAsset(nil))
	v.Flush()
}

func TestFake(t *testing.T) {
	e := newEnv(t)
	e.manifest(defaultManifest(), "build")
	f := NewFake()
	h, err := f.Tags(context.Background(), []string{"resources/js/app.js"})
	eq(t, h, katana.HTML(""))
	eq(t, err, nil)
	a, _ := f.Asset("x")
	eq(t, a, "")
	eq(t, f.IsRunningHot(), false)
	eq(t, f.ReactRefresh(context.Background()), katana.HTML(""))
}

func TestTemplateFunctions(t *testing.T) {
	e := newEnv(t)
	e.manifest(defaultManifest(), "build")
	v := e.vite(Config{})
	ctx := WithVite(context.Background(), v)
	w := katana.NewWriter(ctx)
	if err := Render(w, []string{"resources/js/app.js"}); err != nil {
		t.Fatal(err)
	}
	if err := ReactRefresh(w); err != nil {
		t.Fatal(err)
	}
	if err := Fonts(w); err != nil {
		t.Fatal(err)
	}
	eq(t, w.String(), `<link rel="modulepreload" as="script" href="https://example.com/build/assets/app.versioned.js" /><script type="module" src="https://example.com/build/assets/app.versioned.js"></script>`)
	if err := Render(w, []string{"missing.js"}); err == nil {
		t.Error("render of a missing entry")
	}
	e.write("build/fonts-manifest.json", []byte(`{"version": 2, "families": {}}`))
	if err := Fonts(w); err == nil {
		t.Error("fonts with a bad manifest")
	}
}

func BenchmarkViteTags(b *testing.B) {
	dir := b.TempDir()
	raw, err := os.ReadFile(filepath.Join("testdata", "jetstream-manifest.json"))
	if err != nil {
		b.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "build"), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "build", "manifest.json"), raw, 0o600); err != nil {
		b.Fatal(err)
	}
	v := New(Config{PublicPath: dir, AssetURL: "https://example.com", NoHotFile: true})
	ctx := context.Background()
	entries := []string{"resources/js/Pages/Auth/Login.vue"}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := v.Tags(ctx, entries); err != nil {
			b.Fatal(err)
		}
	}
}

func TestFakeInstallsDefault(t *testing.T) {
	prev := Default()
	t.Run("faked", func(t *testing.T) {
		f := Fake(t)
		if Default() != f || From(context.Background()) != f {
			t.Error("the fake is not the default")
		}
		h, err := f.Tags(context.Background(), []string{"resources/js/app.js"})
		eq(t, h, katana.HTML(""))
		eq(t, err, nil)
	})
	if Default() != prev {
		t.Error("the default was not put back when the test ended")
	}
}
