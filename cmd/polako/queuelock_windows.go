//go:build windows

package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// The stdlib syscall package declares neither call, so they come straight
// from kernel32 — still nothing but the standard library.
var (
	modKernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modKernel32.NewProc("LockFileEx")
	procUnlockFileEx = modKernel32.NewProc("UnlockFileEx")
)

const (
	lockfileFailImmediately = 0x1
	lockfileExclusiveLock   = 0x2
	errorLockViolation      = syscall.Errno(33)
)

// lockOverlapped names the one byte locked, far past any content. Windows
// locks are mandatory, so locking byte 0 would stop a refused shift reading
// the holder's details back for its message.
func lockOverlapped() *syscall.Overlapped {
	return &syscall.Overlapped{Offset: 0xFFFFFFF0, OffsetHigh: 0x7FFFFFFF}
}

// tryLockFile takes a LockFileEx lock without waiting — exclusive for a
// holder, shared for a probe, so two probes never see each other as a
// holder. Windows releases it when the process ends, killed or not.
func tryLockFile(f *os.File, exclusive bool) (held bool, err error) {
	flags := uintptr(lockfileFailImmediately)
	if exclusive {
		flags |= lockfileExclusiveLock
	}
	r, _, e := procLockFileEx.Call(f.Fd(), flags, 0, 1, 0, uintptr(unsafe.Pointer(lockOverlapped())))
	if r != 0 {
		return false, nil
	}
	if errors.Is(e, errorLockViolation) {
		return true, nil
	}
	return false, e
}

func unlockFile(f *os.File) error {
	r, _, e := procUnlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(lockOverlapped())))
	if r == 0 {
		return e
	}
	return nil
}
