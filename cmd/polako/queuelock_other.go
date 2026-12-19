//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly || windows)

package main

import (
	"errors"
	"os"
)

// No platform polako ships for lands here. Anywhere else the lock is simply
// absent: takeQueueLock warns and the shift runs, as it did before the lock.
func tryLockFile(*os.File, bool) (bool, error) { return false, errors.ErrUnsupported }

func unlockFile(*os.File) error { return nil }
