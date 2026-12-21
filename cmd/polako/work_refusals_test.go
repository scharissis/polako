package main

// Drain tests for refusals and permission parks, plus the auth-failed
// pickups that sit among them. The fake gh is in work_fakes_test.go.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Issue #157: a run blocked on an ungranted tool used to park with the same
// sentence as one that decided nothing, which is false reassurance — the run
// asked something, it was just never posted where a person would see it. It
// now gets its own category, a reason naming the actual fix, and — since
// retrying replays the identical session against the identical allowlist —
// parks on the first clean exit rather than spending the resume budget
// rediscovering the same wall.
func TestDrainParksAPermissionRefusalWithoutResuming(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "permissionblocked", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	cfg.shiftID = "shift99"
	cfg.logPath = "/tmp/fake-shift.log"
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a permission refusal must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkPermission {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkPermission)
	}

	out := buf.String()
	for _, want := range []string{
		"the run stopped to ask for a permission this allowlist does not grant",
		"-add-tools",
		// Both identifiers useless off this machine, and both log-only — see
		// the checks against the fake gh call log below.
		"`claude --resume sess-blocked` reopens #1's last run",
		"`polako stats -shift shift99` reports on this shift alone",
		"Full transcript, refused tool calls included: /tmp/fake-shift.log",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "Session started"); got != 1 {
		t.Errorf("%d runs dispatched, want 1 — resuming would only replay the same refusal\ngot:\n%s",
			got, out)
	}

	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	if want := "the run stopped to ask for a permission"; !strings.Contains(string(posted), want) {
		t.Errorf("no gh call carried the reason to the thread\ngot:\n%s", posted)
	}
	if want := "gh issue edit 1 --remove-label needs-human"; !strings.Contains(string(posted), want) {
		t.Errorf("the park comment should give the exact command to un-park the issue\ngot:\n%s", posted)
	}
	for _, unwanted := range []string{"sess-blocked", "shift99", "/tmp/fake-shift.log"} {
		if strings.Contains(string(posted), unwanted) {
			t.Errorf("a gh call carried an operator-only identifier %q to the thread\ngot:\n%s", unwanted, posted)
		}
	}
}

// Issue #595: an ssh-agent outage used to start a run per pickup that
// couldn't work — the skill stops at its own failed fetch since #493 — and
// park a healthy issue each time. Now an auth-failed pickup starts nothing and
// parks nothing: the drain waits a -poll and tries again, and once the agent
// is back the same issue runs.
func TestDrainHoldsAPickupWhileItsFetchCannotAuthenticate(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	_, checkout := upstream(t)
	cfg.dir = checkout
	// The shift-start sweep's fetch, then two pickups', each ghReads attempts.
	flakyGitAuth(t, &cfg, checkout, 3*ghReads)
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("an auth outage shorter than the limit must not end the drain: %v", err)
	}

	out := buf.String()
	if got := strings.Count(out, "trying the pickup again"); got != 2 {
		t.Errorf("held %d pickups, want 2\ngot:\n%s", got, out)
	}
	if got := strings.Count(out, "Session started"); got != 1 {
		t.Errorf("%d runs dispatched, want 1 — only the pickup whose fetch worked\ngot:\n%s", got, out)
	}
	if want := "Auth    polako's own git fetch failed to authenticate at 2 pickups this shift"; strings.Count(out, want) != 1 {
		t.Errorf("exit summary does not total the auth failures once\ngot:\n%s", out)
	}
	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	if strings.Contains(string(posted), "--add-label "+needsHumanLabel) {
		t.Errorf("an auth-failed pickup parked the issue\ngot:\n%s", posted)
	}
}

// The other half of #595: an outage that outlasts authHoldLimit pickups in a
// row stops the shift with the dead-remote guidance, still without a run or a
// park.
func TestDrainStopsAfterTooManyAuthFailedPickups(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	_, checkout := upstream(t)
	cfg.dir = checkout
	denyGitAuth(t, &cfg, checkout)
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	err := drain(context.Background(), cfg)
	if err == nil {
		t.Fatal("err = nil, want the shift stopped once the auth failures hit the limit")
	}
	for _, want := range []string{"could not fetch origin", "is the ssh-agent unlocked",
		fmt.Sprintf("failed to authenticate at %d pickups in a row", authHoldLimit)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error is missing %q:\n%v", want, err)
		}
	}
	out := buf.String()
	if got := strings.Count(out, "trying the pickup again"); got != authHoldLimit-1 {
		t.Errorf("held %d pickups before stopping, want %d\ngot:\n%s", got, authHoldLimit-1, out)
	}
	if strings.Contains(out, "Session started") {
		t.Errorf("a run was dispatched after an auth-failed fetch\ngot:\n%s", out)
	}
	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	if strings.Contains(string(posted), "--add-label "+needsHumanLabel) {
		t.Errorf("an auth-failed pickup parked the issue\ngot:\n%s", posted)
	}
}

