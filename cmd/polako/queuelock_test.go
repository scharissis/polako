package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeLockHolderEnv makes the test binary a second shift that only holds the
// queue lock: it takes the lock in this directory for the label in
// fakeLockHolderLabelEnv, says "held", and waits to be killed.
const (
	fakeLockHolderEnv      = "POLAKO_FAKE_LOCKHOLDER"
	fakeLockHolderLabelEnv = "POLAKO_FAKE_LOCKHOLDER_LABEL"
)

func fakeLockHolder(dir, label string) int {
	lock, err := takeQueueLock(dir, label, queueLockHolder("child", os.Getpid(), time.Now(), label), false)
	if err != nil {
		fmt.Println("refused:", err)
		return 1
	}
	defer lock.Close()
	fmt.Println("held")
	for {
		time.Sleep(time.Hour)
	}
}

// startLockHolder starts a real second process holding the lock, and waits
// for it to say so.
func startLockHolder(t *testing.T, dir, label string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(fakeCLI(t))
	cmd.Env = append(os.Environ(), fakeLockHolderEnv+"="+dir, fakeLockHolderLabelEnv+"="+label)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if strings.TrimSpace(line) != "held" {
		t.Fatalf("lock holder said %q (%v), want held", line, err)
	}
	return cmd
}

func assertOverlap(t *testing.T, err error, what string) {
	t.Helper()
	var overlap *queueOverlap
	if !errors.As(err, &overlap) {
		t.Fatalf("%s: got %v, want a refusal", what, err)
	}
	for _, want := range []string{"shift child", "pid ", "stop that shift", "-label disjoint"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: refusal %q doesn't name %q", what, err, want)
		}
	}
}

// Issue #889's three promises, held against a real second process: a second
// shift on the same queue refuses with the fix, a disjoint one runs, and a
// shift killed with SIGKILL holds nothing.
func TestQueueLockAcrossProcesses(t *testing.T) {
	t.Parallel()
	// A glob character class in the path, as a checkout's path may carry
	// (`*` and `?` aren't legal on Windows).
	dir := filepath.Join(t.TempDir(), "[client]")
	holder := startLockHolder(t, dir, "ready")

	_, err := takeQueueLock(dir, "Ready", "me", false)
	assertOverlap(t, err, "same label, other case")
	_, err = takeQueueLock(dir, "", "me", false)
	assertOverlap(t, err, "unfiltered beside a labelled shift")
	_, err = takeQueueLock(dir, "ready", "me", true)
	assertOverlap(t, err, "dry run on the same label")

	other, err := takeQueueLock(dir, "docs", "me", false)
	if err != nil {
		t.Fatalf("a disjoint label should run: %v", err)
	}
	other.Close()

	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = holder.Wait()
	again, err := takeQueueLock(dir, "ready", "me", false)
	if err != nil {
		t.Fatalf("a killed shift's lock should be free: %v", err)
	}
	again.Close()
}

// A probe looks with a shared lock, so a second probe mid-look doesn't
// mistake the first for a holder — two disjoint shifts starting together
// both probe work-all.lock.
func TestQueueLockProbesDontSeeEachOther(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	all := filepath.Join(dir, queueLockAllName)
	if err := os.WriteFile(all, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(all, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if held, err := tryLockFile(f, false); err != nil || held {
		t.Fatalf("first probe: held=%v err=%v", held, err)
	}
	lock, err := takeQueueLock(dir, "docs", "me", false)
	if err != nil {
		t.Fatalf("a probe mid-look refused a disjoint shift: %v", err)
	}
	lock.Close()
}

// An unfiltered shift overlaps every labelled one too.
func TestQueueLockUnfilteredHolderBlocksLabels(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	startLockHolder(t, dir, "")
	_, err := takeQueueLock(dir, "ready", "me", false)
	assertOverlap(t, err, "labelled beside an unfiltered shift")
	// A dry run in a checkout nobody locked yet finds nothing to refuse.
	if _, err := takeQueueLock(filepath.Join(dir, "never"), "", "me", true); err != nil {
		t.Fatalf("dry run with no lock dir: %v", err)
	}
	own := filepath.Join(dir, queueLockName("ready"))
	if _, err := os.Stat(own); err != nil {
		t.Fatalf("own lock file should exist after the refusal: %v", err)
	}
	// The refused shift let its own lock go, so it holds nothing back.
	if _, held, err := probeQueueLock(own); err != nil || held {
		t.Fatalf("refused shift still holds its lock (held=%v, err=%v)", held, err)
	}
}
