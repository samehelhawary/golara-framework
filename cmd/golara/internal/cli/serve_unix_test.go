//go:build !windows

package cli

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// gracefulMain finishes its work when it is asked to stop.
const gracefulMain = `package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	fmt.Println("job started")
	<-c
	time.Sleep(300 * time.Millisecond)
	fmt.Println("job finished")
}
`

// SIGTERM, which is how Docker stops a container, lets the application
// finish what it is doing before golara serve exits.
func TestServeStopsTheApplicationOnSIGTERM(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	for _, args := range [][]string{{"."}, {".", "--watch"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.WriteFile("go.mod", []byte("module app\n\ngo 1.27\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile("main.go", []byte(gracefulMain), 0o600); err != nil {
				t.Fatal(err)
			}
			out := &syncBuffer{}
			cmd := newServeCmd()
			cmd.SetArgs(args)
			cmd.SetOut(out)
			done := make(chan error, 1)
			go func() { done <- cmd.ExecuteContext(context.Background()) }()
			waitFor(t, out, "job started")
			if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("serve did not stop")
			}
			if !strings.Contains(out.String(), "job finished") {
				t.Errorf("the application was cut off:\n%s", out.String())
			}
		})
	}
}
