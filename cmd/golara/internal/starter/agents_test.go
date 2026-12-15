package starter

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const testKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func TestAgentFilesDescribeTheApplication(t *testing.T) {
	for _, tc := range []struct {
		stack       string
		api         bool
		has, hasNot []string
		skills      []string
	}{
		{stack: "", has: []string{"Katana templates", "golara gen views"}, hasNot: []string{"bridge.Render", "auth.go"},
			skills: []string{"add-a-katana-view", "add-a-route-and-controller"}},
		{stack: "", api: true, has: []string{"a JSON API", "`api.go` (under `/api`)"}, hasNot: []string{"gen views", "bridge"},
			skills: []string{"add-a-route-and-controller"}},
		{stack: "katana", has: []string{"`auth.go`", "npm run build"}, hasNot: []string{"bridge.Render"},
			skills: []string{"add-a-katana-view"}},
		{stack: "react", has: []string{"Golara Bridge pages in React", "bridge.Render", "resources/js/Pages"}, hasNot: []string{"Katana templates (`*.katana.html`)"},
			skills: []string{"add-a-bridge-page"}},
		{stack: "svelte", has: []string{"Golara Bridge pages in Svelte"}, skills: []string{"add-a-bridge-page"}},
		{stack: "api", has: []string{"a JSON API"}, skills: []string{"add-a-route-and-controller"}},
	} {
		name := tc.stack
		if name == "" {
			name = "plain-web"
			if tc.api {
				name = "plain-api"
			}
		}
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "blog")
			if _, err := New(Options{Dir: dir, Key: testKey, Version: "v1.4.0", API: tc.api, AuthStack: tc.stack}); err != nil {
				t.Fatal(err)
			}
			got := tree(t, dir)
			agents := got["AGENTS.md"]
			for _, s := range tc.has {
				if !strings.Contains(agents, s) {
					t.Errorf("AGENTS.md has no %q", s)
				}
			}
			for _, s := range tc.hasNot {
				if strings.Contains(agents, s) {
					t.Errorf("AGENTS.md has %q", s)
				}
			}
			if !strings.Contains(got["CLAUDE.md"], "@AGENTS.md") {
				t.Error("CLAUDE.md does not import AGENTS.md")
			}
			for _, s := range tc.skills {
				if _, ok := got[".agents/skills/"+s+"/SKILL.md"]; !ok {
					t.Errorf("no skill %s", s)
				}
			}
			if tc.stack == "react" || tc.stack == "svelte" {
				if _, ok := got[".agents/skills/add-a-katana-view/SKILL.md"]; ok {
					t.Error("a Bridge application has the Katana view skill")
				}
			}
		})
	}
}

// Each skill is a SKILL.md whose front matter names its directory and
// describes when to use it; it renders without template residue.
func TestSkillsAreWellFormed(t *testing.T) {
	front := regexp.MustCompile(`(?s)\A---\nname: ([a-z0-9-]+)\ndescription: (.+?)\n---\n`)
	for _, stack := range []string{"", "katana", "react", "vue", "svelte", "api"} {
		dir := filepath.Join(t.TempDir(), "blog")
		if _, err := New(Options{Dir: dir, Key: testKey, Version: "v1.4.0", AuthStack: stack}); err != nil {
			t.Fatal(err)
		}
		for name, body := range tree(t, dir) {
			if !strings.HasPrefix(name, ".agents/") && name != "AGENTS.md" && name != "CLAUDE.md" {
				continue
			}
			if strings.Contains(body, "[[") || strings.Contains(body, "]]") {
				t.Errorf("%s (%s): template residue", name, stack)
			}
			if !strings.HasPrefix(name, ".agents/") {
				continue
			}
			m := front.FindStringSubmatch(body)
			if m == nil {
				t.Errorf("%s (%s): no front matter with name and description", name, stack)
				continue
			}
			if want := path.Base(path.Dir(name)); m[1] != want {
				t.Errorf("%s: name %q, want %q", name, m[1], want)
			}
		}
	}
}

func TestNoAgents(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blog")
	if _, err := New(Options{Dir: dir, Key: testKey, Version: "v1.4.0", NoAgents: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallAuth(AuthOptions{Dir: dir, Stack: "react"}); err != nil {
		t.Fatal(err)
	}
	for name := range tree(t, dir) {
		if strings.HasPrefix(name, ".agents/") || name == "AGENTS.md" || name == "CLAUDE.md" {
			t.Errorf("an application made with --no-agents got %s", name)
		}
	}
}

// A skill the developer changed stays when the stack has no use for it.
func TestInstallAuthKeepsAnEditedSkill(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blog")
	if _, err := New(Options{Dir: dir, Key: testKey, Version: "v1.4.0"}); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(dir, ".agents", "skills", "add-a-katana-view", "SKILL.md")
	b, err := os.ReadFile(skill)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, append(b, "\nOur own notes.\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := InstallAuth(AuthOptions{Dir: dir, Stack: "vue"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Removed) != 0 {
		t.Errorf("removed %v", r.Removed)
	}
	if _, err := os.Stat(skill); err != nil {
		t.Error("the edited skill was removed")
	}

	// Unchanged, it goes.
	dir = filepath.Join(t.TempDir(), "shop")
	if _, err := New(Options{Dir: dir, Key: testKey, Version: "v1.4.0"}); err != nil {
		t.Fatal(err)
	}
	if r, err = InstallAuth(AuthOptions{Dir: dir, Stack: "vue"}); err != nil {
		t.Fatal(err)
	}
	if len(r.Removed) != 1 || r.Removed[0] != ".agents/skills/add-a-katana-view/SKILL.md" {
		t.Errorf("removed %v", r.Removed)
	}
	if _, err := os.Stat(filepath.Dir(filepath.Join(dir, ".agents", "skills", "add-a-katana-view", "SKILL.md"))); err == nil {
		t.Error("the empty skill directory is left")
	}
}
