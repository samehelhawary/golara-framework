package term

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ErrInterrupted is returned by ReadLine when Ctrl+C is pressed: the
// line is dropped, and the caller usually reads the next one.
var ErrInterrupted = errors.New("term: interrupted")

// Completer returns the completions of word, the identifier before the
// cursor, for the Tab key. The editor keeps those that start with word.
type Completer func(word string) []string

// EditorOption configures an Editor.
type EditorOption func(*Editor)

// WithHistory makes h the editor's history: Up and Down browse it and
// every entered line is added to it. Without it the history is in
// memory.
func WithHistory(h *History) EditorOption { return func(e *Editor) { e.history = h } }

// WithCompleter completes the word before the cursor with c on Tab.
func WithCompleter(c Completer) EditorOption { return func(e *Editor) { e.complete = c } }

// WithWidth gives the editor the terminal's width in columns, asked on
// every redraw so a resized terminal is followed (Width does that for a
// terminal). A line too long for the width scrolls sideways to keep the
// cursor in view, with "<" and ">" marking the hidden parts. Without it,
// or when it returns 0, the line is drawn whole.
func WithWidth(cols func() int) EditorOption { return func(e *Editor) { e.cols = cols } }

// Editor reads lines from a reader of keys, as a terminal in raw mode
// sends them, and draws the line being edited on a writer with ANSI
// escape sequences. It edits one row of the terminal: with WithWidth, a
// line longer than the row scrolls sideways.
//
// Keys: printable characters insert; Left, Right, Ctrl+B and Ctrl+F
// move by a character, Ctrl+Left, Ctrl+Right, Alt+B and Alt+F by a word;
// Home, End, Ctrl+A and Ctrl+E go to the start or the end; Backspace
// and Delete delete a character; Ctrl+U deletes to the start, Ctrl+K to
// the end, Ctrl+W the word before the cursor; Up, Down, Ctrl+P and
// Ctrl+N browse the history; Tab completes; Ctrl+L clears the screen;
// Ctrl+C drops the line (ErrInterrupted); Ctrl+D on an empty line ends
// the input (io.EOF) and deletes a character otherwise; Enter submits.
type Editor struct {
	in       *bufio.Reader
	out      io.Writer
	w        bytes.Buffer
	history  *History
	complete Completer

	prompt string
	buf    []rune
	pos    int
	hist   int    // the history entry shown; len(entries) is the edited line
	saved  []rune // the edited line while the history is browsed
	lastCR bool

	cols   func() int // the terminal's width, or nil
	offset int        // the first rune of buf shown, when the line scrolls
}

// NewEditor returns an editor reading keys from in and drawing on out.
func NewEditor(in io.Reader, out io.Writer, opts ...EditorOption) *Editor {
	e := &Editor{in: bufio.NewReader(in), out: out}
	for _, o := range opts {
		o(e)
	}
	if e.history == nil {
		e.history = NewHistory(0)
	}
	return e
}

// History returns the editor's history.
func (e *Editor) History() *History { return e.history }

// ReadLine shows prompt, a plain string, and returns the line entered,
// without its line ending; the line is added to the history. It returns
// io.EOF for Ctrl+D on an empty line and at the end of the input, and
// ErrInterrupted for Ctrl+C.
func (e *Editor) ReadLine(prompt string) (string, error) {
	e.prompt, e.buf, e.pos, e.saved, e.offset = prompt, e.buf[:0], 0, nil, 0
	e.hist = len(e.history.Entries())
	e.refresh()
	if err := e.flush(); err != nil {
		return "", err
	}
	for {
		r, _, err := e.in.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) && len(e.buf) > 0 {
				line := e.submit()
				return line, e.flush()
			}
			if errors.Is(err, io.EOF) {
				e.w.WriteString("\r\n")
				_ = e.flush()
			}
			return "", err
		}
		if r == '\n' && e.lastCR { // the \n of a \r\n
			e.lastCR = false
			continue
		}
		e.lastCR = r == '\r'
		line, done, err := e.key(r)
		if ferr := e.flush(); err == nil {
			err = ferr
		}
		if done || err != nil {
			return line, err
		}
	}
}

func ctrl(c byte) rune { return rune(c & 0x1f) }

