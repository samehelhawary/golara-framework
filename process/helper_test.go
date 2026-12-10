package process

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain doubles as a portable helper program: with PROCESS_HELPER=1
// the test binary runs the operations in its arguments instead of tests.
//
//	out:TEXT   writes TEXT and a newline to standard output
//	err:TEXT   writes TEXT and a newline to standard error
//	sleep:DUR  sleeps
//	exit:N     exits with N
//	cat        copies standard input to standard output
//	env:NAME   writes the variable's value and a newline
//	pwd        writes the working directory and a newline
func TestMain(m *testing.M) {
	if os.Getenv("PROCESS_HELPER") != "1" {
		os.Exit(m.Run())
	}
	for _, op := range os.Args[1:] {
		name, arg, _ := strings.Cut(op, ":")
		switch name {
		case "out":
			fmt.Println(arg)
		case "err":
			fmt.Fprintln(os.Stderr, arg)
		case "sleep":
			d, _ := time.ParseDuration(arg)
			time.Sleep(d)
		case "exit":
			n, _ := strconv.Atoi(arg)
			os.Exit(n)
		case "cat":
			_, _ = io.Copy(os.Stdout, os.Stdin)
		case "env":
			fmt.Println(os.Getenv(arg))
		case "pwd":
			wd, _ := os.Getwd()
			fmt.Println(wd)
		}
	}
	os.Exit(0)
}

// helper returns a pending process running the helper operations.
func helper(f *Factory, ops ...string) *Pending {
	return f.Command(os.Args[0], ops...).Env(helperEnv)
}

// helperEnv makes the test binary a helper. It also turns off the race
// detector's one-second sleep at exit, which idle timeouts would see.
var helperEnv = map[string]string{"PROCESS_HELPER": "1", "GORACE": "atexit_sleep_ms=0"}
