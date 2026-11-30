//go:build e2e && !windows

package e2e

import (
	"os/exec"
	"syscall"
)

// ownTerminal makes the pty the child's controlling terminal, in a
// session of its own, as a shell does. Without it the kernel has no
// foreground process to signal, so a resize never reaches the binary
// as SIGWINCH; xpty leaves this to the caller.
func ownTerminal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
}
