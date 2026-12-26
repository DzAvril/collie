//go:build unix

package nodetest

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

type procGroupHandle struct {
	mu     sync.Mutex
	pid    int
	reaped bool
}

// killProcGroupByPID sends SIGKILL to the process group identified by pid,
// refusing invalid PIDs (<=1) or our own PID/PGID, and normalizing ESRCH to
// os.ErrProcessDone so cancel races never surface spurious errors.
func killProcGroupByPID(pid int) error {
	if pid <= 1 || pid == os.Getpid() || pid == syscall.Getpgrp() {
		return nil
	}
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

func configureProcGroup(cmd *exec.Cmd) *procGroupHandle {
	h := &procGroupHandle{}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return h.killIfLive(cmd)
	}
	cmd.WaitDelay = DefaultWaitDelay
	return h
}

func (h *procGroupHandle) killIfLive(cmd *exec.Cmd) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reaped {
		return os.ErrProcessDone
	}
	pid := h.pid
	if pid == 0 && cmd != nil && cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	if pid == 0 {
		return nil
	}
	return killProcGroupByPID(pid)
}

func waitNoReap(pid int) {
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err == unix.EINTR {
			continue
		}
		return
	}
}

// waitAndKill waits for the direct child to exit without reaping its PID
// (WNOWAIT), kills any remaining processes in its process group while the
// zombie PID slot prevents reuse, and then calls cmd.Wait to reap and drain.
func (h *procGroupHandle) waitAndKill(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return cmd.Wait()
	}
	pid := cmd.Process.Pid
	h.mu.Lock()
	h.pid = pid
	h.mu.Unlock()

	waitNoReap(pid)

	h.mu.Lock()
	if !h.reaped {
		_ = killProcGroupByPID(pid)
		h.reaped = true
	}
	h.mu.Unlock()

	return cmd.Wait()
}
