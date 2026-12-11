package scaffold

import (
	"context"
	"errors"

	"github.com/samehelhawary/golara-framework/console"
)

// gen is a generator command: its signature, description and the type
// name its messages use ("Controller already exists.").
type gen struct {
	base
	signature   string
	description string
	typ         string
	aliases     []string
	questions   map[string]string
	handle      func(r *run) error
}

// Signature implements console.Command.
func (g *gen) Signature() string { return g.signature }

// Description implements console.Describer.
func (g *gen) Description() string { return g.description }

// Aliases implements console.Aliaser.
func (g *gen) Aliases() []string { return g.aliases }

// MissingArgumentQuestions implements console.PromptsForMissingInput: the
// source framework asks "What should the <type> be named?".
func (g *gen) MissingArgumentQuestions() map[string]string {
	if g.questions != nil {
		return g.questions
	}
	return question(g.typ)
}

// Handle implements console.Command.
func (g *gen) Handle(ctx context.Context, io *console.IO) error {
	if err := g.handle(g.run(ctx, io)); !errors.Is(err, errExists) {
		return err
	}
	return nil
}

// genAfter is a generator that asks more when its name was asked for (the
// source framework's afterPromptingForMissingArguments).
type genAfter struct {
	*gen
	after func(io *console.IO) error
}

// AfterPromptingForMissingArguments implements
// console.PromptsAfterMissingInput.
func (g *genAfter) AfterPromptingForMissingArguments(io *console.IO) error { return g.after(io) }

// receivedOptions reports whether any of the options was given (the
// source framework's didReceiveOptions).
func receivedOptions(io *console.IO, names ...string) bool {
	for _, n := range names {
		if io.OptionGiven(n) {
			return true
		}
	}
	return false
}
