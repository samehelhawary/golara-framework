// Package term is a small line editor for interactive console commands,
// and the raw terminal mode it needs, built on the standard library
// only.
//
// [MakeRaw] puts a terminal into raw mode (keys arrive one by one,
// without echo) on Linux, macOS, the BSDs and Windows, and returns the
// function that restores it; on other platforms it returns
// [ErrUnsupported] and callers read lines as they come instead.
//
// [Editor] reads one line at a time from a reader of keys and draws it
// on a writer with ANSI escape sequences: cursor movement, deletion,
// history and completion. It does not touch the terminal mode itself, so
// it runs in tests on plain readers and writers; callers switch to raw
// mode around [Editor.ReadLine]. [History] keeps the entered lines, in
// memory and in a file.
package term
