package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The queue lock keeps two `work` shifts in one checkout off the same queue
// (issue #889). Two shifts both waiting on one PR both pick the next issue the
// moment it merges, both run the skill in the same worktree, and one parks an
// issue the other was working. Disjoint labels still run side by side — that
// trade stays the operator's — so the lock is per queue, not per checkout.
//
// It is an OS lock that dies with the process, never state: a file a killed
// shift left behind isn't held, so the next shift takes it at once. The
// holder's details in the file are read only for the refusal message. Two
// checkouts or two machines don't share it; docs/teams.md keeps the
// disjoint-label rule for those.

// queueLockDir is where the lock files live: under the checkout's git common
// dir, so every worktree of one clone — and only that clone — shares them.
func queueLockDir(ctx context.Context, cfg config) (string, error) {
	out, err := git(ctx, cfg, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(string(out))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cfg.dir, dir)
	}
	return filepath.Join(dir, "polako"), nil
}

const (
	queueLockPrefix  = "work-"
	queueLockAllName = queueLockPrefix + "all.lock"
)

// queueLockName is one file per queue. Labels are case-insensitive on GitHub,
// and hex keeps any label a legal file name on every platform.
func queueLockName(label string) string {
	if label == "" {
		return queueLockAllName
	}
	return queueLockPrefix + "label-" + hex.EncodeToString([]byte(strings.ToLower(label))) + ".lock"
}

// queueOverlap is a refusal: another shift holds a queue this one overlaps.
type queueOverlap struct {
	holder string // the holder's details, as its file had them
}

func (e *queueOverlap) Error() string {
	who := "another polako work shift"
	if e.holder != "" {
		who += " (" + e.holder + ")"
	}
	return who + " is already working this queue in this checkout, and two shifts on one queue pick the same issue — " +
		"stop that shift, or give this one a -label disjoint from it"
}

// refusalView keeps queueOverlap its own type — takeQueueLock's callers
// match it with errors.As — while still rendering as a refusal.
func (e *queueOverlap) refusalView() *fixError {
	reason := "Two shifts on one queue pick the same issue."
	if e.holder != "" {
		reason = "Held by " + e.holder + ". " + reason
	}
	return &fixError{
		plain:    e.Error(),
		headline: "Another shift is already working this queue",
		reason:   reason,
		fixes:    []fixStep{{"Stop that shift, or give this one its own label", "polako work -label <other>"}},
		docs:     "docs/reference.md",
	}
}

// queueLock is a held lock. Close releases it; so does the process ending.
type queueLock struct{ f *os.File }

func (l *queueLock) Close() error {
	if l == nil || l.f == nil {
		return nil
	}
	_ = unlockFile(l.f)
	return l.f.Close()
}

// takeQueueLock takes this shift's queue lock, then checks every queue it
// overlaps: the same label, or either side unfiltered. Its own lock goes
// first, so two shifts starting together can't both pass the check — at
// worst both refuse. A *queueOverlap error is a refusal; any other error
// means the lock couldn't be taken at all, and the caller carries on without
// one. probeOnly (a dry run) holds nothing and writes nothing.
func takeQueueLock(dir, label, holder string, probeOnly bool) (*queueLock, error) {
	own := filepath.Join(dir, queueLockName(label))
	var lock *queueLock
	if probeOnly {
		if info, held, err := probeQueueLock(own); err != nil {
			return nil, err
		} else if held {
			return nil, &queueOverlap{holder: info}
		}
	} else {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(own, os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			return nil, err
		}
		held, err := takeOwnLock(f)
		if err != nil || held {
			info := readHolder(f)
			f.Close()
			if err != nil {
				return nil, err
			}
			return nil, &queueOverlap{holder: info}
		}
		lock = &queueLock{f: f}
		// Written before the overlap checks, not after: a shift refused in
		// that gap would otherwise read the last, long-gone holder's line.
		// Only for the message a refused shift prints; nothing decides on it.
		if err := f.Truncate(0); err == nil {
			_, _ = f.WriteAt([]byte(holder), 0)
		}
	}
	others, err := overlappingLocks(dir, label, own)
	if err != nil {
		lock.Close()
		return nil, err
	}
	for _, path := range others {
		info, held, err := probeQueueLock(path)
		if err != nil {
			lock.Close()
			return nil, err
		}
		if held {
			lock.Close()
			return nil, &queueOverlap{holder: info}
		}
	}
	return lock, nil
}

// takeOwnLock takes the exclusive lock, retrying for a moment: another
// shift's probe holds a shared lock for the instant it takes to look, and
// that probe is not a holder this shift should refuse over.
func takeOwnLock(f *os.File) (held bool, err error) {
	for range 5 {
		if held, err = tryLockFile(f, true); err != nil || !held {
			return held, err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return held, nil
}

// overlappingLocks lists the other lock files a queue overlaps: a labelled
// queue overlaps the unfiltered one; the unfiltered one overlaps them all.
func overlappingLocks(dir, label, own string) ([]string, error) {
	if label != "" {
		return []string{filepath.Join(dir, queueLockAllName)}, nil
	}
	// ReadDir, not Glob: a checkout path holding `[` or `*` would turn a glob
	// pattern into something that matches none of these files.
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // a dry run in a checkout no shift ever locked
	}
	if err != nil {
		return nil, err
	}
	var others []string
	for _, e := range entries {
		name := e.Name()
		p := filepath.Join(dir, name)
		if strings.HasPrefix(name, queueLockPrefix) && strings.HasSuffix(name, ".lock") && p != own {
			others = append(others, p)
		}
	}
	return others, nil
}

// probeQueueLock says whether some process holds path, holding it only for
// the instant it takes to ask. A missing file is a queue nobody ever locked.
func probeQueueLock(path string) (info string, held bool, err error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	held, err = tryLockFile(f, false)
	if err != nil {
		return "", false, err
	}
	if !held {
		_ = unlockFile(f)
		return "", false, nil
	}
	return readHolder(f), true, nil
}

// readHolder reads the holder's one line back, for the refusal message only.
func readHolder(f *os.File) string {
	buf := make([]byte, 512)
	n, _ := f.ReadAt(buf, 0)
	return strings.TrimSpace(string(buf[:n]))
}

// queueLockHolder is what a holder writes about itself: enough to find the
// shift and stop it.
func queueLockHolder(shiftID string, pid int, started time.Time, label string) string {
	return fmt.Sprintf("shift %s, pid %d, started %s, on %s", shiftID, pid, started.Format("2006-01-02 15:04"), queueScope(label))
}

// workQueueLock is workGates' half: take the lock for cfg's queue, store it
// on cfg for run to release, and turn an overlap into a refusal (a note on a
// dry run). A lock that can't be taken at all only warns — the shift runs
// unlocked, as every shift did before the lock existed.
func workQueueLock(ctx context.Context, cfg *config) error {
	dir, err := queueLockDir(ctx, *cfg)
	if err == nil {
		var lock *queueLock
		lock, err = takeQueueLock(dir, cfg.label, queueLockHolder(cfg.shiftID, os.Getpid(), time.Now(), cfg.label), cfg.dryRun)
		if err == nil {
			cfg.queueLock = lock
			return nil
		}
	}
	var overlap *queueOverlap
	if errors.As(err, &overlap) {
		return refuseOrNote(*cfg, err, cfg.dryRun)
	}
	cfg.narrate(sevWarning, "Could not take the queue lock, so nothing stops a second shift on this queue: %v", err)
	return nil
}
