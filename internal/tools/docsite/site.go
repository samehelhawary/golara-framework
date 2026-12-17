package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

//go:embed page.html.tmpl
var pageTemplate string

// favicon is the site icon, written next to the pages.
//
//go:embed favicon.svg
var favicon []byte

// Section is one group of the sidebar.
type Section struct {
	Title string
	Group string // the group the section opens, "" when it continues one
	Pages []*Page
}

// Page is one Markdown file of the site.
type Page struct {
	Path  string // relative to the content directory, with "/", e.g. "basics/routing.md"
	Title string // the first "# " heading
	Src   []byte
}

// URL is the page's output path, relative to the site root.
func (p *Page) URL() string { return strings.TrimSuffix(p.Path, ".md") + ".html" }

// Site is the loaded content directory and its navigation.
type Site struct {
	Dir      string // the content directory
	Sections []Section
	Pages    map[string]*Page // by Path
}

// Load reads the navigation file nav and every Markdown file under dir.
// The navigation's lines are "= Group" (a heading over the sections that
// follow), "## Section" and "page.md"; blank lines and lines starting
// with "#" plus a space are comments.
func Load(dir, nav string) (*Site, error) {
	s := &Site{Dir: dir, Pages: map[string]*Page{}}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		s.Pages[rel] = &Page{Path: rel, Title: title(src, rel), Src: src}
		return nil
	})
	if err != nil {
		return nil, err
	}
	f, err := os.Open(nav)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	group := ""
	for line := 1; sc.Scan(); line++ {
		l := strings.TrimSpace(sc.Text())
		switch {
		case l == "" || strings.HasPrefix(l, "# "):
		case strings.HasPrefix(l, "= "):
			group = strings.TrimPrefix(l, "= ")
		case strings.HasPrefix(l, "## "):
			s.Sections = append(s.Sections, Section{Title: strings.TrimPrefix(l, "## "), Group: group})
			group = ""
		default:
			p, ok := s.Pages[l]
			if !ok {
				return nil, fmt.Errorf("%s:%d: no page %s", nav, line, l)
			}
			if len(s.Sections) == 0 {
				return nil, fmt.Errorf("%s:%d: page before the first section", nav, line)
			}
			sec := &s.Sections[len(s.Sections)-1]
			sec.Pages = append(sec.Pages, p)
		}
	}
	return s, sc.Err()
}

func title(src []byte, fallback string) string {
	for l := range strings.Lines(string(src)) {
		if t, ok := strings.CutPrefix(l, "# "); ok {
			return strings.TrimSpace(t)
		}
	}
	return fallback
}

func markdown() goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)
}

var mdLink = regexp.MustCompile(`^([^:#?]*\.md)(#.*)?$`)

// links returns the link destinations of a page and the heading IDs it
// defines.
func links(md goldmark.Markdown, p *Page) (dests []string, ids map[string]bool) {
	ids = map[string]bool{}
	doc := md.Parser().Parse(text.NewReader(p.Src))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			dests = append(dests, string(n.Destination))
		case *ast.Heading:
			if id, ok := n.AttributeString("id"); ok {
				ids[string(id.([]byte))] = true
			}
		}
		return ast.WalkContinue, nil
	})
	return dests, ids
}

// Check reports broken internal links and anchors, and pages missing
// from the navigation.
func (s *Site) Check() []error {
	md := markdown()
	ids := map[string]map[string]bool{}
	dests := map[string][]string{}
	for _, p := range s.sorted() {
		dests[p.Path], ids[p.Path] = links(md, p)
	}
	var errs []error
	for _, p := range s.sorted() {
		for _, d := range dests[p.Path] {
			if strings.Contains(d, "://") || strings.HasPrefix(d, "mailto:") {
				continue
			}
			target, anchor := p.Path, ""
			if m := mdLink.FindStringSubmatch(d); m != nil {
				target = path.Join(path.Dir(p.Path), m[1])
				anchor = strings.TrimPrefix(m[2], "#")
			} else if a, ok := strings.CutPrefix(d, "#"); ok {
				anchor = a
			} else {
				errs = append(errs, fmt.Errorf("%s: link %q is not a .md page or an anchor", p.Path, d))
				continue
			}
			if _, ok := s.Pages[target]; !ok {
				errs = append(errs, fmt.Errorf("%s: link %q: no page %s", p.Path, d, target))
				continue
			}
			if anchor != "" && !ids[target][anchor] {
				errs = append(errs, fmt.Errorf("%s: link %q: %s has no heading #%s", p.Path, d, target, anchor))
			}
		}
	}
	inNav := map[string]bool{}
	for _, sec := range s.Sections {
		for _, p := range sec.Pages {
			inNav[p.Path] = true
		}
	}
	for _, p := range s.sorted() {
		if !inNav[p.Path] && p.Path != "index.md" {
			errs = append(errs, fmt.Errorf("%s: not in the navigation", p.Path))
		}
	}
	if _, ok := s.Pages["index.md"]; !ok {
		errs = append(errs, errors.New("index.md is missing"))
	}
	return errs
}

