//go:build !unix

package nodetest

import "os/exec"

func killProcGroup(cmd *exec.Cmd) error {
	return nil
}

func configureProcGroup(cmd *exec.Cmd) {
	cmd.WaitDelay = DefaultWaitDelay
}
