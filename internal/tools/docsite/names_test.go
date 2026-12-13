package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckNamesFindsWrongNames(t *testing.T) {
	src := "# T\n\nUse `routing.Bind` and `routing.New`, `http.Ctx.JSON`, `http.Ctx.Nope`,\n`middleware.RateLimited`, `gtest.Fake*`, `foo/routing.Bind`, `config.Configure`.\n\n```go\nrouting.Bind()\n```\n\n`strata.Missing` <!-- names:ignore strata.Missing -->\n"
	s := &Site{Pages: map[string]*Page{"t.md": {Path: "t.md", Src: []byte(src)}}}
	var got []string
	for _, err := range s.CheckNames(filepath.Join("..", "..", "..")) {
		got = append(got, err.Error())
	}
	want := []string{"t.md:3: `routing.Bind`", "t.md:3: `http.Ctx.Nope`"}
	if len(got) != len(want) {
		t.Fatalf("got %d errors: %q", len(got), got)
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("error %d = %q, want prefix %q", i, got[i], w)
		}
	}
}