func (s *Site) sorted() []*Page {
	ps := make([]*Page, 0, len(s.Pages))
	for _, p := range s.Pages {
		ps = append(ps, p)
	}
	slices.SortFunc(ps, func(a, b *Page) int { return strings.Compare(a.Path, b.Path) })
	return ps
}

type navLink struct {
	Title, Href string
	Current     bool
}

type navSection struct {
	Title, Group string
	Links        []navLink
}

// Build renders every page into out.
func (s *Site) Build(out string) error {
	md := markdown()
	tmpl, err := template.New("page").Parse(pageTemplate)
	if err != nil {
		return err
	}
	var index []searchEntry
	for _, p := range s.sorted() {
		index = append(index, searchEntries(md, p)...)
		var body bytes.Buffer
		src := mdLinks.ReplaceAllFunc(p.Src, func(m []byte) []byte {
			return bytes.Replace(m, []byte(".md"), []byte(".html"), 1)
		})
		if err := md.Convert(src, &body); err != nil {
			return fmt.Errorf("%s: %w", p.Path, err)
		}
		root := strings.Repeat("../", strings.Count(p.Path, "/"))
		var nav []navSection
		for _, sec := range s.Sections {
			ns := navSection{Title: sec.Title, Group: sec.Group}
			for _, q := range sec.Pages {
				ns.Links = append(ns.Links, navLink{Title: q.Title, Href: root + q.URL(), Current: q == p})
			}
			nav = append(nav, ns)
		}
		var page bytes.Buffer
		err := tmpl.Execute(&page, map[string]any{
			"Title": p.Title, "Root": root, "Nav": nav,
			"Body": template.HTML(body.String()), //nolint:gosec // the content is our own Markdown
		})
		if err != nil {
			return fmt.Errorf("%s: %w", p.Path, err)
		}
		dst := filepath.Join(out, filepath.FromSlash(p.URL()))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, page.Bytes(), 0o644); err != nil { //nolint:gosec // a public web page
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(out, "favicon.svg"), favicon, 0o644); err != nil { //nolint:gosec // a public file
		return err
	}
	data, err := json.Marshal(index)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "search-index.json"), data, 0o644) //nolint:gosec // a public file
}

// searchEntry is one section of a page in the search index: the text
// from a heading to the next.
type searchEntry struct {
	Page    string `json:"p"` // the page's title
	URL     string `json:"u"` // relative to the site root
	Heading string `json:"h,omitempty"`
	Anchor  string `json:"a,omitempty"`
	Text    string `json:"x"`
}

// searchEntries splits a page into sections at its headings and returns
// their plain text, code included and HTML blocks left out.
func searchEntries(md goldmark.Markdown, p *Page) []searchEntry {
	doc := md.Parser().Parse(text.NewReader(p.Src))
	cur := searchEntry{Page: p.Title, URL: p.URL()}
	var out []searchEntry
	var buf strings.Builder
	flush := func() {
		cur.Text = strings.Join(strings.Fields(buf.String()), " ")
		if cur.Text != "" || cur.Heading != "" {
			out = append(out, cur)
		}
		buf.Reset()
	}
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok {
			if h.Level == 1 {
				continue
			}
			flush()
			cur = searchEntry{Page: p.Title, URL: p.URL(), Heading: strings.TrimSpace(plainText(h, p.Src))}
			if id, ok := h.AttributeString("id"); ok {
				cur.Anchor = string(id.([]byte))
			}
			continue
		}
		if _, ok := n.(*ast.HTMLBlock); ok {
			continue
		}
		buf.WriteString(plainText(n, p.Src))
		buf.WriteByte(' ')
	}
	flush()
	return out
}

// plainText returns the text of a node and its descendants.
func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Text:
			b.Write(n.Segment.Value(src))
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(n.Value)
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			lines := n.Lines()
			for i := range lines.Len() {
				seg := lines.At(i)
				b.Write(seg.Value(src))
			}
			return ast.WalkSkipChildren, nil
		case *ast.RawHTML, *ast.HTMLBlock:
			return ast.WalkSkipChildren, nil
		}
		if n.Type() == ast.TypeBlock {
			b.WriteByte(' ') // keeps the words of adjacent blocks apart
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// mdLinks matches the destination of inline links to .md pages.
var mdLinks = regexp.MustCompile(`\]\([^):#?]*\.md[#)]`)
