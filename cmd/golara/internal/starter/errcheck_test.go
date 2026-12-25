package starter

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A new application passes golangci-lint, whose errcheck linter reports a
// write whose error is dropped without a word: the skeleton writes the
// result of fmt.Fprint and friends to _ where it ignores it.
func TestTheSkeletonChecksItsWrites(t *testing.T) {
	err := filepath.WalkDir("skeleton", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, ".go.tmpl") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "fmt.Fprint") {
				t.Errorf("%s:%d: the error of %s is not checked", p, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
