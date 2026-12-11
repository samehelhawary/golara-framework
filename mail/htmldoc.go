package mail

import (
	"html"
	"strings"
)

// htmlDoc is the element tree of an HTML document, enough for CSS
// selector matching: elements with their attributes, parents and
// children, and the byte span of each start tag.
type htmlDoc struct {
	elements []*element // in document order
	styles   []string   // contents of <style> elements
}

type element struct {
	name       string
	attrs      []htmlAttr
	start, end int // the start tag's span
	selfClose  bool
	parent     *element
	children   []*element
	index      int      // in parent.children
	classes    []string // the class attribute's names
}

type htmlAttr struct {
	name  string
	value string
	// span of the whole attribute in the tag, relative to the tag start;
	// valStart/valEnd span the raw value (quotes excluded), -1 for a
	// bare attribute.
	from, to         int
	valStart, valEnd int
}

func (e *element) attrOK(name string) (string, bool) {
	for _, a := range e.attrs {
		if a.name == name {
			return a.value, true
		}
	}
	return "", false
}

func (e *element) attr(name string) string {
	v, _ := e.attrOK(name)
	return v
}

func (e *element) prevSibling() *element {
	if e.parent == nil {
		return nil
	}
	if e.index == 0 {
		return nil
	}
	return e.parent.children[e.index-1]
}

// withStyle returns the start tag tag with its style attribute set to
// style.
func (e *element) withStyle(tag, style string) string {
	val := attrEscaper.Replace(style)
	for _, a := range e.attrs {
		if a.name != "style" {
			continue
		}
		if a.valStart >= 0 {
			quote := tag[a.valStart-1]
			if quote != '"' && quote != '\'' {
				return tag[:a.from] + `style="` + val + `"` + tag[a.to:]
			}
			return tag[:a.valStart] + val + tag[a.valEnd:]
		}
		return tag[:a.from] + `style="` + val + `"` + tag[a.to:]
	}
	end := len(tag) - 1
	if e.selfClose {
		end = strings.LastIndex(tag, "/")
		for end > 0 && tag[end-1] == ' ' {
			end--
		}
	}
	return tag[:end] + ` style="` + val + `"` + tag[end:]
}

// attrEscaper escapes an attribute value as DOMDocument::saveHTML does.
var attrEscaper = strings.NewReplacer("&", "&amp;", `"`, "&quot;")

var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true, "input": true,
	"link": true, "meta": true, "param": true, "source": true, "track": true, "wbr": true,
}

// parseHTML builds the element tree of src. It is lenient: an end tag
// closes the nearest open element of its name, and one with no open
// element of that name is ignored.
func parseHTML(src string) *htmlDoc {
	doc := &htmlDoc{}
	root := &element{}
	stack := []*element{root}
	i := 0
	for i < len(src) {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			break
		}
		i += lt
		rest := src[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			end := strings.Index(rest[4:], "-->")
			if end < 0 {
				return doc.finish(root)
			}
			i += 4 + end + 3
			continue
		case strings.HasPrefix(rest, "<!") || strings.HasPrefix(rest, "<?"):
			end := strings.IndexByte(rest, '>')
			if end < 0 {
				return doc.finish(root)
			}
			i += end + 1
			continue
		case strings.HasPrefix(rest, "</"):
			end := strings.IndexByte(rest, '>')
			if end < 0 {
				return doc.finish(root)
			}
			name := strings.ToLower(strings.TrimSpace(rest[2:end]))
			for j := len(stack) - 1; j > 0; j-- {
				if stack[j].name == name {
					stack = stack[:j]
					break
				}
			}
			i += end + 1
			continue
		}
		if len(rest) < 2 || !isTagStart(rest[1]) {
			i++
			continue
		}
		el, n := parseStartTag(rest)
		if n == 0 {
			i++
			continue
		}
		el.start, el.end = i, i+n
		parent := stack[len(stack)-1]
		el.parent = parent
		el.index = len(parent.children)
		el.classes = strings.Fields(el.attr("class"))
		parent.children = append(parent.children, el)
		doc.elements = append(doc.elements, el)
		i += n
		if el.name == "style" || el.name == "script" || el.name == "textarea" || el.name == "title" {
			closeTag := "</" + el.name
			end := strings.Index(strings.ToLower(src[i:]), closeTag)
			if end < 0 {
				end = len(src) - i
			}
			if el.name == "style" {
				doc.styles = append(doc.styles, src[i:i+end])
			}
			i += end
			continue
		}
		if !el.selfClose && !voidElements[el.name] {
			stack = append(stack, el)
		}
	}
	return doc.finish(root)
}

func (d *htmlDoc) finish(root *element) *htmlDoc {
	for _, c := range root.children {
		c.parent = nil
	}
	return d
}

func isTagStart(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// parseStartTag parses the start tag at the beginning of s and returns
// it with its length, or 0 when s does not start with a complete tag.
func parseStartTag(s string) (*element, int) {
	i := 1
	for i < len(s) && (isIdentByte(s[i]) || s[i] == ':') {
		i++
	}
	el := &element{name: strings.ToLower(s[1:i])}
	for i < len(s) {
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			return nil, 0
		}
		if s[i] == '>' {
			return el, i + 1
		}
		if s[i] == '/' {
			if i+1 < len(s) && s[i+1] == '>' {
				el.selfClose = true
				return el, i + 2
			}
			i++
			continue
		}
		from := i
		for i < len(s) && !isSpace(s[i]) && s[i] != '=' && s[i] != '>' && (s[i] != '/' || i+1 >= len(s) || s[i+1] != '>') {
			i++
		}
		a := htmlAttr{name: strings.ToLower(s[from:i]), from: from, valStart: -1, valEnd: -1}
		j := i
		for j < len(s) && isSpace(s[j]) {
			j++
		}
		if j < len(s) && s[j] == '=' {
			j++
			for j < len(s) && isSpace(s[j]) {
				j++
			}
			if j < len(s) && (s[j] == '"' || s[j] == '\'') {
				q := s[j]
				end := strings.IndexByte(s[j+1:], q)
				if end < 0 {
					return nil, 0
				}
				a.valStart, a.valEnd = j+1, j+1+end
				i = j + 1 + end + 1
			} else {
				k := j
				for k < len(s) && !isSpace(s[k]) && s[k] != '>' {
					k++
				}
				a.valStart, a.valEnd = j, k
				i = k
			}
			a.value = html.UnescapeString(s[a.valStart:a.valEnd])
		}
		a.to = i
		if a.name != "" {
			el.attrs = append(el.attrs, a)
		}
	}
	return nil, 0
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
