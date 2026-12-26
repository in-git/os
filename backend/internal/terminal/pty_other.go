//go:build !linux

package terminal

import (
	"fmt"
	"os"
	"os/exec"
)

func startPTY(_, _ uint16, _ string) (*os.File, *exec.Cmd, error) {
	return nil, nil, fmt.Errorf("交互式终端仅支持 Linux 后端")
}

func resizePTY(_ *os.File, _, _ uint16) error {
	return nil
}

func terminatePTY(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
