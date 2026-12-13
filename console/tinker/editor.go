package tinker

import (
	"io"
	"os"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/internal/term"
)

// historySize is the number of lines the history file keeps.
const historySize = 1000

// loadHistory loads the history file, or returns a history in memory
// when the file cannot be read.
func loadHistory(path string) *term.History {
	h, err := term.LoadHistory(path, historySize)
	if err != nil {
		return term.NewHistory(historySize)
	}
	return h
}

// editorLines returns the function that reads lines with the line
// editor, in raw mode, when in and out are terminals that support it,
// and nil otherwise.
func editorLines(in io.Reader, out io.Writer, h *term.History, complete term.Completer) func(string) (string, error) {
	inF, ok := in.(*os.File)
	outF, ok2 := out.(*os.File)
	if !ok || !ok2 || !console.IsTerminal(inF) || !console.IsTerminal(outF) {
		return nil
	}
	restore, err := term.MakeRaw(inF, outF)
	if err != nil {
		return nil
	}
	_ = restore()
	ed := term.NewEditor(inF, outF, term.WithHistory(h), term.WithCompleter(complete),
		term.WithWidth(func() int { return term.Width(outF) }))
	return func(prompt string) (string, error) {
		restore, err := term.MakeRaw(inF, outF)
		if err != nil {
			return "", err
		}
		defer func() { _ = restore() }()
		return ed.ReadLine(prompt)
	}
}
