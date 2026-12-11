package console

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"
)

// Command is a console command. Signature uses the source framework's
// syntax (see Parse); Handle runs the command.
//
// Handle returns nil for exit code 0, Exit(code) for a specific code, Fail
// for a failure with a message, and any other error for exit code 1 (the
// error is printed).
type Command interface {
	Signature() string
	Handle(ctx context.Context, io *IO) error
}

// Describer is implemented by commands that have a description, shown by
// list and help.
type Describer interface{ Description() string }

// Helper is implemented by commands that have a longer help text.
type Helper interface{ Help() string }

// Hider is implemented by commands that are hidden from list.
type Hider interface{ Hidden() bool }

// Aliaser is implemented by commands that can also be called by other names.
type Aliaser interface{ Aliases() []string }

// Isolation configures an Isolatable command.
type Isolation struct {
	// Always isolates every run, as if --isolated were passed.
	Always bool
	// ExitCode is returned when another run holds the lock. Default 0.
	ExitCode int
	// ID distinguishes isolated runs of the same command, for example per tenant.
	ID string
	// TTL is how long the lock is held at most. Default one hour.
	TTL time.Duration
}

// Isolatable is implemented by commands that must not run more than once at
// the same time. They accept --isolated[=exitcode]: when another run holds
// the lock, the command is skipped with the exit code.
type Isolatable interface {
	Command
	Isolation() Isolation
}

// PromptsForMissingInput is implemented by commands that ask for missing
// required arguments instead of failing, when the console is interactive.
// The map gives the question per argument; arguments not in it get
// "What is the <name>?" (or their description).
type PromptsForMissingInput interface {
	Command
	MissingArgumentQuestions() map[string]string
}

// PromptsAfterMissingInput is implemented by commands that ask more after
// prompting for missing arguments (the source framework's
// afterPromptingForMissingArguments): make:mail asks whether to create a
// view only when its name was asked for.
type PromptsAfterMissingInput interface {
	PromptsForMissingInput
	AfterPromptingForMissingArguments(io *IO) error
}

// ExitError carries an exit code. Return Exit(code) from Handle.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

// Exit returns an error that makes the command exit with code. Exit(0)
// returns nil.
func Exit(code int) error {
	if code == 0 {
		return nil
	}
	return &ExitError{Code: code}
}

// FailError is a failure with a message, the equivalent of the source
// framework's $this->fail(). The message is printed as an error component
// and the command exits with code 1.
type FailError struct{ Message string }

func (e *FailError) Error() string { return e.Message }

// Fail returns a FailError with the formatted message.
func Fail(format string, args ...any) error {
	return &FailError{Message: fmt.Sprintf(format, args...)}
}

// ExitCode returns the exit code for an error returned by Handle.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var e *ExitError
	if stderrors.As(err, &e) {
		return e.Code
	}
	return 1
}

// ClosureCommand is a command defined by a function, the equivalent of the
// source framework's Artisan::command().
type ClosureCommand struct {
	signature   string
	description string
	help        string
	hidden      bool
	aliases     []string
	fn          func(ctx context.Context, io *IO) error
}

// NewClosure returns a ClosureCommand. Application.Closure also registers it.
func NewClosure(signature string, fn func(ctx context.Context, io *IO) error) *ClosureCommand {
	return &ClosureCommand{signature: signature, fn: fn}
}

// Signature implements Command.
func (c *ClosureCommand) Signature() string { return c.signature }

// Handle implements Command.
func (c *ClosureCommand) Handle(ctx context.Context, io *IO) error { return c.fn(ctx, io) }

// Description implements Describer.
func (c *ClosureCommand) Description() string { return c.description }

// Help implements Helper.
func (c *ClosureCommand) Help() string { return c.help }

// Hidden implements Hider.
func (c *ClosureCommand) Hidden() bool { return c.hidden }

// Aliases implements Aliaser.
func (c *ClosureCommand) Aliases() []string { return c.aliases }

// Describe sets the description, the equivalent of ->purpose() / ->describe().
func (c *ClosureCommand) Describe(description string) *ClosureCommand {
	c.description = description
	return c
}

// WithHelp sets the help text.
func (c *ClosureCommand) WithHelp(help string) *ClosureCommand {
	c.help = help
	return c
}

// Hide hides the command from list.
func (c *ClosureCommand) Hide() *ClosureCommand {
	c.hidden = true
	return c
}

// Alias adds alternative names.
func (c *ClosureCommand) Alias(names ...string) *ClosureCommand {
	c.aliases = append(c.aliases, names...)
	return c
}
