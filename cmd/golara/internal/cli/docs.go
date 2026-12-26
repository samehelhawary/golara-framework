package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/cmd/golara/internal/starter"
)

// findDocs returns the directory holding the framework's documentation
// (site/content and site/nav.txt), and the framework version it belongs
// to. It is replaceable in tests.
var findDocs = moduleDocs

func newDocsCmd() *cobra.Command {
	var search string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "docs [page]",
		Short: "Read the framework's documentation",
		Long: "docs prints the framework's documentation: the list of pages, one page as Markdown " +
			"(its path, such as basics/routing, or its last part, such as routing), or the pages " +
			"that match --search. In an application, the pages are those of the framework version " +
			"its go.mod requires, read from the Go module cache; elsewhere, those of this golara " +
			"version. Coding agents use it to read the docs of the version they write code for. " +
			"With --json it prints the same as JSON, with the file of each page, for editors.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, version, err := findDocs()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return docsJSON(out, dir, version, search, args)
			}
			switch {
			case search != "":
				return searchDocs(out, dir, search)
			case len(args) == 1:
				return printDoc(out, dir, args[0])
			default:
				return listDocs(out, dir, version)
			}
		},
	}
	cmd.Flags().StringVarP(&search, "search", "s", "", "list the pages that contain every word, with the matching lines")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON: the pages, a page, or the search results, each with its file")
	return cmd
}

// moduleDocs finds the docs of the framework module: the version the
// application in the working directory uses (go list -m follows its
// replace directives), or else the version of this golara binary,
// downloaded into the module cache.
func moduleDocs() (dir, version string, err error) {
	var out bytes.Buffer
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}\t{{.Version}}", starter.FrameworkModule)
	cmd.Stdout = &out
	if cmd.Run() == nil {
		if d, v, ok := strings.Cut(strings.TrimRight(out.String(), "\r\n"), "\t"); ok && d != "" && hasDocs(d) {
			if v == "" {
				v = "local checkout"
			}
			return d, v, nil
		}
	}
	version = currentInfo().Version
	if !strings.HasPrefix(version, "v") || strings.Contains(version, "+") {
		return "", "", errors.New("golara docs: run it in a Golara application, whose go.mod names the framework version; " +
			"this golara is a development build")
	}
	out.Reset()
	cmd = exec.Command("go", "mod", "download", "-json", starter.FrameworkModule+"@"+version)
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("golara docs: downloading %s@%s: %w", starter.FrameworkModule, version, err)
	}
	var m struct{ Dir string }
	if err := json.Unmarshal(out.Bytes(), &m); err != nil || !hasDocs(m.Dir) {
		return "", "", fmt.Errorf("golara docs: %s@%s has no documentation", starter.FrameworkModule, version)
	}
	return m.Dir, version, nil
}

func hasDocs(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "site", "content"))
	return err == nil && st.IsDir()
}

// docPage is one page: its name (the path under site/content without
// .md) and its title (the first "# " heading).
type docPage struct{ Name, Title string }

// docPages lists the pages in the order of the sidebar (site/nav.txt),
// then any page the sidebar leaves out, with the section of each.
func docPages(dir string) (pages []docPage, sections []string, err error) {
	content := filepath.Join(dir, "site", "content")
	seen := map[string]bool{}
	add := func(name, section string) {
		if seen[name] {
			return
		}
		seen[name] = true
		pages = append(pages, docPage{Name: name, Title: docTitle(filepath.Join(content, filepath.FromSlash(name)+".md"))})
		sections = append(sections, section)
	}
	if nav, err := os.ReadFile(filepath.Join(dir, "site", "nav.txt")); err == nil {
		group, section := "", ""
		sc := bufio.NewScanner(bytes.NewReader(nav))
		for sc.Scan() {
			l := strings.TrimSpace(sc.Text())
			switch {
			case l == "" || strings.HasPrefix(l, "# "):
			case strings.HasPrefix(l, "= "):
				group = strings.TrimPrefix(l, "= ")
			case strings.HasPrefix(l, "## "):
				section = strings.TrimPrefix(l, "## ")
				if group != "" {
					section = group + ": " + section
				}
			case strings.HasSuffix(l, ".md"):
				if _, err := os.Stat(filepath.Join(content, filepath.FromSlash(l))); err == nil {
					add(strings.TrimSuffix(l, ".md"), section)
				}
			}
		}
	}
	var rest []string
	err = filepath.WalkDir(content, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		rel, err := filepath.Rel(content, p)
		if err != nil {
			return err
		}
		if name := strings.TrimSuffix(filepath.ToSlash(rel), ".md"); !seen[name] {
			rest = append(rest, name)
		}
		return nil
	})
	sort.Strings(rest)
	for _, name := range rest {
		add(name, "Other pages")
	}
	return pages, sections, err
}

