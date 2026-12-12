package vite

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
)

func defaultFonts() o {
	return o{
		{"version", 1},
		{"style", o{
			{"file", "assets/fonts-abc123.css"},
			{"familyStyles", o{{"sans", "@font-face { font-family: 'Inter'; }"}}},
			{"variables", o{{"sans", `--font-sans: "Inter";`}}},
		}},
		{"preloads", []o{preload("sans", "Inter", "file", "assets/inter-400.woff2")}},
		{"families", o{{"sans", o{{"family", "Inter"}, {"variable", "--font-sans"}}}}},
	}
}

func defaultHotFonts() o {
	css := "@font-face { font-family: 'Inter'; src: url('http://localhost:3000/fonts/inter.woff2'); }"
	return o{
		{"version", 1},
		{"style", o{{"inline", css}, {"familyStyles", o{{"sans", css}}}, {"variables", o{{"sans", `--font-sans: "Inter";`}}}}},
		{"preloads", []o{preload("sans", "Inter", "url", "http://localhost:3000/__laravel_vite_plugin__/fonts/inter.woff2")}},
		{"families", o{{"sans", o{{"family", "Inter"}, {"variable", "--font-sans"}}}}},
	}
}

func preload(alias, family, key, file string) o {
	return o{{"alias", alias}, {"family", family}, {"weight", 400}, {"style", "normal"}, {key, file}, {"as", "font"}, {"type", "font/woff2"}, {"crossorigin", "anonymous"}}
}

func (e *env) fontsManifest(m any, dir string) {
	e.t.Helper()
	b, err := json.MarshalIndent(m, "", "    ")
	if err != nil {
		e.t.Fatal(err)
	}
	e.write(dir+"/fonts-manifest.json", b)
}

func (e *env) hotFonts(m any, dir string) {
	e.t.Helper()
	b, err := json.MarshalIndent(m, "", "    ")
	if err != nil {
		e.t.Fatal(err)
	}
	e.write(dir+"/fonts-manifest.dev.json", b)
}

func fonts(ctx context.Context, t *testing.T, v *Vite, aliases ...string) string {
	t.Helper()
	h, err := v.Fonts(ctx, aliases...)
	if err != nil {
		t.Fatal(err)
	}
	return string(h)
}

