package migrate

import (
	"fmt"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/console"
)

// Output receives the migrator's progress, rendered by the commands with
// the console components like the source framework's migrator output.
type Output interface {
	// Info writes an info line, such as "Running migrations.".
	Info(message string)
	// Task runs fn and writes "description .... 12ms DONE"; fn returning
	// console.ErrSkipped marks the task SKIPPED.
	Task(description string, fn func() error) error
	// TwoColumnDetail writes "first .......... second".
	TwoColumnDetail(first, second string)
	// BulletList writes one bullet per item.
	BulletList(items ...string)
	// NewLine writes an empty line.
	NewLine()
	// Verbose reports whether verbose output was requested.
	Verbose() bool
}

// ConsoleOutput renders the migrator's output on a command's IO.
func ConsoleOutput(io *console.IO) Output { return consoleOutput{io: io} }

type consoleOutput struct{ io *console.IO }

func (o consoleOutput) Info(message string) { o.io.Components().Info(message) }

func (o consoleOutput) Task(description string, fn func() error) error {
	return o.io.Components().Task(description, fn)
}

func (o consoleOutput) TwoColumnDetail(first, second string) {
	o.io.Components().TwoColumnDetail(first, second)
}

func (o consoleOutput) BulletList(items ...string) { o.io.Components().BulletList(items...) }

func (o consoleOutput) NewLine() { o.io.NewLine() }

func (o consoleOutput) Verbose() bool { return o.io.IsVerbose() }

// runTimeForHumans formats d like the source framework's runTimeForHumans:
// "12.34ms" up to a second, then the non-zero parts, as in "1s 520ms".
func runTimeForHumans(d time.Duration) string {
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