// key handles one key; done reports that ReadLine returns line and err.
func (e *Editor) key(r rune) (line string, done bool, err error) {
	switch r {
	case '\r', '\n':
		return e.submit(), true, nil
	case ctrl('C'):
		e.w.WriteString("^C\r\n")
		e.buf, e.pos = e.buf[:0], 0
		return "", true, ErrInterrupted
	case ctrl('D'):
		if len(e.buf) == 0 {
			e.w.WriteString("\r\n")
			return "", true, io.EOF
		}
		e.deleteAt(e.pos)
	case ctrl('A'):
		e.pos = 0
	case ctrl('E'):
		e.pos = len(e.buf)
	case ctrl('B'):
		e.left()
	case ctrl('F'):
		e.right()
	case ctrl('H'), 0x7f:
		if e.pos > 0 {
			e.pos--
			e.deleteAt(e.pos)
		}
	case ctrl('I'):
		e.completeWord()
	case ctrl('K'):
		e.buf = e.buf[:e.pos]
	case ctrl('U'):
		e.buf = slices.Delete(e.buf, 0, e.pos)
		e.pos = 0
	case ctrl('W'):
		start := e.pos
		for start > 0 && unicode.IsSpace(e.buf[start-1]) {
			start--
		}
		for start > 0 && !unicode.IsSpace(e.buf[start-1]) {
			start--
		}
		e.buf = slices.Delete(e.buf, start, e.pos)
		e.pos = start
	case ctrl('L'):
		e.w.WriteString("\x1b[H\x1b[2J")
	case ctrl('P'):
		e.up()
	case ctrl('N'):
		e.down()
	case 0x1b:
		if err := e.escape(); err != nil {
			return "", true, err
		}
	default:
		if r < 0x20 || r == unicode.ReplacementChar {
			return "", false, nil
		}
		e.buf = slices.Insert(e.buf, e.pos, r)
		e.pos++
	}
	e.refresh()
	return "", false, nil
}

// escape handles the escape sequence after ESC: the CSI (ESC [) and SS3
// (ESC O) sequences of the cursor keys, and Alt+key.
func (e *Editor) escape() error {
	r, _, err := e.in.ReadRune()
	if err != nil {
		return err
	}
	switch r {
	case '[':
		var params []rune
		for {
			if r, _, err = e.in.ReadRune(); err != nil {
				return err
			}
			if (r < '0' || r > '9') && r != ';' {
				break
			}
			params = append(params, r)
		}
		p := string(params)
		word := strings.HasSuffix(p, ";5") || strings.HasSuffix(p, ";3") // Ctrl or Alt
		switch r {
		case '~':
			switch strings.Split(p, ";")[0] {
			case "1", "7":
				e.pos = 0
			case "4", "8":
				e.pos = len(e.buf)
			case "3":
				e.deleteAt(e.pos)
			}
		case 'C':
			if word {
				e.wordRight()
			} else {
				e.right()
			}
		case 'D':
			if word {
				e.wordLeft()
			} else {
				e.left()
			}
		default:
			e.cursorKey(r)
		}
	case 'O':
		if r, _, err = e.in.ReadRune(); err != nil {
			return err
		}
		e.cursorKey(r)
	case 'b':
		e.wordLeft()
	case 'f':
		e.wordRight()
	}
	return nil
}

// cursorKey handles the final character of a cursor key sequence.
func (e *Editor) cursorKey(r rune) {
	switch r {
	case 'A':
		e.up()
	case 'B':
		e.down()
	case 'C':
		e.right()
	case 'D':
		e.left()
	case 'H':
		e.pos = 0
	case 'F':
		e.pos = len(e.buf)
	}
}

func (e *Editor) left() {
	if e.pos > 0 {
		e.pos--
	}
}