func fontsErr(t *testing.T, v *Vite, want string, aliases ...string) {
	t.Helper()
	_, err := v.Fonts(context.Background(), aliases...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func has(t *testing.T, s string, yes []string, no []string) {
	t.Helper()
	for _, y := range yes {
		if !strings.Contains(s, y) {
			t.Errorf("missing %q in\n%s", y, s)
		}
	}
	for _, n := range no {
		if strings.Contains(s, n) {
			t.Errorf("unexpected %q in\n%s", n, s)
		}
	}
}

const interLink = `<link rel="preload" as="font" href="https://example.com/build/assets/inter-400.woff2" type="font/woff2" crossorigin="anonymous" />`

func TestFontsBuild(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	v := e.vite(Config{})
	// Source: FoundationViteFontsTest::testFontsReturnsEmptyStringWhenNoManifestExists
	eq(t, fonts(ctx, t, v), "")

	e.fontsManifest(defaultFonts(), "build")
	// Source: FoundationViteFontsTest::testMissingCssFileThrowsException
	fontsErr(t, v, "Unable to locate font CSS file")

	e.write("build/assets/fonts-abc123.css", []byte("@font-face { font-family: 'Inter'; src: url('../fonts/inter-400.woff2') format('woff2'); }"))
	// Source: FoundationViteFontsTest::testFontsRendersPreloadsAndStyleInBuildMode
	// Source: FoundationViteFontsTest::testFontsRendersPreloadsBeforeStyle
	// Source: FoundationViteFontsTest::testFontsPutsANewlineBetweenTheLastPreloadAndTheStyleBlock
	// Source: FoundationViteFontsTest::testFontsRendersStyleTagOnItsOwnLines
	eq(t, fonts(ctx, t, v), interLink+"\n<style>\n@font-face { font-family: 'Inter'; src: url('../fonts/inter-400.woff2') format('woff2'); }\n</style>")
	// Source: FoundationViteFontsTest::testFontsOutputIsDeterministic
	eq(t, fonts(ctx, t, v), fonts(ctx, t, v))

	// Source: FoundationViteFontsTest::testFontsRespectsCreateAssetPathsUsing
	cdn := e.vite(Config{AssetPath: func(p string) string { return "https://cdn.example.com/" + p }})
	has(t, fonts(ctx, t, cdn), []string{`href="https://cdn.example.com/build/assets/inter-400.woff2"`}, nil)

	// Source: FoundationViteFontsTest::testFontsAppliesCspNonceToStyleAndPreloads
	got := fonts(WithNonce(ctx, "n"), t, v)
	has(t, got, []string{`<style nonce="n">`, `crossorigin="anonymous" nonce="n" />`}, nil)

	// Source: FoundationViteFontsTest::testFontsRespectsUsePreloadTagAttributes
	// Source: FoundationViteFontsTest::testFontsPreloadCallbackReceivesStableSourceIdentifier
	var src string
	withAttrs := e.vite(Config{PreloadAttributes: []PreloadAttrsFunc{func(s, _ string, c Chunk, m *Manifest) (Attrs, bool) {
		src = s
		if c != nil || m != nil {
			t.Error("chunk or manifest for fonts")
		}
		return Attrs{{"data-turbo-track", "reload"}}, true
	}}})
	has(t, fonts(ctx, t, withAttrs), []string{`data-turbo-track="reload"`}, nil)
	eq(t, src, "fonts")

	// Source: FoundationViteFontsTest::testFontsRespectsPreloadTagAttributesReturningFalse
	none := e.vite(Config{PreloadAttributes: []PreloadAttrsFunc{func(string, string, Chunk, *Manifest) (Attrs, bool) { return nil, false }}})
	has(t, fonts(ctx, t, none), []string{"<style>"}, []string{"<link"})

	// Source: FoundationViteFontsTest::testFontsRecordsPreloadedAssets
	// Source: FoundationViteFontsTest::testFontsDoesNotDuplicatePreloadedAssets
	// Source: FoundationViteFontsTest::testFontsFlushClearsPreloadedAssetsButPreservesConfiguration
	pctx, p := WithPreloads(ctx)
	first, second := fonts(pctx, t, v), fonts(pctx, t, v)
	eq(t, strings.Count(first, "<link"), 1)
	eq(t, strings.Count(second, "<link"), 0)
	eq(t, p.All(), []PreloadedAsset{{URL: "https://example.com/build/assets/inter-400.woff2", Attributes: []string{`rel="preload"`, `as="font"`, `type="font/woff2"`, `crossorigin="anonymous"`}}})
	p.Flush()
	eq(t, strings.Count(fonts(pctx, t, v), "<link"), 1)

	// Source: FoundationViteFontsTest::testFontsAcceptsStringAlias
	has(t, fonts(ctx, t, v, "sans"), []string{"font-family: 'Inter'", "inter-400.woff2"}, nil)
}

// Source: FoundationViteFontsTest::testFontsRespectsCustomBuildDirectory
func TestFontsCustomBuildDirectory(t *testing.T) {
	e := newEnv(t)
	e.fontsManifest(defaultFonts(), "custom-build")
	e.write("custom-build/assets/fonts-abc123.css", []byte("@font-face { font-family: 'Inter'; }"))
	has(t, fonts(context.Background(), t, e.vite(Config{BuildDirectory: "custom-build"})),
		[]string{`href="https://example.com/custom-build/assets/inter-400.woff2"`}, nil)
	// A custom fonts manifest name.
	e.write("x/my-fonts.json", []byte(`{"version": 1, "families": [], "style": {"inline": "a"}}`))
	eq(t, fonts(context.Background(), t, e.vite(Config{BuildDirectory: "x", FontsManifestFilename: "my-fonts.json"})), "<style>\na\n</style>")
}

func TestFontsHot(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.hot("hot")
	v := e.vite(Config{})
	// Source: FoundationViteFontsTest::testFontsReturnsEmptyStringWhenHotFileExistsButNoHotManifest
	eq(t, fonts(ctx, t, v), "")
	// Source: FoundationViteFontsTest::testFontsRendersInHotMode
	e.hotFonts(defaultHotFonts(), ".")
	got := fonts(ctx, t, v)
	has(t, got, []string{
		`<link rel="preload" as="font" href="http://localhost:3000/__laravel_vite_plugin__/fonts/inter.woff2" type="font/woff2" crossorigin="anonymous" />`,
		"<style>\n@font-face { font-family: 'Inter'; src: url('http://localhost:3000/fonts/inter.woff2'); }\n</style>",
	}, nil)
	// Source: FoundationViteFontsTest::testMalformedPreloadEntryMissingUrlInHotModeThrowsException
	e.hotFonts(o{{"version", 1}, {"style", o{{"inline", ""}}}, {"preloads", []o{{{"alias", "sans"}, {"family", "Inter"}, {"as", "font"}}}}, {"families", o{{"sans", o{}}}}}, ".")
	fontsErr(t, v, "Font manifest preload entry [0] for alias [sans] is missing the [url] key.")

	// Source: FoundationViteFontsTest::testHotManifestPathDerivesFromHotFile
	e.hot("custom-hot-dir/hot")
	custom := e.vite(Config{HotFile: filepath.Join("custom-hot-dir", "hot")})
	// Source: FoundationViteFontsTest::testHotManifestNotFoundWithCustomHotFileReturnsEmpty
	eq(t, fonts(ctx, t, custom), "")
	e.hotFonts(o{{"version", 1}, {"style", o{{"inline", "@font-face { font-family: 'Inter'; }"}}}, {"preloads", []o{}}, {"families", o{{"sans", o{}}}}}, "custom-hot-dir")
	has(t, fonts(ctx, t, custom), []string{"font-family: 'Inter'"}, nil)
}

func TestFontsManifestErrors(t *testing.T) {
	e := newEnv(t)
	v := e.vite(Config{})
	// Source: FoundationViteFontsTest::testMalformedManifestThrowsException
	e.write("build/fonts-manifest.json", []byte("not-valid-json{"))
	fontsErr(t, v, "not valid JSON")

	for _, c := range []struct {
		name     string
		manifest any
		aliases  []string
		want     string
	}{
		// Source: FoundationViteFontsTest::testUnsupportedManifestVersionThrowsException
		{"version", o{{"version", 99}, {"families", []string{}}}, nil, "Unsupported font manifest version [99]. Supported versions: 1."},
		// Source: FoundationViteFontsTest::testMissingManifestVersionThrowsException
		{"no version", o{{"style", o{{"inline", ""}}}, {"families", []string{}}}, nil, "missing the [version] key"},
		// Source: FoundationViteFontsTest::testMissingFamiliesKeyThrowsException
		{"no families", o{{"version", 1}}, nil, "missing the [families] key"},
		// Source: FoundationViteFontsTest::testUnknownRequestedAliasThrowsException
		{"alias", o{{"version", 1}, {"style", o{{"inline", ""}}}, {"preloads", []o{}}, {"families", o{{"sans", o{}}, {"mono", o{}}}}}, []string{"display"},
			"Font alias [display] is not defined in the font manifest. Available aliases: sans, mono."},
		// Source: FoundationViteFontsTest::testMalformedPreloadEntryMissingAliasThrowsException
		{"preload alias", o{{"version", 1}, {"style", o{{"inline", ""}}}, {"preloads", []o{{{"family", "Inter"}, {"file", "a.woff2"}}}}, {"families", o{{"sans", o{}}}}}, nil,
			"preload entry [0] is missing the [alias] key"},
		// Source: FoundationViteFontsTest::testMalformedPreloadEntryMissingFileInBuildModeThrowsException
		{"preload file", o{{"version", 1}, {"style", o{{"inline", ""}}}, {"preloads", []o{{{"alias", "sans"}, {"family", "Inter"}}}}, {"families", o{{"sans", o{}}}}}, nil,
			"preload entry [0] for alias [sans] is missing the [file] key"},
		// Source: FoundationViteFontsTest::testFontsThrowsContractExceptionWhenStyleVariablesIsAString
		{"variables", o{{"version", 1}, {"style", o{{"familyStyles", o{{"sans", "x"}}}, {"variables", ":root {}"}}}, {"preloads", []o{}}, {"families", o{{"sans", o{}}}}}, []string{"sans"},
			"[style.variables] must be an object keyed by alias"},
		// Source: FoundationViteFontsTest::testFontsThrowsContractExceptionWhenStyleFamilyStylesIsAString
		{"familyStyles", o{{"version", 1}, {"style", o{{"familyStyles", "x"}, {"variables", o{}}}}, {"preloads", []o{}}, {"families", o{{"sans", o{}}}}}, []string{"sans"},
			"[style.familyStyles] must be an object keyed by alias"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.fontsManifest(c.manifest, "build")
			fontsErr(t, e.vite(Config{}), c.want, c.aliases...)
		})
	}
}

func TestFontsStyles(t *testing.T) {
	ctx := context.Background()
	families := o{{"sans", o{{"family", "Inter"}}}, {"mono", o{{"family", "JetBrains Mono"}}}, {"heading", o{{"family", "Playfair Display"}}}}
	pre := []o{preload("sans", "Inter", "file", "assets/inter-400.woff2"), preload("mono", "JetBrains Mono", "file", "assets/jb-400.woff2"), preload("heading", "Playfair Display", "file", "assets/playfair-400.woff2")}

	// Source: FoundationViteFontsTest::testFontsFiltersByMultipleAliases
	// Source: FoundationViteFontsTest::testFontsFilteredByAliasIncludesUtilityClass
	// Source: FoundationViteFontsTest::testFontsFiltersByAliasUsingManifestFamilyStyles
	e := newEnv(t)
	e.fontsManifest(o{{"version", 1}, {"style", o{
		{"file", "assets/fonts-abc123.css"},
		{"familyStyles", o{{"sans", "@font-face { font-family: \"Inter\"; }\n\n.font-sans {\n  font-family: var(--font-sans);\n}"}, {"mono", `@font-face { font-family: "JetBrains Mono"; }`}, {"heading", `@font-face { font-family: "Playfair Display"; }`}}},
		{"variables", o{{"sans", `--font-sans: "Inter";`}, {"mono", `--font-mono: "JetBrains Mono";`}, {"heading", `--font-heading: "Playfair Display";`}}},
	}}, {"preloads", pre}, {"families", families}}, "build")
	e.write("build/assets/fonts-abc123.css", []byte("full-css-not-used-during-filtering"))
	v := e.vite(Config{})
	got := fonts(ctx, t, v, "sans", "mono")
	has(t, got, []string{"inter-400.woff2", "jb-400.woff2", `font-family: "Inter"`, `font-family: "JetBrains Mono"`, ".font-sans", ":root {", "--font-sans:", "--font-mono:"},
		[]string{"playfair-400.woff2", "Playfair Display", "--font-heading:", "full-css-not-used-during-filtering"})
	eq(t, strings.Count(got, "\n<link"), 1)
	// Source: FoundationViteFontsTest::testFilterVariablesPreservesAliasOrder
	got = fonts(ctx, t, v, "heading", "sans")
	if strings.Index(got, "--font-heading:") > strings.Index(got, "--font-sans:") {
		t.Errorf("alias order: %s", got)
	}
	// Without aliases: the style file.
	has(t, fonts(ctx, t, v), []string{"full-css-not-used-during-filtering"}, nil)

	// Source: FoundationViteFontsTest::testFontsFilteredByAliasDoesNotThrowForMalformedPreloadOfOtherAlias
	e = newEnv(t)
	e.fontsManifest(o{{"version", 1}, {"style", o{{"inline", "x"}, {"familyStyles", o{{"sans", "s"}}}}}, {"preloads", []o{preload("sans", "Inter", "file", "assets/inter-400.woff2"), {{"alias", "mono"}}}}, {"families", families}}, "build")
	has(t, fonts(ctx, t, e.vite(Config{}), "sans"), []string{"inter-400.woff2"}, nil)

	// Source: FoundationViteFontsTest::testFontsWithNoPreloadsStillRendersStyle
	e = newEnv(t)
	e.fontsManifest(o{{"version", 1}, {"style", o{{"inline", "@font-face { font-family: 'Inter'; }"}}}, {"preloads", []o{}}, {"families", families}}, "build")
	eq(t, fonts(ctx, t, e.vite(Config{})), "<style>\n@font-face { font-family: 'Inter'; }\n</style>")

	// Source: FoundationViteFontsTest::testFontsWithNoStyleStillRendersPreloads
	// Source: FoundationViteFontsTest::testMultiplePreloadsRenderedForMultipleWeights
	// Source: FoundationViteFontsTest::testFontsRendersEachPreloadLinkOnItsOwnLine
	e = newEnv(t)
	e.fontsManifest(o{{"version", 1}, {"preloads", []o{preload("sans", "Inter", "file", "assets/inter-400.woff2"), preload("sans", "Inter", "file", "assets/inter-700.woff2")}}, {"families", families}}, "build")
	got = fonts(ctx, t, e.vite(Config{}))
	eq(t, strings.Count(got, "<link"), 2)
	has(t, got, []string{"/>\n<link", "inter-700.woff2"}, []string{"<style", "/><link"})

	// Source: FoundationViteFontsTest::testFontsDoesNotCheckVariablesShapeWhenNoAliasFilterIsGiven
	e = newEnv(t)
	e.fontsManifest(o{{"version", 1}, {"style", o{{"inline", "@font-face { font-family: 'Inter'; }"}, {"variables", "legacy-string-payload"}}}, {"preloads", []o{}}, {"families", families}}, "build")
	has(t, fonts(ctx, t, e.vite(Config{})), []string{"@font-face { font-family: 'Inter'; }"}, nil)

	// A style with neither inline nor file renders no style.
	e = newEnv(t)
	e.fontsManifest(o{{"version", 1}, {"style", o{}}, {"families", families}}, "build")
	eq(t, fonts(ctx, t, e.vite(Config{})), "")
}

func TestFilterVariables(t *testing.T) {
	vars := map[string]string{"sans": `--font-sans: "Inter";`, "mono": `--font-mono: "JetBrains Mono";`}
	// Source: FoundationViteFontsTest::testFilterVariablesEmitsOnlyRequestedAlias
	eq(t, filterVariables(vars, []string{"sans"}), ":root {\n  --font-sans: \"Inter\";\n}")
	// Source: FoundationViteFontsTest::testFilterVariablesSkipsUnknownAlias
	eq(t, filterVariables(vars, []string{"sans", "missing"}), ":root {\n  --font-sans: \"Inter\";\n}")
	// Source: FoundationViteFontsTest::testFilterVariablesEmptyAliasListProducesNoBlock
	eq(t, filterVariables(vars, nil), "")
	m, ok := stringMap([]byte(`{"a": "x", "b": 1}`))
	eq(t, ok, true)
	eq(t, m, map[string]string{"a": "x"})
	_, ok = stringMap([]byte(`{bad`))
	eq(t, ok, false)
	eq(t, objectKeys([]byte(`[1]`)), []string(nil))
	eq(t, objectKeys([]byte(`{"a": 1, "b": `)), []string{"a", "b"})
}

// Source: FoundationViteFontsTest::testWithoutViteFontsRendersNothingWhenManifestExists
func TestFontsFake(t *testing.T) {
	h, err := NewFake().Fonts(context.Background(), "sans")
	eq(t, string(h), "")
	eq(t, err, nil)
}

func TestFontsUtilityClassesAndAliases(t *testing.T) {
	ctx := context.Background()
	utility := "@font-face { font-family: \"Inter\"; }\n\n.font-sans {\n  font-family: var(--font-sans);\n}"
	families := o{{"sans", o{{"family", "Inter"}, {"variable", "--font-sans"}}}, {"heading", o{{"family", "Inter"}, {"variable", "--font-heading"}}}, {"mono", o{{"family", "JetBrains Mono"}}}}

	// Source: FoundationViteFontsTest::testFontsRendersUtilityClassInBuildMode
	// Source: FoundationViteFontsTest::testFontsRendersUtilityClassWithCustomAlias
	e := newEnv(t)
	e.fontsManifest(o{{"version", 1}, {"style", o{{"file", "assets/fonts-abc123.css"}, {"familyStyles", o{{"sans", utility}}}, {"variables", o{{"sans", `--font-sans: "Inter";`}}}}},
		{"preloads", []o{preload("sans", "Inter", "file", "assets/inter-400.woff2")}}, {"families", families}}, "build")
	e.write("build/assets/fonts-abc123.css", []byte("@font-face { font-family: \"Inter\"; }\n\n.font-sans { font-family: var(--font-sans); }"))
	has(t, fonts(ctx, t, e.vite(Config{})), []string{".font-sans", "font-family: var(--font-sans)"}, nil)

	// Source: FoundationViteFontsTest::testFontsRendersUtilityClassInHotMode
	e.hot("hot")
	e.hotFonts(o{{"version", 1}, {"style", o{{"inline", utility}}}, {"preloads", []o{preload("sans", "Inter", "url", "http://localhost:3000/f.woff2")}}, {"families", families}}, ".")
	has(t, fonts(ctx, t, e.vite(Config{})), []string{".font-sans", "font-family: var(--font-sans)", "http://localhost:3000/f.woff2"}, nil)

	// Source: FoundationViteFontsTest::testFontsFiltersByAliasWithSingleLineVariables
	// Source: FoundationViteFontsTest::testFontsDuplicateFamilyWithDifferentAliasesRenderIndependently
	e = newEnv(t)
	p700 := preload("heading", "Inter", "file", "assets/inter-700.woff2")
	e.fontsManifest(o{{"version", 1}, {"style", o{
		{"file", "assets/fonts-abc123.css"},
		{"familyStyles", o{{"sans", `@font-face { font-family: "Inter"; font-weight: 400; }`}, {"heading", `@font-face { font-family: "Inter"; font-weight: 700; }`}}},
		{"variables", o{{"sans", `--font-sans: "Inter", "Inter fallback";`}, {"mono", `--font-mono: "JetBrains Mono";`}}},
	}}, {"preloads", []o{preload("sans", "Inter", "file", "assets/inter-400.woff2"), p700}}, {"families", families}}, "build")
	e.write("build/assets/fonts-abc123.css", []byte("full-css"))
	has(t, fonts(ctx, t, e.vite(Config{}), "sans"), []string{"inter-400.woff2", "font-weight: 400", "--font-sans:"},
		[]string{"inter-700.woff2", "font-weight: 700", "--font-mono:", "full-css"})
}

func TestFontsWithoutVite(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.fontsManifest(defaultFonts(), "build")
	e.write("build/assets/fonts-abc123.css", []byte("@font-face { font-family: 'Inter'; }"))
	// Source: FoundationViteFontsTest::testWithoutViteFontsRendersNothingInHotMode
	// Source: FoundationViteFontsTest::testWithoutViteFontsDirectiveRendersNothing
	// Source: FoundationViteFontsTest::testWithViteRestoresFontsRendering
	old := defaultVite.Load()
	t.Cleanup(func() { defaultVite.Store(old) })
	SetDefault(NewFake())
	w := katana.NewWriter(ctx)
	if err := Fonts(w, "sans"); err != nil || w.String() != "" {
		t.Errorf("fake: %q %v", w.String(), err)
	}
	SetDefault(e.vite(Config{}))
	if err := Fonts(w); err != nil || !strings.Contains(w.String(), interLink) {
		t.Errorf("restored: %q %v", w.String(), err)
	}
	// Source: FoundationViteFontsTest::testFlushIsSafeWhenFontsWasNeverAccessed
	NewFake().Flush()
	_, p := WithPreloads(ctx)
	p.Flush()
	eq(t, p.Len(), 0)
}
