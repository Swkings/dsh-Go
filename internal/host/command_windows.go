package host

import (
	"context"
	"os/exec"
	"syscall"
)

// Node's console would otherwise flash during each probe and CLI operation.
func nodeCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
