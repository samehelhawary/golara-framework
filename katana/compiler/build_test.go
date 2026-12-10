package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Template type errors surface from go build at the template's line and
// column (the Phase 5 exit criterion), through the /*line*/ directives.
func TestBuildErrorsPointAtTemplates(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go build")
	}
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	// A package inside this module, so go build needs no module setup.
	dir, err := os.MkdirTemp("internal", "buildcheck-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	write(t, filepath.Join(dir, "pages", "show"+Suffix), "@props(title string, count int)\n<h1>{{ title }}</h1>\n@if(count > \"x\")\n<p>{{ title.Missing }}</p>\n@endif\n")
	write(t, filepath.Join(dir, "components", "alert"+Suffix), "@props(kind string)\n<div>{{ kind + 1 }}</div>\n")
	files, err := Generate(Options{Dir: dir, Package: "buildcheck", LineDirectives: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := WriteFiles(dir, files); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(gobin, "build", "./"+filepath.ToSlash(dir))
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("go build succeeded")
	}
	got := strings.ReplaceAll(string(out), `\`, "/")
	for _, want := range []string{
		`pages/show.katana.html:3:13: invalid operation: count > "x"`,
		`pages/show.katana.html:4:13: title.Missing undefined`,
		`components/alert.katana.html:2:9: invalid operation: kind \+ 1`,
	} {
		if !regexp.MustCompile(want).MatchString(got) {
			t.Errorf("go build output lacks %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "zz_") {
		t.Errorf("errors point at generated files:\n%s", got)
	}
}
