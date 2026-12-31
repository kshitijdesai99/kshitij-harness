//go:build linux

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
	inFD, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		return err
	}
	defer unix.Close(inFD)

	wd, err := unix.InotifyAddWatch(inFD, dir, unix.IN_MOVED_TO|unix.IN_CLOSE_WRITE)
	if err != nil {
		return err
	}
	defer unix.InotifyRmWatch(inFD, uint32(wd))

	var pipeFDs [2]int
	if err := unix.Pipe2(pipeFDs[:], unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
		return err
	}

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

	buf := make([]byte, 4096)
	for {
		pfds := []unix.PollFd{
			{Fd: int32(inFD), Events: unix.POLLIN},
			{Fd: int32(pipeFDs[0]), Events: unix.POLLIN},
		}
		_, err := unix.Poll(pfds, -1)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return err
		}
		if pfds[1].Revents != 0 {
			return nil
		}
		if pfds[0].Revents&unix.POLLIN != 0 {
			for {
				if _, rerr := unix.Read(inFD, buf); rerr != nil {
					break
				}
			}
			if onEvent() {
				return nil
			}
		}
	}
}
