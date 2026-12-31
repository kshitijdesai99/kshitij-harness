//go:build !darwin && !linux

package main

import (
	"context"
	"os"
)

func fileDevIno(_ os.FileInfo) (uint64, uint64) {
	return 0, 0
}

func watchDirEvents(ctx context.Context, _ string, _ func() bool) error {
	<-ctx.Done()
	return nil
}