// Issue #209: #126's actual shape — a refused tool_result mid-run, the CLI's
// own stated fact, with a clean final result that reads as ordinary prose
// (permissionRefusal's head anchor would miss it). Before this fix the run
// fell through to "produced nothing" and burned the clean-exit resume budget
// three times before parking as retries_exhausted; now the structural signal
// parks it on the first run, under the same permission category, with the
// refused command named for the operator.
func TestDrainParksARefusedToolResultWithoutResuming(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "toolrefused", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a refused tool_result must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkPermission {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkPermission)
	}

	out := buf.String()
	// Both raw commands are terminal detail — the aside — never withheld
	// there, path-bearing one included.
	for _, want := range []string{
		"curl -s https://example.com/status",
		"/Users/x/bin/tool --flag",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log should name the refused command %q\ngot:\n%s", want, out)
		}
	}
	// One run, not the clean-exit resume budget: resuming would only replay
	// the same session against the same allowlist and hit the same wall.
	if got := strings.Count(out, "Session started"); got != 1 {
		t.Errorf("%d runs dispatched, want 1\ngot:\n%s", got, out)
	}

	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	// The reason names the grantable entry ticket 3 (#432) derives from the
	// first refusal, and the footer repeats it.
	for _, want := range []string{
		"`Bash(curl:*)`",
		"-add-tools \"Bash(curl:*)\"",
		"Refused: Bash(curl:*)",
	} {
		if !strings.Contains(string(posted), want) {
			t.Errorf("no gh call carried %q to the thread\ngot:\n%s", want, posted)
		}
	}
	// Neither raw command, nor the path-bearing entry addToolsEntryThreadSafe
	// rejects, may reach the public issue thread — the same rule a worktree's
	// own local path already follows.
	for _, mustNotPost := range []string{
		"curl -s https://example.com/status",
		"/Users/x/bin/tool --flag",
		"Bash(/Users/x/bin/tool:*)",
	} {
		if strings.Contains(string(posted), mustNotPost) {
			t.Errorf("%q must not reach the public issue thread\ngot:\n%s", mustNotPost, posted)
		}
	}
}

// Claude Code 2.1.312 words a refused `cd` before git and a refused `$VAR`
// differently than the CLI this park was built against did, and says so in a
// permission_denied event too. Read off neither, the run parked as "produced
// nothing", and the thread learned nothing about why. Read off the event,
// it parks on the first run as a refusal, and the thread names both shapes
// without offering a grant, since none lifts either.
func TestDrainParksARefusalNoGrantLiftsWithoutResuming(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "toolrefusedshapes", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a refused call must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkPermission {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkPermission)
	}
	out := buf.String()
	if got := strings.Count(out, "Session started"); got != 1 {
		t.Errorf("%d runs dispatched, want 1 — a resume hits the same wall\ngot:\n%s", got, out)
	}
	if !strings.Contains(out, "cd /w && git status") {
		t.Errorf("the terminal should name the refused command\ngot:\n%s", out)
	}

	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	if want := "the run was refused a `cd` joined to git and a command with a `$VAR`, " +
		"which no `-add-tools` entry allows — the skill has to phrase them differently."; !strings.Contains(string(posted), want) {
		t.Errorf("no gh call carried %q to the thread\ngot:\n%s", want, posted)
	}
	// No grant fixes either, so none is offered — not in the reason, not in
	// a Refused: footer unpark would read back — and the raw commands stay
	// off the public thread.
	for _, mustNotPost := range []string{"-add-tools \"", "Refused:", "cd /w && git status", "git -C $W status"} {
		if strings.Contains(string(posted), mustNotPost) {
			t.Errorf("%q must not reach the issue thread\ngot:\n%s", mustNotPost, posted)
		}
	}
}

