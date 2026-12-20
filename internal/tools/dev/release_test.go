package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestMissingTags(t *testing.T) {
	refs := "aaa\trefs/tags/v1.7.3\n" +
		"bbb\trefs/tags/v1.7.3^{}\n" +
		"ccc\trefs/tags/contrib/social/v1.5.0\n" +
		"ddd\trefs/tags/contrib/aws/v1.7.3\n"
	mods := []string{".", filepath.Join("contrib", "aws"), filepath.Join("contrib", "social")}
	if got := missingTags(refs, mods, "v1.7.3"); !slices.Equal(got, []string{"contrib/social/v1.7.3"}) {
		t.Errorf("v1.7.3: missing %v", got)
	}
	if got := missingTags(refs, mods[:2], "v1.7.3"); got != nil {
		t.Errorf("all released: missing %v", got)
	}
	if got := missingTags(refs, mods, "v1.7"); len(got) != 3 {
		t.Errorf("a prefix of a version must not count: missing %v", got)
	}
}

func TestReleaseCheckNeedsAVersion(t *testing.T) {
	if err := releaseCheck([]string{"-version", "latest"}); err == nil {
		t.Error("no error for -version latest")
	}
}
