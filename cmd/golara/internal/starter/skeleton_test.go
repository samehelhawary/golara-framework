package starter

import (
	"io/fs"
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
