package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTutorialActions(t *testing.T) {
	src := strings.Join([]string{
		"# T", "",
		"Marked `<!-- tutorial-step -->` in prose is not a marker.", "",
		"<!-- tutorial-step -->", "```sh", "golara new blog --auth", "cd blog", "curl -X POST http://localhost:8000/x \\", "  -d '{\"a\": 1}'", "```", "",
		"<!-- tutorial-step", "go run ./cmd/app queue:work --stop-when-empty", "-->", "```sh", "go run ./cmd/app queue:work", "```", "",
		"<!-- tutorial-file app/models/*_post.go -->", "```go ignore", "package models", "```", "",
		"<!-- tutorial-patch routes/web.go", "<<<<", "\tAuth(r)", "====", "\tr.Get(\"/\", home)", "\tAuth(r)", ">>>>", "-->", "```go ignore", "\tr.Get(\"/\", home)", "```", "",
		"```sh", "not a step", "```", "",
	}, "\n")
	got, err := TutorialActions(&Page{Path: "t.md", Src: []byte(src)})
	if err != nil {
		t.Fatal(err)
	}
	want := []TutorialAction{
		{Kind: "step", Line: 5, Lines: []string{"golara new blog --auth", "cd blog", `curl -X POST http://localhost:8000/x -d '{"a": 1}'`}},
		{Kind: "step", Line: 13, Lines: []string{"go run ./cmd/app queue:work --stop-when-empty"}},
		{Kind: "file", Line: 20, Path: "app/models/*_post.go", Content: "package models\n"},
		{Kind: "patch", Line: 25, Path: "routes/web.go", Hunks: [][2]string{{"\tAuth(r)", "\tr.Get(\"/\", home)\n\tAuth(r)"}}, Visible: "\tr.Get(\"/\", home)"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("actions:\n got %#v\nwant %#v", got, want)
	}

	more, err := TutorialActions(&Page{Path: "u.md", Src: []byte("<!-- tutorial-continues tutorial.md -->\n\n```sh\nnot a step\n```\n\n<!-- tutorial-step needs=docker -->\n```sh\ndocker build .\n```\n")})
	if err != nil {
		t.Fatal(err)
	}
	wantMore := []TutorialAction{
		{Kind: "continues", Line: 1, Path: "tutorial.md"},
		{Kind: "step", Line: 7, Needs: "docker", Lines: []string{"docker build ."}},
	}
	if !reflect.DeepEqual(more, wantMore) {
		t.Errorf("actions:\n got %#v\nwant %#v", more, wantMore)
	}

	for _, bad := range []string{
		"<!-- tutorial-step needs=java -->\n```sh\nx\n```\n",
		"<!-- tutorial-continues -->\n",
		"<!-- tutorial-step -->\n\ntext\n",
		"<!-- tutorial-file a.go -->\n\ntext\n",
		"<!-- tutorial-patch a.go\n<<<<\nx\n-->\n",
		"<!-- tutorial-patch a.go\n",
	} {
		if _, err := TutorialActions(&Page{Path: "t.md", Src: []byte(bad)}); err == nil {
			t.Errorf("no error for %q", bad)
		}
	}
}

func TestTutorialPatchAndWords(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("one\r\ntwo\r\ntwo\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &tutorialRun{TutorialRunner: &TutorialRunner{}, cwd: dir}
	ok := TutorialAction{Path: "a.go", Hunks: [][2]string{{"one", "uno"}, {"", "three"}}, Visible: "uno\n// ...\nthree"}
	if err := r.patch(ok); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(b) != "uno\ntwo\ntwo\nthree\n" {
		t.Errorf("patched file = %q", b)
	}
	for name, a := range map[string]TutorialAction{
		"old text twice":  {Path: "a.go", Hunks: [][2]string{{"two", "x"}}},
		"old text absent": {Path: "a.go", Hunks: [][2]string{{"nine", "x"}}},
		"shown line":      {Path: "a.go", Hunks: [][2]string{{"uno", "x"}}, Visible: "y"},
		"no file":         {Path: "b.go", Hunks: [][2]string{{"", "x"}}},
		"glob":            {Path: "*.txt", Hunks: [][2]string{{"", "x"}}},
	} {
		if err := r.patch(a); err == nil {
			t.Errorf("%s: no error", name)
		}
	}

	words, err := shellWords(`A=1 curl -H "Content-Type: application/json" -d '{"a":"b c"}' x`)
	want := []string{"A=1", "curl", "-H", "Content-Type: application/json", "-d", `{"a":"b c"}`, "x"}
	if err != nil || !reflect.DeepEqual(words, want) {
		t.Errorf("shellWords = %q, %v", words, err)
	}
	if _, err := shellWords(`echo "open`); err == nil {
		t.Error("unclosed quote: no error")
	}
	if !endless([]string{"queue:work"}) || endless([]string{"queue:work", "--stop-when-empty"}) || endless([]string{"migrate"}) || !endless([]string{"schedule:work"}) {
		t.Error("endless")
	}
}

// TestTutorials replays the tutorial pages: each page's application is
// created from the page's own commands and listings, built and tested.
// It takes minutes, so it runs only when DOCSITE_TUTORIALS is set: to
// "all", or to a part of one page's path.
func TestTutorials(t *testing.T) {
	only := os.Getenv("DOCSITE_TUTORIALS")
	if only == "" {
		t.Skip("set DOCSITE_TUTORIALS=all to replay the tutorials")
	}
	if only == "all" {
		only = ""
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cli, err := BuildCLI(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	site := loadSite(t)
	for _, p := range site.Tutorials() {
		if !strings.Contains(p.Path, only) {
			continue
		}
		t.Run(p.Path, func(t *testing.T) {
			var log strings.Builder
			r := &TutorialRunner{Root: root, CLI: cli, Log: &log, Site: site}
			if err := r.Run(context.Background(), p, t.TempDir()); err != nil {
				t.Fatalf("%v\n\nlog:\n%s", err, log.String())
			}
		})
	}
}
