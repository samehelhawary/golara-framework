package schedule

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/process"
)

type sentOutput struct {
	to            []string
	subject, text string
}

// Source: EventTest / the emailOutputTo, emailWrittenOutputTo and
// emailOutputOnFailure methods of Illuminate\Console\Scheduling\Event.
func TestEmailOutput(t *testing.T) {
	process.Fake(t, process.FakeMap{"backup*": "done", "fail": 3, "quiet": ""})
	dir := t.TempDir()
	var sent []sentOutput
	mailer := OutputMailerFunc(func(_ context.Context, to []string, subject, text string) error {
		sent = append(sent, sentOutput{to, subject, text})
		return nil
	})
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0), WithPaths(dir, dir), WithMailer(func() OutputMailer { return mailer }))
	ctx := h.ctx()
	run := func(e *Event) {
		t.Helper()
		if _, err := e.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run(h.s.Exec("backup").EmailOutputTo([]string{"ops@example.com"}))
	run(h.s.Exec("quiet").EmailOutputTo([]string{"ops@example.com"}))
	run(h.s.Exec("quiet").EmailOutputTo([]string{"ops@example.com"}, false))
	run(h.s.Exec("quiet").EmailWrittenOutputTo([]string{"ops@example.com"}))
	run(h.s.Exec("backup").Describe("Nightly backup").EmailOutputOnFailure([]string{"ops@example.com"}))
	run(h.s.Exec("fail").Describe("Failing task").EmailOutputOnFailure([]string{"a@example.com", "b@example.com"}))
	if len(sent) != 3 {
		t.Fatalf("sent = %+v", sent)
	}
	if sent[0].subject != "Scheduled Job Output For [backup]" || !strings.Contains(sent[0].text, "done") || sent[0].to[0] != "ops@example.com" {
		t.Errorf("first = %+v", sent[0])
	}
	if sent[1].text != "" || sent[2].subject != "Failing task" || len(sent[2].to) != 2 {
		t.Errorf("sent = %+v", sent)
	}
}

func TestEmailOutputWithoutMailer(t *testing.T) {
	process.Fake(t, process.FakeMap{"backup": "done"})
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	if _, err := h.s.Exec("backup").EmailOutputTo([]string{"ops@example.com"}).Run(h.ctx()); !errors.Is(err, ErrNoMailer) {
		t.Errorf("Run = %v", err)
	}
	h2 := newHarness(t, date(2026, 1, 1, 0, 0, 0), WithMailer(func() OutputMailer { return nil }))
	if _, err := h2.s.Exec("backup").EmailOutputTo([]string{"ops@example.com"}).Run(h2.ctx()); !errors.Is(err, ErrNoMailer) {
		t.Errorf("nil mailer: %v", err)
	}
}