func docTitle(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if t, ok := strings.CutPrefix(sc.Text(), "# "); ok {
			return strings.TrimSpace(t)
		}
	}
	return ""
}

func listDocs(out io.Writer, dir, version string) error {
	pages, sections, err := docPages(dir)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Golara documentation (%s). Read a page with: golara docs <page>\n", version)
	width := 0
	for _, p := range pages {
		width = max(width, len(p.Name))
	}
	last := "\x00"
	for i, p := range pages {
		if sections[i] != last {
			last = sections[i]
			fmt.Fprintf(out, "\n%s\n", last)
		}
		fmt.Fprintf(out, "  %-*s  %s\n", width, p.Name, p.Title)
	}
	return nil
}

// lookupDoc finds a page by its name, with or without .md, or by the
// last part of its name when only one page has it.
func lookupDoc(dir, query string) (string, error) {
	q := strings.TrimSuffix(strings.Trim(filepath.ToSlash(query), "/"), ".md")
	q = strings.TrimPrefix(q, "site/content/")
	pages, _, err := docPages(dir)
	if err != nil {
		return "", err
	}
	var matches []string
	for _, p := range pages {
		if p.Name == q {
			return p.Name, nil
		}
		if strings.HasSuffix(p.Name, "/"+q) || path.Base(p.Name) == q {
			matches = append(matches, p.Name)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return "", fmt.Errorf("golara docs: no page %q; golara docs lists them, and golara docs --search %q searches them", query, query)
	default:
		return "", fmt.Errorf("golara docs: %q is ambiguous: %s", query, strings.Join(matches, ", "))
	}
}

func printDoc(out io.Writer, dir, query string) error {
	name, err := lookupDoc(dir, query)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, "site", "content", filepath.FromSlash(name)+".md"))
	if err != nil {
		return err
	}
	_, err = out.Write(b)
	return err
}

// bestLines returns up to n lines of text that best match a search:
// those with the whole phrase first, then those with the most words,
// in the order of the page.
func bestLines(text, phrase string, words []string, n int) []docLine {
	type line struct {
		text, heading string
		score, pos    int
	}
	var ls []line
	heading, fence := "", false
	for i, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		if h, ok := strings.CutPrefix(l, "#"); ok && !fence {
			heading = strings.TrimSpace(strings.TrimLeft(h, "#"))
		}
		ll := strings.ToLower(l)
		score := 0
		for _, w := range words {
			if strings.Contains(ll, w) {
				score++
			}
		}
		if score == 0 {
			continue
		}
		if strings.Contains(ll, phrase) {
			score += len(words)
		}
		ls = append(ls, line{strings.TrimSpace(l), heading, score, i})
	}
	sort.SliceStable(ls, func(i, j int) bool { return ls[i].score > ls[j].score })
	ls = ls[:min(n, len(ls))]
	sort.Slice(ls, func(i, j int) bool { return ls[i].pos < ls[j].pos })
	out := make([]docLine, len(ls))
	for i, l := range ls {
		out[i] = docLine{Text: l.text, Line: l.pos + 1, Heading: l.heading}
	}
	return out
}

// docHit is a page that matches a search, with its best lines.
type docHit struct {
	page  docPage
	score int
	lines []docLine
}

