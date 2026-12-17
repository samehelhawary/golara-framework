package starter

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// socialFiles are files only social sign-in writes, in every stack.
var socialFiles = []string{
	"app/http/controllers/auth/social_controller.go",
	"app/models/social_account.go",
	"database/migrations/0001_01_01_000004_create_social_accounts_table.go",
	"tests/feature/auth/social_test.go",
}

func TestInstallSocialMatchesNewWithSocial(t *testing.T) {
	key := "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	testKey := "base64:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA="
	for _, s := range Stacks {
		if s.API {
			continue
		}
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
				app := filepath.Join(root, "app", "blog")
				want := filepath.Join(root, "want", "blog")
				// An application with the stack, which gets social sign-in later.
				if _, err := New(Options{Dir: app, Key: key, TestKey: testKey, Version: "v1.3.1", AuthStack: s.Name, Dark: dark}); err != nil {
					t.Fatal(err)
				}
				if _, err := New(Options{Dir: want, Key: key, TestKey: testKey, Version: "v1.3.1", AuthStack: s.Name, Dark: dark, Social: true}); err != nil {
					t.Fatal(err)
				}
				r, err := InstallAuth(AuthOptions{Dir: app, Stack: s.Name, Dark: dark, Social: true})
				if err != nil || len(r.Conflicts) != 0 {
					t.Fatalf("conflicts %v, err %v", r.Conflicts, err)
				}

				got, w := tree(t, app), tree(t, want)
				for name, wb := range w {
					if name == "README.md" {
						continue
					}
					if g, ok := got[name]; !ok {
						t.Errorf("missing %s", name)
					} else if g != wb {
						t.Errorf("%s differs from golara new --auth=%s --social", name, s.Name)
					}
				}
				for name := range got {
					if _, ok := w[name]; !ok {
						t.Errorf("extra file %s", name)
					}
				}

				for _, f := range socialFiles {
					if _, ok := got[f]; !ok {
						t.Errorf("no %s", f)
					}
				}
				if !strings.Contains(got["go.mod"], "require "+socialModule+" v1.3.1\n") ||
					!strings.Contains(got["bootstrap/providers.go"], "social.Provider{}") ||
					!strings.Contains(got["routes/auth.go"], `"/auth/{provider}/callback"`) {
					t.Errorf("go.mod, providers or routes lack social sign-in:\n%s\n%s", got["go.mod"], got["routes/auth.go"])
				}
				for _, env := range []string{".env", ".env.example"} {
					if !strings.Contains(got[env], "\nGITHUB_CLIENT_ID=\n") {
						t.Errorf("%s has no GITHUB_CLIENT_ID", env)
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
				// The pages show the buttons.
				buttons := map[string]string{
					"katana": "<x-social-buttons />", "plain": "social.Enabled()",
					"react": "<SocialButtons", "vue": "<SocialButtons", "svelte": "<SocialButtons",
				}[s.Name]
				for name, b := range got {
					if strings.Contains(strings.ToLower(name), "login") && frontendFile(name) && !strings.Contains(b, buttons) {
						t.Errorf("%s has no buttons (%s)", name, buttons)
					}
				}

				// A second run changes nothing.
				r, err = InstallAuth(AuthOptions{Dir: app, Stack: s.Name, Dark: dark, Social: true})
				if err != nil || len(r.Written) != 0 {
					t.Errorf("second run: written %v, err %v", r.Written, err)
				}
			})
		}
	}
}

func TestWithoutSocialNothingMentionsIt(t *testing.T) {
	for _, s := range Stacks {
		dir := filepath.Join(t.TempDir(), "blog")
		if _, err := New(Options{Dir: dir, Version: "v1.3.1", AuthStack: s.Name}); err != nil {
			t.Fatal(err)
		}
		for name, b := range tree(t, dir) {
			if strings.Contains(strings.ToLower(b), "social") || strings.Contains(name, "social") {
				t.Errorf("%s: %s mentions social sign-in", s.Name, name)
			}
		}
	}
}

func TestSocialNeedsPages(t *testing.T) {
	if _, err := New(Options{Dir: filepath.Join(t.TempDir(), "a"), Version: "v1.3.1", Social: true}); !errors.Is(err, ErrSocialStack) {
		t.Errorf("new --social without --auth: err = %v", err)
	}
	if _, err := New(Options{Dir: filepath.Join(t.TempDir(), "b"), Version: "v1.3.1", AuthStack: APIStack, Social: true}); !errors.Is(err, ErrSocialStack) {
		t.Errorf("new --auth=api --social: err = %v", err)
	}
	api := filepath.Join(t.TempDir(), "shop")
	if _, err := New(Options{Dir: api, Version: "v1.3.1", API: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallAuth(AuthOptions{Dir: api, Social: true}); !errors.Is(err, ErrSocialStack) {
		t.Errorf("auth:install --social in an API app: err = %v", err)
	}
}

func TestAddSocialModule(t *testing.T) {
	mod := "module shop\n\ngo 1.27\n\nrequire " + FrameworkModule + " v0.0.0\n\nreplace " + FrameworkModule + " => D:/src/golara/\n"
	got := string(addSocialModule([]byte(mod)))
	for _, want := range []string{
		"require " + socialModule + " v0.0.0\n",
		"replace " + socialModule + " => D:/src/golara/contrib/social\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if again := string(addSocialModule([]byte(got))); again != got {
		t.Errorf("a second call changed go.mod:\n%s", again)
	}
}

func TestAddEnvLines(t *testing.T) {
	got := string(addEnvLines([]byte("APP_NAME=x\nGITHUB_CLIENT_ID=abc"), socialEnv))
	want := "APP_NAME=x\nGITHUB_CLIENT_ID=abc\n\nGITHUB_CLIENT_SECRET=\nGOOGLE_CLIENT_ID=\nGOOGLE_CLIENT_SECRET=\n"
	if got != want {
		t.Errorf("got %q", got)
	}
	if again := string(addEnvLines([]byte(got), socialEnv)); again != got {
		t.Errorf("a second call changed .env: %q", again)
	}
}
