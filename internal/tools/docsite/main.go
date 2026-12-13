// Command docsite builds and checks the Golara documentation site.
//
//	go run ./internal/tools/docsite build [-o site/public]
//	go run ./internal/tools/docsite check
//	go run ./internal/tools/docsite tutorial [-only json-api] [-keep]
//
// The pages are the Markdown files under site/content; site/nav.txt orders
// them into the sidebar. build renders them to static HTML; check reports
// broken internal links and anchors, pages missing from the navigation
// and API names in prose that the framework does not export (see
// CheckNames). The test TestGoSnippetsCompile compiles every ```go block
// (see Snippet for the fence options). tutorial replays the tutorial
// pages: it creates each page's application from the page's own commands
// and listings (see TutorialRunner).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: docsite build [-o dir] | check | tutorial [-only text] [-keep]")
		os.Exit(2)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	root := fs.String("site", "site", "the site directory (content/ and nav.txt)")
	out := fs.String("o", filepath.Join("site", "public"), "the output directory (build)")
	module := fs.String("module", ".", "the framework checkout (check, tutorial)")
	only := fs.String("only", "", "replay only the pages whose path contains this (tutorial)")
	keep := fs.Bool("keep", false, "keep the applications the replay creates (tutorial)")
	_ = fs.Parse(os.Args[2:])
	s, err := Load(filepath.Join(*root, "content"), filepath.Join(*root, "nav.txt"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	switch os.Args[1] {
	case "build":
		if err := s.Build(*out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("built %d pages into %s\n", len(s.Pages), *out)
	case "check":
		errs := append(s.Check(), s.CheckNames(*module)...)
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, e)
		}
		if len(errs) > 0 {
			os.Exit(1)
		}
		fmt.Printf("%d pages, links and names ok\n", len(s.Pages))
	case "tutorial":
		if err := replay(s, *module, *only, *keep); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown command", os.Args[1])
		os.Exit(2)
	}
}

// replay runs the tutorial pages against the checkout in module.
func replay(s *Site, module, only string, keep bool) error {
	root, err := filepath.Abs(module)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "golara-tutorials-")
	if err != nil {
		return err
	}
	if keep {
		fmt.Println("applications are kept in", dir)
	} else {
		defer os.RemoveAll(dir)
	}
	cli, err := BuildCLI(root, dir)
	if err != nil {
		return err
	}
	r := &TutorialRunner{Root: root, CLI: cli, Log: os.Stdout, Site: s}
	n := 0
	for _, p := range s.Tutorials() {
		if !strings.Contains(p.Path, only) {
			continue
		}
		fmt.Println("==", p.Path)
		work := filepath.Join(dir, strings.NewReplacer("/", "-", ".md", "").Replace(p.Path))
		if err := os.Mkdir(work, 0o755); err != nil {
			return err
		}
		if err := r.Run(context.Background(), p, work); err != nil {
			return err
		}
		n++
	}
	fmt.Printf("%d tutorials replayed\n", n)
	return nil
}
