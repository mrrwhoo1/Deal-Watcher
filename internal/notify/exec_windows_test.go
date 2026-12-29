//go:build windows

package notify

import (
	"context"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsHiddenCmdNoConsole(t *testing.T) {
	cmd := newHiddenCmd(context.Background(), "powershell", "-NoProfile")
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatal("expected CREATE_NO_WINDOW on child process")
	}
}