func (e *Editor) right() {
	if e.pos < len(e.buf) {
		e.pos++
	}
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func (e *Editor) wordLeft() {
	for e.pos > 0 && !isWordRune(e.buf[e.pos-1]) {
		e.pos--
	}
	for e.pos > 0 && isWordRune(e.buf[e.pos-1]) {
		e.pos--
	}
}

func (e *Editor) wordRight() {
	for e.pos < len(e.buf) && !isWordRune(e.buf[e.pos]) {
		e.pos++
	}
	for e.pos < len(e.buf) && isWordRune(e.buf[e.pos]) {
		e.pos++
	}
}

func (e *Editor) deleteAt(i int) {
	if i < len(e.buf) {
		e.buf = slices.Delete(e.buf, i, i+1)
	}
}

// up shows the previous history entry, keeping the edited line.
func (e *Editor) up() {
	entries := e.history.Entries()
	if e.hist == 0 {
		return
	}
	if e.hist >= len(entries) {
		e.hist = len(entries)
		e.saved = slices.Clone(e.buf)
	}
	e.hist--
	e.show([]rune(entries[e.hist]))
}

// down shows the next history entry, or the edited line after the last.
func (e *Editor) down() {
	entries := e.history.Entries()
	if e.hist >= len(entries) {
		return
	}
	e.hist++
	if e.hist == len(entries) {
		e.show(e.saved)
		return
	}
	e.show([]rune(entries[e.hist]))
}

func (e *Editor) show(line []rune) {
	e.buf = append(e.buf[:0], line...)
	e.pos = len(e.buf)
}

// completeWord completes the word before the cursor: with the only
// completion, else with the completions' common prefix, else by listing
// them.
func (e *Editor) completeWord() {
	start := e.pos
	for start > 0 && (isWordRune(e.buf[start-1]) || e.buf[start-1] == ':') {
		start--
	}
	word := string(e.buf[start:e.pos])
	var cands []string
	if e.complete != nil && word != "" {
		for _, c := range e.complete(word) {
			if strings.HasPrefix(c, word) {
				cands = append(cands, c)
			}
		}
	}
	slices.Sort(cands)
	cands = slices.Compact(cands)
	if len(cands) == 0 {
		e.w.WriteString("\a")
		return
	}
	prefix := cands[0]
	for _, c := range cands[1:] {
		n := 0
		for n < len(prefix) && n < len(c) && prefix[n] == c[n] {
			n++
		}
		prefix = prefix[:n]
	}
	if len(cands) > 1 && len(prefix) == len(word) {
		e.w.WriteString("\r\n" + strings.Join(cands, "  ") + "\r\n")
		return
	}
	rest := []rune(strings.TrimPrefix(prefix, word))
	e.buf = slices.Insert(e.buf, e.pos, rest...)
	e.pos += len(rest)
}

// submit ends the line: the cursor goes to its end and the next line,
// and the line goes into the history.
func (e *Editor) submit() string {
	e.pos = len(e.buf)
	e.refresh()
	e.w.WriteString("\r\n")
	line := string(e.buf)
	_ = e.history.Add(line) // the history file is best effort
	return line
}

// refresh redraws the prompt and the line and places the cursor.
func (e *Editor) refresh() {
	start, end := e.window()
	e.w.WriteString("\r")
	e.w.WriteString(e.prompt)
	if start > 0 {
		e.w.WriteString("<")
	}
	e.w.WriteString(string(e.buf[start:end]))
	after := 0
	if end < len(e.buf) {
		e.w.WriteString(">")
		after = 1
	}
	e.w.WriteString("\x1b[K")
	if n := width(e.buf[e.pos:end]) + after; n > 0 {
		e.w.WriteString("\x1b[" + strconv.Itoa(n) + "D")
	}
}

// window returns the part of the line that fits on the terminal's row
// after the prompt, moving the scroll offset so the cursor is inside it.
// One column is kept free at the end of the row, so the cursor never
// wraps, and one at each scrolled side for the "<" and ">" marks.
func (e *Editor) window() (start, end int) {
	cols := 0
	if e.cols != nil {
		cols = e.cols()
	}
	room := cols - width([]rune(e.prompt)) - 1
	if cols <= 0 || width(e.buf) <= room {
		e.offset = 0
		return 0, len(e.buf)
	}
	room -= 2 // the marks
	if room < 1 {
		room = 1
	}
	e.offset = min(e.offset, e.pos, len(e.buf))
	for e.offset < e.pos && width(e.buf[e.offset:e.pos]) >= room {
		e.offset++
	}
	end = e.offset
	for end < len(e.buf) && width(e.buf[e.offset:end+1]) <= room {
		end++
	}
	return e.offset, end
}

func (e *Editor) flush() error {
	if e.w.Len() == 0 {
		return nil
	}
	_, err := e.out.Write(e.w.Bytes())
	e.w.Reset()
	return err
}

// width returns the number of terminal columns rs take.
func width(rs []rune) int {
	n := 0
	for _, r := range rs {
		n += runeWidth(r)
	}
	return n
}

// runeWidth returns the columns r takes: none for combining marks and
// format characters, two for wide East Asian characters and emoji.
func runeWidth(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE4F, r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6, r >= 0x1F300 && r <= 0x1F64F, r >= 0x1F900 && r <= 0x1F9FF,
		r >= 0x20000 && r <= 0x3FFFD:
		return 2
	}
	return 1
}
