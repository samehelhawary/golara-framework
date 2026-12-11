// Command docsite builds and checks the Golara documentation site.
//
//	go run ./internal/tools/docsite build [-o site/public]
//	go run ./internal/tools/docsite check
//
// The pages are the Markdown files under site/content; site/nav.txt orders
// them into the sidebar. build renders them to static HTML; check reports
// broken internal links and anchors and pages missing from the
// navigation. The test TestGoSnippetsCompile compiles every ```go block
// (see Snippet for the fence options).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: docsite build [-o dir] | check")
		os.Exit(2)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	root := fs.String("site", "site", "the site directory (content/ and nav.txt)")
	out := fs.String("o", filepath.Join("site", "public"), "the output directory (build)")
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
		errs := s.Check()
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, e)
		}
		if len(errs) > 0 {
			os.Exit(1)
		}
		fmt.Printf("%d pages, links ok\n", len(s.Pages))
	default:
		fmt.Fprintln(os.Stderr, "unknown command", os.Args[1])
		os.Exit(2)
	}
}
