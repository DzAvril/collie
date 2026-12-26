//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package nodetest

import "golang.org/x/sys/unix"

func waitNoReap(pid int) bool {
	kq, err := unix.Kqueue()
	if err != nil {
		return false
	}
	defer unix.Close(kq)

	ev := unix.Kevent_t{
		Ident:  uint64(pid),
		Filter: unix.EVFILT_PROC,
		Flags:  unix.EV_ADD | unix.EV_ONESHOT,
		Fflags: unix.NOTE_EXIT,
	}
	events := make([]unix.Kevent_t, 1)
	for {
		n, err := unix.Kevent(kq, []unix.Kevent_t{ev}, events, nil)
		if err == unix.EINTR {
			continue
		}
		if err == unix.ESRCH {
			// Process already exited / zombie before kevent registration.
			return true
		}
		if err != nil {
			return false
		}
		return n > 0
	}
}