// Issue #433, end to end: a drain that
// parks two issues on the same derivable entry ends with one grants block,
// the union deduplicated, one `polako unpark -apply` line to clear either.
func TestDrainEndsWithAGrantsBlockAfterTwoPermissionParks(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "toolrefused", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a permission refusal must not end the drain: %v", err)
	}

	out := buf.String()
	for _, want := range []string{
		"#1 — parked: refused `Bash(curl:*)` ($0.10)",
		"#2 — parked: refused `Bash(curl:*)` ($0.10)",
		`Grants  -add-tools "Bash(curl:*)"`,
		"Grants  POLAKO_ADD_TOOLS=Bash(curl:*)",
		"Grants  polako unpark -apply",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("summary is missing %q\ngot:\n%s", want, out)
		}
	}
	// The full "Rerun with -add-tools" paragraph already ran once per park,
	// narrated above this block — it must not repeat inside it.
	if n := strings.Count(out, "Rerun with"); n != 2 {
		t.Errorf(`"Rerun with" appears %d times, want exactly 2 (once per park's own narration), `+
			"not a third copy in the summary\ngot:\n%s", n, out)
	}
}

// Issue #461: #402 and #318's actual shape — a refused tool_result the run
// worked around, with successful tool calls and a calm final word after it.
// Before this fix the refusal parked the issue on the spot, throwing away
// finished work (#402: 14 commits and a completed review gate, with only the
// eval and the PR left). Now it gets the same clean-exit resume any other
// run with work on disk gets, and only parks once that shared ceiling is
// spent — still blaming the refusal, not the ceiling that actually stopped
// the resuming.
func TestDrainResumesAWorkedAroundRefusalThenParksOnPermission(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "toolrefusedrecovered", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	leftBehind(t, &cfg)
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a worked-around refusal must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkPermission {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkPermission)
	}

	out := buf.String()
	// The shared clean-exit ceiling is 2: this fake reruns identically on
	// every dispatch, so the run resumes twice before the third dispatch's
	// classification finally parks it — proof the refusal alone did not park
	// it early the way TestDrainParksARefusedToolResultWithoutResuming's
	// unrecovered #126 shape still does.
	if got := strings.Count(out, "Session started"); got != 3 {
		t.Errorf("%d runs dispatched, want 3 (resumed twice before the ceiling)\ngot:\n%s", got, out)
	}
	for _, want := range []string{
		// The truthful, worked-around wording (ticket 3, #432): a hedge, not
		// a confident "the run stopped to ask" — the run kept going, so the
		// eventual park doesn't lead by blaming the tool. "cd /w && gofmt
		// -l ." holds a "&&", so addToolsEntry can derive nothing from it and
		// the reason falls back to the fixed pointer at the terminal. This
		// fake redispatches identically on every resume, so the same
		// refusal is drawn three times (the first run, then two resumes)
		// and the count accumulates across all of them, not just the last.
		"the run opened no PR, and was refused 3 calls along the way",
		"it kept going afterward, so a wider grant may not be the blocker",
		"the run stopped to ask for a permission this allowlist does not grant",
		"it has been resumed 2 times after ending a turn without opening a PR " +
			"and has still not opened one, which needs a human",
		"refused: Bash: cd /w && gofmt -l .; Bash: cd /w && gofmt -l .; " +
			"Bash: cd /w && gofmt -l . — final message: Committed the fix; ending here.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	if strings.Contains(out, "the run completed without opening a PR") {
		t.Errorf("parked with the generic reason despite the deferred refusal\ngot:\n%s", out)
	}

	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	if want := "the run opened no PR, and was refused 3 calls along the way"; !strings.Contains(string(posted), want) {
		t.Errorf("no gh call carried the reason to the thread\ngot:\n%s", posted)
	}
	// The refused command and the run's own final message are terminal-only.
	for _, mustNotPost := range []string{"cd /w && gofmt -l .", "Committed the fix; ending here."} {
		if strings.Contains(string(posted), mustNotPost) {
			t.Errorf("%q must not reach the public issue thread\ngot:\n%s", mustNotPost, posted)
		}
	}
}

