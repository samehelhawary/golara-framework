// Command golara is the Golara framework tool: project scaffolding, code
// generation and development commands.
package main

import (
	"os"

	"github.com/samehelhawary/golara-framework/cmd/golara/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
