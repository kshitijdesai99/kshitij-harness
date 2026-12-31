//go:build darwin

package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

func fileDevIno(info os.FileInfo) (uint64, uint64) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		return uint64(st.Dev), uint64(st.Ino)
	}
	return 0, 0
}

func watchDirEvents(ctx context.Context, dir string, onEvent func() bool) error {
	dirFD, err := unix.Open(dir, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		dirFD, err = unix.Open(dir, unix.O_RDONLY|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
	}
	defer unix.Close(dirFD)

	kq, err := unix.Kqueue()
	if err != nil {
		return err
	}
	defer unix.Close(kq)
	unix.CloseOnExec(kq)

	var pipeFDs [2]int
	if err := unix.Pipe(pipeFDs[:]); err != nil {
		return err
	}
	unix.CloseOnExec(pipeFDs[0])
	unix.CloseOnExec(pipeFDs[1])

	done := make(chan struct{})
	var cancelWG sync.WaitGroup
	cancelWG.Add(1)
	go func() {
		defer cancelWG.Done()
		select {
		case <-ctx.Done():
			_, _ = unix.Write(pipeFDs[1], []byte{1})
		case <-done:
		}
	}()
	defer func() {
		close(done)
		cancelWG.Wait()
		_ = unix.Close(pipeFDs[0])
		_ = unix.Close(pipeFDs[1])
	}()

	changes := []unix.Kevent_t{
		{
			Ident:  uint64(dirFD),
			Filter: unix.EVFILT_VNODE,
			Flags:  unix.EV_ADD | unix.EV_ENABLE | unix.EV_CLEAR,
			Fflags: unix.NOTE_WRITE | unix.NOTE_RENAME | unix.NOTE_ATTRIB,
		},
		{
			Ident:  uint64(pipeFDs[0]),
			Filter: unix.EVFILT_READ,
			Flags:  unix.EV_ADD | unix.EV_ENABLE,
		},
	}
	if _, err := unix.Kevent(kq, changes, nil, nil); err != nil {
		return err
	}

	events := make([]unix.Kevent_t, 4)
	for {
		n, err := unix.Kevent(kq, nil, events, nil)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return err
		}
		for i := 0; i < n; i++ {
			ev := events[i]
			if int(ev.Ident) == pipeFDs[0] {
				return nil
			}
			if int(ev.Ident) == dirFD {
				if onEvent() {
					return nil
				}
			}
		}
	}
}
