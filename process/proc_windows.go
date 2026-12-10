//go:build windows

package process

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

func shellCommand(ctx context.Context, line string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	// cmd.exe parses its own command line: pass the line unquoted.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `/d /s /c "` + line + `"`}
	return cmd
}

func prepare(cmd *exec.Cmd) {
	cmd.Cancel = func() error { kill(cmd); return nil }
}

func signal(cmd *exec.Cmd, sig os.Signal) error { return cmd.Process.Signal(sig) }

// terminate kills the process: Windows has no termination signal to send
// first.
func terminate(cmd *exec.Cmd, _ ...os.Signal) { kill(cmd) }

func kill(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func exitCode(cmd *exec.Cmd, _ error) int {
	if cmd.ProcessState == nil {
		return -1
	}
	return cmd.ProcessState.ExitCode()
}
