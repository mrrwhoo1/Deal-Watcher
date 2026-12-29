//go:build windows

package notify

import (
	"context"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// newHiddenCmd starts helper processes without creating a visible console window.
func newHiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}
