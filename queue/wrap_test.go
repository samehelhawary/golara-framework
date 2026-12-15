package queue

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/events"
)

type wrapKey struct{}

// WrapJobs runs around each job, outermost first, and the job, its
// events and its failure handling see the wrapper's context.
func TestWrapJobs(t *testing.T) {
	for _, conn := range []string{"sync", "memory"} {
		t.Run(conn, func(t *testing.T) {
			m, d := newTestManager(t)
			var trail []string
			for _, name := range []string{"outer", "inner"} {
				m.WrapJobs(func(ctx context.Context, connection string, job *Job, run func(context.Context) error) error {
					if connection != conn || job.CommandName() != "Tests.FuncJob" {
						t.Errorf("wrapper got %s %s", connection, job.CommandName())
					}
					trail = append(trail, name)
					prev, _ := ctx.Value(wrapKey{}).(string)
					err := run(context.WithValue(ctx, wrapKey{}, prev+"/"+name))
					trail = append(trail, name+" done: "+err.Error())
					return err
				})
			}
			var seen []string
			var eventSaw string
			events.Listen(d, func(ctx context.Context, _ JobProcessing) error {
				eventSaw, _ = ctx.Value(wrapKey{}).(string)
				return nil
			})
			job := script(t, func(ctx context.Context) error {
				v, _ := ctx.Value(wrapKey{}).(string)
				seen = append(seen, v)
				return errors.New("boom")
			})
			c, _ := m.Connection(conn)
			if conn == "sync" {
				if _, err := c.Push(context.Background(), job, ""); err == nil {
					t.Fatal("the job's error was lost")
				}
			} else {
				push(t, c, job)
				w := NewWorker(m, WorkerOptions{Connection: conn, StopWhenEmpty: true, MaxTries: 1})
				if _, err := w.Run(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if len(seen) != 1 || seen[0] != "/outer/inner" || eventSaw != "/outer/inner" {
				t.Errorf("the job saw %v, JobProcessing saw %q", seen, eventSaw)
			}
			if got := strings.Join(trail, ", "); got != "outer, inner, inner done: boom, outer done: boom" {
				t.Errorf("trail: %s", got)
			}
		})
	}
}