// Issue #390 itself, for ticket 3 (#432): two refusals (one grantable, one
// ungrantable), a successful call after the last one, and a calm final
// message that was the actual diagnosis (an unreachable SSH agent) rather
// than an ask. #390's own park said "grant a tool" — granting `Bash(ssh:*)`
// would have fixed nothing. This asserts the eventual park instead leads
// with the hedge and keeps the run's own words where an operator can read
// them, off the public thread.
func TestDrainNamesTheRealMessageOnAMisdiagnosedWorkedAroundRefusal(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "toolrefused390", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	leftBehind(t, &cfg)
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a worked-around refusal must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkPermission {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkPermission)
	}

	out := buf.String()
	finalMsg := "git fetch origin keeps failing here — looks like the SSH agent isn't reachable from this session."
	// This fake redispatches identically on every resume (two refusals per
	// dispatch), and the shared clean-exit ceiling resumes it twice before
	// parking on the third — so the count accumulates across all three
	// dispatches (6), not just the last (2): the exact gap ticket 3's own
	// review caught, an immediate park that used to see only its own run's
	// refusals and silently drop what an earlier resume had deferred.
	oneRound := "Bash: ssh -T git@github.com; Bash: git fetch origin 2>&1; echo RC=$?"
	for _, want := range []string{
		"the run opened no PR, and was refused 6 calls along the way",
		"it kept going afterward, so a wider grant may not be the blocker",
		// The grantable refusal still drives the advice, hedged rather than
		// dropped — granting it would have fixed nothing in #390's own case,
		// but the stream can't tell that apart from a run it would fix.
		"but if it is: the run was refused `Bash(ssh:*)`. Rerun with `-add-tools \"Bash(ssh:*)\"`",
		"refused: " + oneRound + "; " + oneRound + "; " + oneRound + " — final message: " + finalMsg,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}

	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	for _, want := range []string{
		"the run opened no PR, and was refused 6 calls along the way",
		"Refused: Bash(ssh:*)",
	} {
		if !strings.Contains(string(posted), want) {
			t.Errorf("no gh call carried %q to the thread\ngot:\n%s", want, posted)
		}
	}
	// The commands and the run's own final message are terminal-only detail.
	for _, mustNotPost := range []string{"ssh -T git@github.com", "git fetch origin 2>&1", finalMsg} {
		if strings.Contains(string(posted), mustNotPost) {
			t.Errorf("%q must not reach the public issue thread\ngot:\n%s", mustNotPost, posted)
		}
	}
}

// Issue #432's own review: a worked-around refusal (run 1) defers to a
// resume, and that resume hits a *different* refusal it does not recover
// from — #126's shape landing straight into the immediate-park branch,
// which used to build its reason and aside from only that run's own
// refusals, silently dropping whatever an earlier resume had deferred. This
// asserts both refusals — run 1's deferred one and run 2's own — reach the
// park.
func TestDrainMergesADeferredRefusalIntoALaterImmediatePark(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "toolrefusedrecoveredthenrefusedagain", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	leftBehind(t, &cfg)
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a refused resume must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkPermission {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkPermission)
	}
	// One dispatch, one resume: the second refusal has nothing to recover
	// from, so the immediate-park branch fires straight away rather than
	// spending the clean-exit resume budget.
	out := buf.String()
	if got := strings.Count(out, "Session started"); got != 2 {
		t.Errorf("%d runs dispatched, want 2\ngot:\n%s", got, out)
	}
	for _, want := range []string{
		// Confident wording, not the worked-around hedge: this run's own
		// ending is #126's shape (refused, nothing recovered), even though
		// an earlier resume of this same issue worked around a refusal of
		// its own.
		"the run was refused `Bash(rm:*)`",
		`Rerun with ` + "`" + `-add-tools "Bash(rm:*)"` + "`",
		// Run 1's deferred refusal — "cd /w && gofmt -l ." — still reaches
		// the terminal aside alongside run 2's own "rm -rf /tmp/x".
		"refused: Bash: cd /w && gofmt -l .; Bash: rm -rf /tmp/x",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}

	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	if want := "Refused: Bash(rm:*)"; !strings.Contains(string(posted), want) {
		t.Errorf("no gh call carried %q to the thread\ngot:\n%s", want, posted)
	}
	for _, mustNotPost := range []string{"cd /w && gofmt -l .", "rm -rf /tmp/x"} {
		if strings.Contains(string(posted), mustNotPost) {
			t.Errorf("%q must not reach the public issue thread\ngot:\n%s", mustNotPost, posted)
		}
	}
}

