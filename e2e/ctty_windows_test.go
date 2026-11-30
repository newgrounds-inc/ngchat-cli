//go:build e2e && windows

package e2e

import "os/exec"

// ownTerminal is a no-op on Windows: ConPTY attaches the console itself
// and delivers resizes as console events.
func ownTerminal(*exec.Cmd) {}
