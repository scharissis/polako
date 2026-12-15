//go:build !windows

package main

// Not on Windows, where SIGTERM cannot be delivered at all. The constant
// compiles there and is simply never raised, which is the whole reason naming
// it in shutdownSignals costs the cross-compile nothing.

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The portable test says SIGTERM is in the list; this one says the list is
// wired to something. It matters because cancelling the context is the only
// thing that kills the running claude: exec.CommandContext holds the child, and
// a supervisor killed without cancelling leaves it behind, still able to push a
// branch and open a PR behind a restarted drain's back.
func TestSigtermCancelsTheRun(t *testing.T) {
	t.Parallel()
	// Checked before raising anything. With SIGTERM absent from the list
	// nothing would catch it and the default disposition would take the whole
	// test binary down — a regression should fail by name, not by killing the
	// suite from under the other tests.
	if !slices.Contains(shutdownSignals(), os.Signal(syscall.SIGTERM)) {
		t.Fatal("shutdownSignals() does not carry SIGTERM, so raising it here would " +
			"kill the test process rather than test anything")
	}

	ctx, stop := signal.NotifyContext(context.Background(), shutdownSignals()...)
	defer stop()

	// Raised at this very process, so nothing here needs a shell, a child or a
	// clock to reach the handler installed above.
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatalf("raising SIGTERM at this process: %v", err)
	}

	select {
	case <-ctx.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("SIGTERM did not cancel the context, so a running claude would outlive the supervisor")
	}
}

// A terminal's Ctrl+C reaches gh and git as well as polako, and a child can
// die of it before polako's own handler cancels the context. That death has
// to read as the interrupt: read as gh failing, it got retried, or diagnosed
// as a checkout git can't read.
func TestCaptureReadsAChildKilledByCtrlCAsTheInterrupt(t *testing.T) {
	t.Parallel()
	bin := fakeCLI(t) // built before the clock starts: the first call compiles it
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The handler landing after the child is dead but inside signalGrace.
	// On a box slow enough that the child outlives this, the context kills
	// it instead and the test passes without reaching the grace. It can't
	// fail falsely.
	time.AfterFunc(100*time.Millisecond, cancel)
	_, err := capture(ctx, t.TempDir(), fakeEnv(fakeClaudeEnv, "diesofsigint"), bin)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("capture = %v, want context.Canceled", err)
	}
}

// The grace is only a wait. A child killed by something else, with no
// shutdown on the way, still fails as itself.
func TestCaptureKeepsAChildKilledByASignalAloneAsAFailure(t *testing.T) {
	t.Parallel()
	_, err := capture(context.Background(), t.TempDir(), fakeEnv(fakeClaudeEnv, "diesofsigint"), fakeCLI(t))
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("capture = %v, want the child's own failure", err)
	}
	if !strings.Contains(err.Error(), "signal: interrupt") {
		t.Errorf("capture = %v, want it to name the signal", err)
	}
}
