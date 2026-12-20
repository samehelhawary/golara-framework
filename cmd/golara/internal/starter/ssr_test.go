package starter

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBridgeStacksRenderOnTheServer(t *testing.T) {
	key := "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	for _, s := range Stacks {
		if s.API {
			continue
		}
		t.Run(s.Name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "blog")
			if _, err := New(Options{Dir: dir, Key: key, Version: "v1.5.0", AuthStack: s.Name}); err != nil {
				t.Fatal(err)
			}
			got := tree(t, dir)
			entry := "resources/js/ssr.js"
			if s.Name == "react" {
				entry = "resources/js/ssr.jsx"
			}
			_, hasEntry := got[entry]
			ssr := hasEntry || strings.Contains(got[".env"], "BRIDGE_SSR")
			if !s.Bridge {
				if ssr {
					t.Error("a stack without Bridge pages mentions server-side rendering")
				}
				return
			}
			if !hasEntry || !strings.Contains(got[entry], "createServer(") {
				t.Errorf("no server-side rendering entry %s", entry)
			}
			if !strings.Contains(got["package.json"], `"build": "vite build && vite build --ssr"`) ||
				!strings.Contains(got["vite.config.js"], "ssr: '"+entry+"'") {
				t.Errorf("the build does not write the bundle:\n%s\n%s", got["package.json"], got["vite.config.js"])
			}
			if !strings.Contains(got["resources/views/app.katana.html"], "{!! ssrBody !!}</div>") {
				t.Errorf("the root view does not print the rendered page:\n%s", got["resources/views/app.katana.html"])
			}
			// React's plugin throws "can't detect preamble" under the dev
			// server without it; the other stacks must not load it.
			if refresh := strings.Contains(got["resources/views/app.katana.html"], "@viteReactRefresh\n@vite("); refresh != (s.Name == "react") {
				t.Errorf("React Refresh preamble = %v:\n%s", refresh, got["resources/views/app.katana.html"])
			}
			if !strings.Contains(got[".gitignore"], "\n/bootstrap/ssr\n") {
				t.Errorf(".gitignore:\n%s", got[".gitignore"])
			}
			for _, env := range []string{".env", ".env.example"} {
				if !strings.Contains(got[env], "\nVITE_APP_NAME=\"${APP_NAME}\"\nBRIDGE_SSR_ENABLED=false\n") {
					t.Errorf("%s:\n%s", env, got[env])
				}
			}
		})
	}
}

// A Katana application can get Bridge pages later; their server-side
// bundle must not end up in its repository.
func TestKatanaStackIgnoresTheSSRBundle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blog")
	if _, err := New(Options{Dir: dir, Version: "v1.5.0", AuthStack: "katana"}); err != nil {
		t.Fatal(err)
	}
	if got := tree(t, dir)[".gitignore"]; !strings.Contains(got, "\n/bootstrap/ssr\n") {
		t.Errorf(".gitignore:\n%s", got)
	}
}

func TestInstallBridgeStackAddsSSRSettings(t *testing.T) {
	key := "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	root := t.TempDir()
	app, want := filepath.Join(root, "app", "blog"), filepath.Join(root, "want", "blog")
	if _, err := New(Options{Dir: app, Key: key, Version: "v1.5.0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Dir: want, Key: key, Version: "v1.5.0", AuthStack: "vue"}); err != nil {
		t.Fatal(err)
	}
	if r, err := InstallAuth(AuthOptions{Dir: app, Stack: "vue"}); err != nil || len(r.Conflicts) != 0 {
		t.Fatalf("conflicts %v, err %v", r.Conflicts, err)
	}
	got, w := tree(t, app), tree(t, want)
	for _, name := range []string{".env", ".env.example", ".gitignore", "resources/js/ssr.js", "vite.config.js", "package.json"} {
		if got[name] != w[name] {
			t.Errorf("%s differs from golara new --auth=vue:\n%s\nwant:\n%s", name, got[name], w[name])
		}
	}
}