// docLine is a line of a page: its text, its number (from 1) and the
// heading of the section it is in.
type docLine struct {
	Text    string `json:"text"`
	Line    int    `json:"line"`
	Heading string `json:"heading,omitempty"`
}

// findDocHits returns the pages that contain every word of query (case
// ignored), the most matches first, with up to three matching lines.
func findDocHits(dir, query string) ([]docHit, error) {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil, errors.New("golara docs: --search needs a word")
	}
	pages, _, err := docPages(dir)
	if err != nil {
		return nil, err
	}
	var hits []docHit
	for _, p := range pages {
		b, err := os.ReadFile(filepath.Join(dir, "site", "content", filepath.FromSlash(p.Name)+".md"))
		if err != nil {
			return nil, err
		}
		text := strings.ToLower(string(b))
		h := docHit{page: p}
		for _, w := range words {
			n := strings.Count(text, w)
			if n == 0 {
				h.score = 0
				break
			}
			h.score += min(n, 10) // a long page should not win on repetition alone
		}
		if h.score == 0 {
			continue
		}
		// The whole phrase, and the words in the title, weigh more.
		phrase := strings.Join(words, " ")
		if len(words) > 1 {
			h.score += 10 * strings.Count(text, phrase)
		}
		for _, l := range strings.Split(text, "\n") {
			if !strings.HasPrefix(l, "#") {
				continue
			}
			if len(words) > 1 && strings.Contains(l, phrase) {
				h.score += 40 // a section about the phrase
			}
			for _, w := range words {
				switch {
				case strings.HasPrefix(l, "# ") && strings.Contains(l, w):
					h.score += 25 // the page's title
				case strings.Contains(l, w):
					h.score += 5
				}
			}
		}
		h.lines = bestLines(string(b), phrase, words, 3)
		hits = append(hits, h)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	return hits, nil
}

// searchDocs prints the pages that match a search.
func searchDocs(out io.Writer, dir, query string) error {
	hits, err := findDocHits(dir, query)
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		fmt.Fprintf(out, "No page contains %q.\n", query)
		return nil
	}
	for _, h := range hits {
		fmt.Fprintf(out, "%s  %s\n", h.page.Name, h.page.Title)
		for _, l := range h.lines {
			t := l.Text
			if len(t) > 160 {
				t = t[:157] + "..."
			}
			fmt.Fprintf(out, "    %s\n", t)
		}
	}
	return nil
}

// docsJSON prints the page list, a page or the search results as JSON.
func docsJSON(out io.Writer, dir, version, search string, args []string) error {
	file := func(name string) string {
		return filepath.Join(dir, "site", "content", filepath.FromSlash(name)+".md")
	}
	var v any
	switch {
	case search != "":
		hits, err := findDocHits(dir, search)
		if err != nil {
			return err
		}
		type result struct {
			Name  string    `json:"name"`
			Title string    `json:"title"`
			File  string    `json:"file"`
			Score int       `json:"score"`
			Lines []docLine `json:"lines"`
		}
		results := make([]result, 0, len(hits))
		for _, h := range hits {
			results = append(results, result{h.page.Name, h.page.Title, file(h.page.Name), h.score, h.lines})
		}
		v = map[string]any{"version": version, "query": search, "results": results}
	case len(args) == 1:
		name, err := lookupDoc(dir, args[0])
		if err != nil {
			return err
		}
		b, err := os.ReadFile(file(name))
		if err != nil {
			return err
		}
		v = map[string]any{"version": version, "name": name, "title": docTitle(file(name)), "file": file(name), "markdown": string(b)}
	default:
		pages, sections, err := docPages(dir)
		if err != nil {
			return err
		}
		type page struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			Section string `json:"section"`
			File    string `json:"file"`
		}
		list := make([]page, len(pages))
		for i, p := range pages {
			list[i] = page{p.Name, p.Title, sections[i], file(p.Name)}
		}
		v = map[string]any{"version": version, "pages": list}
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
