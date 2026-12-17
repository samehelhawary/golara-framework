package starter

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// tree reads every file under dir, by slash path.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		files[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestInstallAuthMatchesNewWithAuth(t *testing.T) {
	key := "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	testKey := "base64:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA="
	for _, s := range Stacks {
		for _, dark := range []bool{false, true} {
			if dark && !s.Dark {
				continue
			}
			name := s.Name
			if dark {
				name += "-dark"
			}
			t.Run(name, func(t *testing.T) {
				root := t.TempDir()
				web := filepath.Join(root, "web", "blog")
				auth := filepath.Join(root, "auth", "blog")
				if _, err := New(Options{Dir: web, Key: key, TestKey: testKey, Version: "v1.3.1", API: s.API}); err != nil {
					t.Fatal(err)
				}
				if _, err := New(Options{Dir: auth, Key: key, TestKey: testKey, Version: "v1.3.1", AuthStack: s.Name, Dark: dark}); err != nil {
					t.Fatal(err)
				}
				r, err := InstallAuth(AuthOptions{Dir: web, Stack: s.Name, Dark: dark})
				if err != nil {
					t.Fatal(err)
				}
				// AGENTS.md describes the stack, so it changes; with Vite,
				// the test skill fakes the assets.
				wantReplaced := []string{"AGENTS.md", "routes/web.go"}
				if s.Node {
					wantReplaced = []string{".agents/skills/write-a-feature-test/SKILL.md", "AGENTS.md", "routes/web.go"}
				}
				if s.Bridge {
					// The welcome page becomes a Bridge page, and the
					// skills describe Bridge pages.
					wantReplaced = []string{
						".agents/skills/add-a-route-and-controller/SKILL.md", ".agents/skills/write-a-feature-test/SKILL.md",
						"AGENTS.md", "routes/web.go", "tests/feature/example_test.go",
					}
				}
				if s.API {
					wantReplaced = []string{
						".agents/skills/add-a-route-and-controller/SKILL.md", ".agents/skills/write-a-feature-test/SKILL.md",
						"app/providers/app_service_provider.go", "bootstrap/providers.go", "routes/api.go",
					}
				}
				if strings.Join(r.Replaced, " ") != strings.Join(wantReplaced, " ") || len(r.Conflicts) != 0 {
					t.Errorf("replaced %v, conflicts %v", r.Replaced, r.Conflicts)
				}
				if r.Stack.Name != s.Name || len(r.Written) < 10 {
					t.Errorf("stack %q, wrote only %v", r.Stack.Name, r.Written)
				}

				got, want := tree(t, web), tree(t, auth)
				for name, w := range want {
					if name == "README.md" { // it describes how the application was made
						continue
					}
					if g, ok := got[name]; !ok {
						t.Errorf("missing %s", name)
					} else if g != w {
						t.Errorf("%s differs from golara new --auth=%s", name, s.Name)
					}
				}
				for name := range got {
					if _, ok := want[name]; !ok {
						t.Errorf("extra file %s", name)
					}
				}

				hasDark := false
				for name, b := range got {
					if frontendFile(name) && strings.Contains(b, "dark:") {
						hasDark = true
					}
				}
				if hasDark != dark {
					t.Errorf("dark: classes present = %v, want %v", hasDark, dark)
				}
				ignore := got[".gitignore"]
				if strings.Contains(ignore, "/node_modules") != s.Node || strings.Count(ignore, "/node_modules") > 1 {
					t.Errorf(".gitignore for %s:\n%s", s.Name, ignore)
				}
				if _, ok := got["package.json"]; ok != s.Node {
					t.Errorf("package.json written = %v", ok)
				}
				if s.API != strings.Contains(got["go.mod"], "contrib/apitokens v1.3.1") ||
					s.API != strings.Contains(got[".env"], "\nFRONTEND_URL=") {
					t.Errorf("api stack %v: go.mod\n%s\n.env\n%s", s.API, got["go.mod"], got[".env"])
				}

				// A second run changes nothing.
				r, err = InstallAuth(AuthOptions{Dir: web, Stack: s.Name, Dark: dark})
				if err != nil || len(r.Written) != 0 || len(r.Unchanged) == 0 {
					t.Errorf("second run: written %v, unchanged %d, err %v", r.Written, len(r.Unchanged), err)
				}
			})
		}
	}
}

func TestStripDark(t *testing.T) {
	in := `<a class="block dark:bg-gray-800 text-sm dark:hover:text-white">x</a>` + "\n" +
		`<p class="dark:text-red-400">y</p>`
	want := `<a class="block text-sm">x</a>` + "\n" + `<p class="">y</p>`
	if got := string(stripDark([]byte(in))); got != want {
		t.Errorf("stripDark:\n got %s\nwant %s", got, want)
	}
}

func TestLookupStack(t *testing.T) {
	if s, err := LookupStack(DefaultStack); err != nil || !s.Node {
		t.Errorf("default stack: %+v, %v", s, err)
	}
	if _, err := LookupStack("nope"); err == nil || !strings.Contains(err.Error(), "katana") {
		t.Errorf("unknown stack: err = %v", err)
	}
}

