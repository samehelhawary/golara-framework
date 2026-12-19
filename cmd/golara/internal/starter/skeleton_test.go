package starter

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// foundation.VersionOverride is empty in a normal build; templates must
// show foundation.FrameworkVersion() instead.
var versionVarRe = regexp.MustCompile(`foundation\.Version(Override)?\b[^(]`)

// The version already starts with "v" (v0.9.1) or is "(devel)", so a
// template must not print a "v" of its own before it.
var vPrefixRe = regexp.MustCompile(`v\{\{-? *version\(\)`)

func TestSkeletonShowsFrameworkVersion(t *testing.T) {
	err := fs.WalkDir(skeleton, "skeleton", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := skeleton.ReadFile(path)
		if err != nil {
			return err
		}
		if versionVarRe.Match(b) {
			t.Errorf("%s reads the version override; use foundation.FrameworkVersion()", path)
		}
		if vPrefixRe.Match(b) {
			t.Errorf("%s prints a \"v\" before version(), which already has one", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// sourceNamesRe matches the names of the source framework and its
// components, which generated applications do not carry: their comments
// say "the source framework".
var sourceNamesRe = regexp.MustCompile(`(?i)laravel|eloquent|blade|artisan|breeze|illuminate`)

func TestSkeletonDoesNotNameTheSourceFramework(t *testing.T) {
	err := fs.WalkDir(skeleton, "skeleton", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, ".sqlite") {
			return err
		}
		b, err := skeleton.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if m := sourceNamesRe.FindString(line); m != "" {
				t.Errorf("%s:%d names %q: %s", path, i+1, m, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// .env.testing is committed with the application: its key must not be
// the private key of .env.
func TestTheTestEnvironmentHasItsOwnKey(t *testing.T) {
	key := "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	for _, testKey := range []string{"", key} {
		dir := filepath.Join(t.TempDir(), "blog")
		if _, err := New(Options{Dir: dir, Key: key, TestKey: testKey, Version: "v1.5.0"}); err != nil {
			t.Fatal(err)
		}
		got := tree(t, dir)
		testing := envValue(got[".env.testing"], "APP_KEY")
		if envValue(got[".env"], "APP_KEY") != key {
			t.Fatalf(".env has APP_KEY %q, want %q", envValue(got[".env"], "APP_KEY"), key)
		}
		if testing == key || !strings.HasPrefix(testing, "base64:") || len(testing) != len(key) {
			t.Errorf("TestKey %q: .env.testing has APP_KEY %q, the key of .env or not a key", testKey, testing)
		}
	}
}

// With contrib/otel added, a test that traces waits for a collector when
// its application shuts down, and fails.
func TestTheTestEnvironmentSendsNoTraces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blog")
	if _, err := New(Options{Dir: dir, Version: "v1.5.0"}); err != nil {
		t.Fatal(err)
	}
	got := tree(t, dir)
	if v := envValue(got[".env.testing"], "OTEL_SDK_DISABLED"); v != "true" {
		t.Errorf(".env.testing has OTEL_SDK_DISABLED=%q, want true", v)
	}
	if v := envValue(got[".env"], "OTEL_SDK_DISABLED"); v != "" {
		t.Errorf(".env has OTEL_SDK_DISABLED=%q: tracing must work in development", v)
	}
}

func envValue(env, name string) string {
	for _, line := range strings.Split(env, "\n") {
		if v, ok := strings.CutPrefix(line, name+"="); ok {
			return v
		}
	}
	return ""
}