// Issue #461's crash-arm gap: a worked-around refusal defers to a resume
// (afterCleanExit), but if that resume then crashes instead of ending
// cleanly again, giveUpAfterCrash used to park with the generic crash
// message once the retry budget was spent, silently dropping the refusal.
func TestDrainNamesTheDeferredRefusalWhenTheResumeThenCrashes(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "toolrefusedrecoveredthencrash", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	cfg.retries = 1
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	leftBehind(t, &cfg)
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a crashing resume must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkPermission {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkPermission)
	}

	out := buf.String()
	// The clean-exit resume, then two crashes: -retries 1 forgives one before
	// giveUpAfterCrash takes over.
	if got := strings.Count(out, "Session started"); got != 3 {
		t.Errorf("%d runs dispatched, want 3\ngot:\n%s", got, out)
	}
	for _, want := range []string{
		// Leads with the refusal, same as afterCleanExit's own park — the
		// crash count still gets a clause, but it no longer leads.
		"the run opened no PR, and was refused 1 call along the way",
		"claude crashed and 1 resume attempts failed",
		"refused: Bash: cd /w && gofmt -l . — final message: Committed the fix; ending here.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	askAt := strings.Index(out, "the run opened no PR, and was refused 1 call along the way")
	crashAt := strings.Index(out, "claude crashed and 1 resume attempts failed")
	if askAt < 0 || crashAt < 0 || askAt > crashAt {
		t.Errorf("the park reason must lead with the refusal and trail with the crash count\ngot:\n%s", out)
	}
}

// Issue #461's ledger-clearing fix: deferredPermissionDetail must not outlive
// a fresh start. Under -strict-order, a worked-around refusal's resume can
// itself ask an unrelated question, which the same processIssue call waits
// out and folds in — reusing the same ledger, not a fresh one. A later,
// unrelated park (the shared clean-exit ceiling, spent on two runs that never
// saw a refusal at all) must not still blame the resolved one.
func TestDrainClearsTheDeferredRefusalOnceAQuestionIsAnswered(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "toolrefusedrecoveredthenquestionthenclean", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		Labels: []string{awaitingAnswerLabel},
	})
	cfg.strictOrder = true
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	leftBehind(t, &cfg)
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a question round must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkRetries {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkRetries)
	}

	out := buf.String()
	// The worked-around refusal, the question round's own run, and two more
	// clean exits before the shared ceiling parks it.
	if got := strings.Count(out, "Session started"); got != 4 {
		t.Errorf("%d runs dispatched, want 4\ngot:\n%s", got, out)
	}
	if want := "Somebody replied on #1 — re-running to fold the answers in"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if want := "the run completed without opening a PR; it has been resumed 2 times " +
		"after ending a turn without opening a PR and has still not opened one, " +
		"which needs a human"; !strings.Contains(out, want) {
		t.Errorf("log is missing the generic park reason %q\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "the run stopped to ask for a permission this allowlist does not grant") {
		t.Errorf("parked still blaming the resolved refusal\ngot:\n%s", out)
	}
}

// Issue #182: the ask does not have to be the run's last word. On #169 it
// landed in a turn partway through and the run wrapped up on a sentence the
// head anchor could not catch, so the issue parked as "no PR and no questions".
// A permission ask read off any turn now names the fix in the park reason —
// without changing that the issue parks, or when.
func TestDrainNamesAPermissionAskMadeMidRun(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "permissionmidrun", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a permission ask must not end the drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkPermission {
		t.Fatalf("terminal record = %+v, want needs_human / %s", recs, parkPermission)
	}

	out := buf.String()
	for _, want := range []string{
		"the run stopped to ask for a permission this allowlist does not grant",
		"-add-tools",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	// Nothing was on disk, so nothing to resume — and the generic "produced
	// nothing" sentence must not be what a person is left with.
	if strings.Contains(out, "the run completed without opening a PR") {
		t.Errorf("parked with the generic reason despite a permission ask\ngot:\n%s", out)
	}
	if got := strings.Count(out, "Session started"); got != 1 {
		t.Errorf("%d runs dispatched, want 1\ngot:\n%s", got, out)
	}
}
