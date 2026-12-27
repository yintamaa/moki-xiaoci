//go:build !darwin

package agent

import (
	"context"
	"os/exec"
)

func inheritChatProxy(context.Context, *exec.Cmd) {}
