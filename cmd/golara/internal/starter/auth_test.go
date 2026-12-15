package starter

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
	root := t.TempDir()
	web := filepath.Join(root, "web", "blog")
	auth := filepath.Join(root, "auth", "blog")
	key := "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	if _, err := New(Options{Dir: web, Key: key, Version: "v1.3.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Dir: auth, Key: key, Version: "v1.3.1", Auth: true}); err != nil {
		t.Fatal(err)
	}
	r, err := InstallAuth(AuthOptions{Dir: web})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Replaced) != 1 || r.Replaced[0] != "routes/web.go" || len(r.Conflicts) != 0 {
		t.Errorf("replaced %v, conflicts %v", r.Replaced, r.Conflicts)
	}
	if len(r.Written) < 20 {
		t.Errorf("wrote only %v", r.Written)
	}

	got, want := tree(t, web), tree(t, auth)
	for name, w := range want {
		if name == "README.md" { // it describes how the application was made
			continue
		}
		if g, ok := got[name]; !ok {
			t.Errorf("missing %s", name)
		} else if g != w {
			t.Errorf("%s differs from golara new --auth", name)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("extra file %s", name)
		}
	}

	// A second run changes nothing.
	r, err = InstallAuth(AuthOptions{Dir: web})
	if err != nil || len(r.Written) != 0 || len(r.Unchanged) == 0 {
		t.Errorf("second run: written %v, unchanged %d, err %v", r.Written, len(r.Unchanged), err)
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
	if b, _ := os.ReadFile(web); !strings.Contains(string(b), "Auth(r)") || len(r.Replaced) != 1 {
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
	if r, err := InstallAuth(AuthOptions{Dir: dir}); err != nil || len(r.Replaced) != 1 {
		t.Errorf("a CRLF copy of the starter's routes/web.go: replaced %v, err %v", r.Replaced, err)
	}
}

func TestInstallAuthRefuses(t *testing.T) {
	api := filepath.Join(t.TempDir(), "shop")
	if _, err := New(Options{Dir: api, Version: "v1.3.1", API: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallAuth(AuthOptions{Dir: api}); !errors.Is(err, ErrAuthAPI) {
		t.Errorf("API app: err = %v", err)
	}
	if _, err := InstallAuth(AuthOptions{Dir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Errorf("no go.mod: err = %v", err)
	}
}
