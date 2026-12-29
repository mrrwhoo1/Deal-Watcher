//go:build !windows

package notify

import (
	"context"
	"os/exec"
)

func newHiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
