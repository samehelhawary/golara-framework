package console

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	stderrors "errors"
)

// ErrSkipped can be returned by a Task function to mark the task SKIPPED.
var ErrSkipped = stderrors.New("console: task skipped")

// Components renders the source framework's console view components. The
// plain-text rendering matches the source; with ANSI on, the labels get the
// same colors.
type Components struct{ io *IO }

var dynamicContentRe = regexp.MustCompile(`\[([^\]]+)\]`)

// highlight makes [bracketed] content bold, like the source's
// EnsureDynamicContentIsHighlighted mutator.
func highlight(s string) string {
	return dynamicContentRe.ReplaceAllString(s, "<options=bold>[$1]</>")
}

func ensurePunctuation(s string) string {
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, ":") {
		return s
	}
	return s + "."
}

func ensureNoPunctuation(s string) string {
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, ":") {
		_, size := utf8.DecodeLastRuneInString(s)
		return s[:len(s)-size]
	}
	return s
}

func (c *Components) relative(s string) string {
	if c.io.basePath == "" {
		return s
	}
	base := strings.TrimRight(c.io.basePath, `/\`)
	s = strings.ReplaceAll(s, base+"/", "")
	return strings.ReplaceAll(s, base+`\`, "")
}

type lineStyle struct{ bg, fg, title string }

var lineStyles = map[string]lineStyle{
	"info":    {"blue", "white", "info"},
	"success": {"green", "white", "success"},
	"warn":    {"yellow", "black", "warn"},
	"error":   {"red", "white", "error"},
}

// Line renders a labelled line, for example "  INFO  Message.", with a
// blank line before (when needed) and after. style is info, success, warn
// or error.
func (c *Components) Line(style, s string) {
	ls, ok := lineStyles[style]
	if !ok {
		ls = lineStyles["info"]
	}
	s = highlight(ensurePunctuation(c.relative(s)))
	top := max(0, 2-c.io.out.NewLinesWritten())
	var b strings.Builder
	b.WriteString(strings.Repeat("\n", top))
	b.WriteString("  <bg=" + ls.bg + ";fg=" + ls.fg + "> " + strings.ToUpper(ls.title) + " </> " + s + "\n\n")
	c.io.Write(b.String())
}

// Info renders an INFO line.
func (c *Components) Info(s string) { c.Line("info", s) }

// Success renders a SUCCESS line.
func (c *Components) Success(s string) { c.Line("success", s) }

// Warn renders a WARN line.
func (c *Components) Warn(s string) { c.Line("warn", s) }

// Error renders an ERROR line.
func (c *Components) Error(s string) { c.Line("error", s) }

// Alert renders an upper-case, centered alert box.
func (c *Components) Alert(s string) {
	s = highlight(strings.ToUpper(ensurePunctuation(c.relative(s))))
	inner := max(TerminalWidth()-4, Width(s))
	left := (inner - Width(s)) / 2
	right := inner - Width(s) - left
	blank := "  <bg=yellow;fg=black>" + strings.Repeat(" ", inner) + "</>\n"
	c.io.Write("\n" + blank +
		"  <bg=yellow;fg=black>" + strings.Repeat(" ", left) + s + strings.Repeat(" ", right) + "</>\n" +
		blank + "\n")
}

// BulletList renders each element on its own line, prefixed by "⇂".
func (c *Components) BulletList(elements ...string) {
	var b strings.Builder
	for _, e := range elements {
		b.WriteString("  <fg=gray>⇂ " + highlight(ensureNoPunctuation(c.relative(e))) + "</>\n")
	}
	c.io.Write(b.String())
}

// TwoColumnDetail renders "  first ........ second  ", filled with dots to
// the terminal width (at most 150 columns).
func (c *Components) TwoColumnDetail(first, second string) {
	first = highlight(ensureNoPunctuation(c.relative(first)))
	second = highlight(c.relative(second))
	total := min(TerminalWidth(), 150) - 4
	used := Width(first) + 1
	if second != "" {
		used += Width(second) + 1
	}
	dots := max(total-used, 0)
	line := "  " + first + " <fg=gray>" + strings.Repeat(".", dots) + "</>"
	if second != "" {
		line += " " + second
	}
	// The source's view has a two-column margin on both sides (mx-2).
	c.io.Writeln(line + "  ")
}

// Task renders "  description ......... 12ms DONE" around fn. fn may return
// ErrSkipped to mark the task SKIPPED; any other error marks it FAIL and is
// returned. A nil fn marks the task DONE without a duration.
func (c *Components) Task(description string, fn func() error) error {
	description = highlight(ensureNoPunctuation(c.relative(description)))
	c.io.Write("  " + description + " ")
	start := time.Now()
	var err error
	if fn != nil {
		err = fn()
	}
	runtime := ""
	if fn != nil {
		runtime = " " + durationForHumans(time.Since(start))
	}
	width := min(TerminalWidth(), 150)
	dots := max(width-Width(description)-Width(runtime)-10, 0)
	status := " <fg=green;options=bold>DONE</>"
	switch {
	case stderrors.Is(err, ErrSkipped):
		status, err = " <fg=yellow;options=bold>SKIPPED</>", nil
	case err != nil:
		status = " <fg=red;options=bold>FAIL</>"
	}
	c.io.Writeln("<fg=gray>" + strings.Repeat(".", dots) + runtime + "</>" + status)
	return err
}

// durationForHumans formats d like the source's runTimeForHumans:
// "12.34ms" up to a second, then the non-zero parts, as in "1s 520ms".
func durationForHumans(d time.Duration) string {
	if d <= time.Second {
		return fmt.Sprintf("%.2fms", float64(d.Microseconds())/1000)
	}
	var parts []string
	for _, u := range []struct {
		d    time.Duration
		name string
	}{{time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}, {time.Millisecond, "ms"}} {
		if n := d / u.d; n > 0 {
			parts = append(parts, fmt.Sprintf("%d%s", n, u.name))
			d -= n * u.d
		}
	}
	return strings.Join(parts, " ")
}