func TestInstallAuthConflicts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blog")
	if _, err := New(Options{Dir: dir, Version: "v1.3.1"}); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(dir, "routes", "web.go")
	b, err := os.ReadFile(web)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(b), `.As("home")`, `.As("home")
	r.Get("/about", func(c *http.Ctx) error { return c.String(200, "about") })`, 1)
	if err := os.WriteFile(web, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}

	r, err := InstallAuth(AuthOptions{Dir: dir})
	if !errors.Is(err, ErrAuthConflict) || len(r.Conflicts) != 1 || r.Conflicts[0] != "routes/web.go" || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("err = %v, conflicts %v", err, r.Conflicts)
	}
	if _, err := os.Stat(filepath.Join(dir, "routes", "auth.go")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a file was written despite the conflict")
	}
	if b, _ := os.ReadFile(web); string(b) != edited {
		t.Error("routes/web.go was changed despite the conflict")
	}

	r, err = InstallAuth(AuthOptions{Dir: dir, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(web); !strings.Contains(string(b), "Auth(r)") || !slices.Contains(r.Replaced, "routes/web.go") {
		t.Errorf("--force did not overwrite routes/web.go: replaced %v", r.Replaced)
	}
}

func TestInstallAuthCRLFCheckout(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blog")
	if _, err := New(Options{Dir: dir, Version: "v1.3.1"}); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(dir, "routes", "web.go")
	b, _ := os.ReadFile(web)
	if err := os.WriteFile(web, []byte(strings.ReplaceAll(string(b), "\n", "\r\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	if r, err := InstallAuth(AuthOptions{Dir: dir}); err != nil || !slices.Contains(r.Replaced, "routes/web.go") {
		t.Errorf("a CRLF copy of the starter's routes/web.go: replaced %v, err %v", r.Replaced, err)
	}
}

func TestInstallAuthRefuses(t *testing.T) {
	api := filepath.Join(t.TempDir(), "shop")
	if _, err := New(Options{Dir: api, Version: "v1.3.1", API: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallAuth(AuthOptions{Dir: api, Stack: "katana"}); !errors.Is(err, ErrAuthAPI) {
		t.Errorf("API app, katana: err = %v", err)
	}
	web := filepath.Join(t.TempDir(), "blog")
	if _, err := New(Options{Dir: web, Version: "v1.3.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallAuth(AuthOptions{Dir: web, Stack: APIStack}); !errors.Is(err, ErrAuthWeb) {
		t.Errorf("web app, api: err = %v", err)
	}
	if _, err := New(Options{Dir: filepath.Join(t.TempDir(), "x"), API: true, AuthStack: "plain"}); !errors.Is(err, ErrAPIAuth) {
		t.Errorf("new --api --auth=plain: err = %v", err)
	}
	if _, err := InstallAuth(AuthOptions{Dir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Errorf("no go.mod: err = %v", err)
	}
}

func TestInstallAuthDefaultsToTheAPIStack(t *testing.T) {
	api := filepath.Join(t.TempDir(), "shop")
	if _, err := New(Options{Dir: api, Version: "v1.3.1", API: true}); err != nil {
		t.Fatal(err)
	}
	r, err := InstallAuth(AuthOptions{Dir: api})
	if err != nil || r.Stack.Name != APIStack {
		t.Errorf("stack %q, err %v", r.Stack.Name, err)
	}
}

func TestAddTokensModule(t *testing.T) {
	mod := "module shop\n\ngo 1.27\n\nrequire " + FrameworkModule + " v0.0.0\n\nreplace " + FrameworkModule + " => D:/src/golara\n"
	got := string(addTokensModule([]byte(mod)))
	for _, want := range []string{
		"require " + tokensModule + " v0.0.0\n",
		"replace " + tokensModule + " => D:/src/golara/contrib/apitokens\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if again := string(addTokensModule([]byte(got))); again != got {
		t.Errorf("a second call changed go.mod:\n%s", again)
	}
	tidied := "module shop\n\ngo 1.27\n\nrequire (\n\t" + FrameworkModule + " v1.4.0\n\tgithub.com/x/y v1.0.0\n)\n"
	if got := string(addTokensModule([]byte(tidied))); !strings.Contains(got, "require "+tokensModule+" v1.4.0\n") || strings.Contains(got, "replace") {
		t.Errorf("tidied go.mod:\n%s", got)
	}
}

func TestAddEnv(t *testing.T) {
	if got := string(addEnv([]byte("APP_NAME=x"), frontendEnv)); got != "APP_NAME=x\n\n"+frontendEnv+"\n" {
		t.Errorf("got %q", got)
	}
	have := "FRONTEND_URL=https://app.example.com\n"
	if got := string(addEnv([]byte(have), frontendEnv)); got != have {
		t.Errorf("an existing FRONTEND_URL was changed: %q", got)
	}
}

// frontendFile reports whether name is a view or a frontend component,
// which carries the dark mode classes.
func frontendFile(name string) bool {
	for _, ext := range []string{".html", ".jsx", ".vue", ".svelte"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}
