package main

// The drain loop is mostly GitHub bookkeeping, and the behaviour worth proving
// — one dead issue must not end the session — only shows up across several
// issues. So the test binary impersonates `gh` the same way it already
// impersonates `claude`: no network, no gh installed, no shell scripts.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// fakeGhEnv points the fake gh at the JSON file holding its pretend
// repository. Every gh call is a separate process, so the state has to live
// somewhere both the drain's writes and its reads can see.
const fakeGhEnv = "POLAKO_FAKE_GH"

// ghSubcommands are the first arguments that mean "this invocation is gh".
// The test process exports both fake-CLI variables at once and children
// inherit them, so argv is what tells the two impersonations apart.
var ghSubcommands = []string{"repo", "issue", "pr", "label", "api", "release"}

// ghState is the whole of a pretend repository.
type ghState struct {
	Repo string `json:"repo"`
	// URL is what `repo view --json url` reports: gh's own address for the
	// repository, which a shift points an SSH origin at (gitauth.go). Empty
	// leaves the field out, as a gh that never sends it would.
	URL string `json:"url,omitempty"`
	// Visibility is what queueGate reads; empty stands for PRIVATE so the many
	// tests that predate the gate keep describing the ungated private case.
	Visibility string                `json:"visibility"`
	Issues     map[string]*fakeIssue `json:"issues"`
	PRs        map[string]*fakePR    `json:"prs"`    // keyed by head branch, or owner:branch (headBranch)
	Labels     []string              `json:"labels"` // labels the repo has defined
	// LabelDescriptions holds each label's own description, keyed by name —
	// `label create --description` and `label edit --description` both
	// write it, `gh api .../labels/<name>` and `gh api .../labels` both read
	// it. Absent for a label with no recorded description (the empty
	// string, same as a real one that was never given one).
	LabelDescriptions map[string]string `json:"label_descriptions"`
	// Milestones are the titles the repo has defined, which is all `plan`
	// preflight's ensureMilestone reads or appends to.
	Milestones []string `json:"milestones"`
	// NoSubIssues is a gh too old for `gh issue create --parent`: the
	// capability probe's --help output omits the flag, and a plan run works
	// flat.
	NoSubIssues bool `json:"no_sub_issues"`

	// PublishedRef is the marketplace.json `ref` publishedVersion's own read
	// answers with, in the real file's "polako--vX.Y.Z" shape — empty (the
	// default) answers as though the file could not be read, since only
	// `update`'s own tests have a reason to set it.
	PublishedRef string `json:"published_ref"`

	// IssuesEnabled is what `hasIssuesEnabled` reports on `repo view`, read
	// only by `setup`. nil stands for true — the common case, and the one
	// every fixture predating this field describes without setting it.
	IssuesEnabled *bool `json:"issues_enabled"`
	// DenyLabelCreate is a token with no write access to the repository:
	// `label create` fails every time, the way gh's own HTTP 403 does, so
	// applySetup's test can prove its refusal message never repeats the raw
	// gh stderr.
	DenyLabelCreate bool `json:"deny_label_create"`
	// NoIssuesEnabledField is a gh too old for `hasIssuesEnabled`: it rejects
	// the whole `repo view --json` set that names it, before it asks GitHub
	// anything, the same shape OldGh and NoParentField already take for their
	// own fields.
	NoIssuesEnabledField bool `json:"no_issues_enabled_field"`

	// DeleteBranchOnMerge is what `deleteBranchOnMerge` reports on `repo
	// view`, read only by `setup`'s advice row.
	DeleteBranchOnMerge bool `json:"delete_branch_on_merge"`
	// NoDeleteBranchOnMergeField is a gh too old for `deleteBranchOnMerge` —
	// the same rejection shape NoIssuesEnabledField takes for its own field.
	NoDeleteBranchOnMergeField bool `json:"no_delete_branch_on_merge_field"`
	// BranchProtected and NoAdminAccess are setup's branch-protection row:
	// `gh api .../branches/<default>/protection` answers 200 (protected), 404
	// (BranchProtected false, the default) or 403 (NoAdminAccess true — a
	// token without admin can't tell either way). BranchProtectionPlanGated
	// is the other 403: a private repo on the free plan, whatever the token.
	BranchProtected           bool `json:"branch_protected"`
	NoAdminAccess             bool `json:"no_admin_access"`
	BranchProtectionPlanGated bool `json:"branch_protection_plan_gated"`
	// RulesetChecks and ClassicChecks are the checks a merge into any branch
	// has to have, by where the repo asks for them: a ruleset
	// (`api .../rules/branches/<base>`) or a classic protection rule, read off
	// `api .../branches/<base>`.
	RulesetChecks []string `json:"ruleset_checks"`
	ClassicChecks []string `json:"classic_checks"`
	// Jobs is each Actions job `api .../actions/jobs/<id>` answers for, as raw
	// JSON by id; any other id is a 404. Its FailReads key is "api job".
	Jobs map[string]string `json:"jobs"`
	// Runs is each Actions workflow run by id; any other id is a 404. FailReads
	// and FailWith keys: "api run" for the read, "api rerun" for the write.
	Runs map[string]*fakeRun `json:"runs"`
	// JobNotes is the annotation GitHub left on a job, by job id; none
	// otherwise. Its FailReads and FailWith key is "api job notes".
	JobNotes map[string]string `json:"job_notes"`

	// FailReads is a network that has not come back yet after the host woke:
	// the next N calls of a kind ("issue list", "pr list") fail the way gh does
	// when it cannot reach GitHub, and then it answers normally again. Keyed by
	// the two-word call so a test can be flaky about exactly one lookup.
	FailReads map[string]int `json:"fail_reads"`
	// FailWith is GitHub answering a call with an error of the test's own
	// choosing, where FailReads only ever fails to connect. Keyed like
	// FailReads. See fakeFailure.
	FailWith map[string]*fakeFailure `json:"fail_with"`

	// HiddenRepos are repositories the token can't see: `pr list --repo`
	// naming one fails the way gh does on a 404, every time, and stats's
	// GraphQL query answers null for the whole repository.
	HiddenRepos []string `json:"hidden_repos"`
	// StatsRepos are the repos resolveStatsRepo's query can find, owner/name to
	// visibility; any other name answers NOT_FOUND. StatsRepoHangs is a gh
	// that never answers it. The call's FailReads key is "api stats-repo".
	StatsRepos     map[string]string `json:"stats_repos"`
	StatsRepoHangs bool              `json:"stats_repo_hangs"`
	// StatsFiles is each stats repo file's blob sha, by its contents path, and
	// StatsPuts every upload GitHub took, in order. StatsPutHangs is a gh that
	// never answers one. FailReads keys: "api stats-put", "api stats-sha".
	StatsFiles    map[string]string `json:"stats_files"`
	StatsPuts     []statsPut        `json:"stats_puts"`
	StatsPutHangs bool              `json:"stats_put_hangs"`
	// StatsTarball is the stats repo's tarball. Nil is a repo with no commit,
	// which has none. StatsTarballHangs is a gh that never answers. FailReads
	// keys: "api stats-tarball", "api stats-empty".
	StatsTarball      []byte `json:"stats_tarball"`
	StatsTarballHangs bool   `json:"stats_tarball_hangs"`
	// DropQueriesNaming is a network that loses every stats query asking
	// about one of these PR numbers, with no body, every time: one query of
	// several on a repo failing for good, which FailReads' countdown can't
	// pin to a query when several run at once.
	DropQueriesNaming []int `json:"drop_queries_naming"`

	// OldGh is a gh from before sub-issues (older than 2.94.0), which rejects
	// the whole --json set rather than the one field it does not know — and
	// does so before it asks GitHub anything, so the listing that follows the
	// rejection is the first one the repository sees. It refuses
	// subIssuesSummary, parent and blockedBy on every call, canned ones too.
	OldGh bool `json:"old_gh"`

	// NoParentField is a gh that knows sub-issues on the listing but does not
	// serve `parent` on `issue view` (#364): it rejects that one field by name,
	// before asking GitHub anything, so issuePickupPolicy retries with `parent`
	// dropped from the field set.
	NoParentField bool `json:"no_parent_field"`

	// Release is the fake `gh release download` targets — ticket 4's own test
	// seam. nil means no release exists (a real gh: "release not found").
	Release *fakeRelease `json:"release,omitempty"`

	// ClaudeRuns counts the invocations a fake CLI has made, for the modes whose
	// answer depends on how far the supervisor has got. See countClaudeRun.
	ClaudeRuns int `json:"claude_runs"`

	// UsageProbes counts the `claude -p /usage` calls a fake has answered, for
	// the fixture whose pool drops below the ceiling once the gate has waited
	// one reset out. See countUsageProbe.
	UsageProbes int `json:"usage_probes"`

	// Canned answers a call with a fixture file, verbatim — real gh output
	// kept whole under testdata/, for reads that take a listing as it comes
	// (reconcile_gather.go). Keyed by the call's leading words, "issue list
	// --state all"; the longest key a call starts with wins, and a call no
	// key matches falls through to the pretend repository below.
	Canned map[string]string `json:"canned"`

	// ViewerLogin is what `gh api user --jq .login` answers — unpark's own
	// read, to tell its own park comment apart from the rest of a thread.
	// Empty falls back to fakeViewerLogin, so a fixture that never sets this
	// still has a login every comment's own author defaults to.
	ViewerLogin string `json:"viewer_login"`
	// ViewerPermission is `repo view`'s viewerPermission — the claims rows
	// and claimsGate read it. Empty answers ADMIN, the operator on their own
	// repository. "NONE" stands for GitHub reporting nothing.
	ViewerPermission string `json:"viewer_permission"`
	// AutoMergeAllowed is `gh api repos/{owner}/{repo}`'s allow_auto_merge —
	// setup's dependabot row and the pass read it in auto mode.
	AutoMergeAllowed bool `json:"auto_merge_allowed"`
	// NoMergeSettings leaves every allow_ key out of that answer, as GitHub
	// does for a token without write access.
	NoMergeSettings bool `json:"no_merge_settings"`
	// NoSquash is a repo with squash merging turned off; merge commits and
	// rebase merges are always on here. The Dependabot pass's auto mode
	// picks its merge method from these.
	NoSquash bool `json:"no_squash"`

	// DefaultBranch is what `gh api repos/{owner}/{repo} --jq .default_branch`
	// answers — unpark's own read (unparkDefaultBranch), the base half of the
	// compare it makes for a parked issue with no PR. Empty falls back to
	// "main", so a fixture that never sets this still has one.
	DefaultBranch string `json:"default_branch"`
	// CompareAhead is what `gh api .../compare/{def}...{branch} --jq
	// .ahead_by` answers, keyed by branch name — unpark's own read
	// (branchAheadOfDefault) for a parked issue with no PR. A branch absent
	// from this map answers 404, the same as a branch that never reached
	// origin.
	CompareAhead map[string]int `json:"compare_ahead"`
	// BaseCommittedAt is when a PR's base branch last moved, as `gh api
	// .../commits/<base> --jq .commit.committer.date` answers — the
	// Dependabot pass's read. Empty answers 404.
	BaseCommittedAt string `json:"base_committed_at"`
}

// fakeViewerLogin is ViewerLogin's default — the account every gh call in a
// test runs as unless a fixture says otherwise.
const fakeViewerLogin = "polako-bot"

type fakeIssue struct {
	Open   bool     `json:"open"`
	Labels []string `json:"labels"`
	// SubIssues is how many children the issue has, which is what makes it a
	// container, and SubIssuesCompleted how many of them are closed — the pair
	// the queue reads to tell a finished epic from a live one.
	SubIssues          int `json:"sub_issues"`
	SubIssuesCompleted int `json:"sub_issues_completed"`
	// Parent is the epic this issue is a sub-issue of, as `issue view --json
	// labels,parent` reports it on the pickup path (#364). 0 stands for no
	// parent, rendered "parent":null the way real gh does.
	Parent int `json:"parent"`
	// Comments is how many comments the thread has; they carry ids 1..Comments
	// in the order they were written, the way GitHub hands them out. Bots holds
	// the ids of the ones a GitHub App wrote rather than a person. Bodies holds
	// the text of the ones `issue comment` actually wrote in this test — keyed
	// by id, and absent (so empty) for a comment the test set up some other
	// way, since nothing before commentFinishedContainers ever read a body.
	Comments int            `json:"comments"`
	Bots     []int          `json:"bots"`
	Bodies   map[int]string `json:"bodies"`
	// CommentLogins is the author login of a comment, keyed by id — unpark's
	// own read, to tell its own park comment apart from one forged by another
	// account. Absent (so "") for a comment whose id isn't a key, which
	// reads as ghState.ViewerLogin (or fakeViewerLogin): every comment this
	// fake ever writes through `issue comment` is polako's own, and a test
	// only sets this to describe one that isn't.
	CommentLogins map[int]string `json:"comment_logins"`
	// CommentedAt stamps every comment on the thread. Only the newest one's
	// date is ever read — `status` measures how long a thread has been quiet by
	// it — so one date says everything a per-comment one would. Empty stands
	// for a thread whose dates GitHub did not report.
	CommentedAt string `json:"commented_at"`
	// UpdatedAt is the listing's updatedAt, rendered only when asked for and
	// set — empty stands for an issue whose date GitHub did not report.
	UpdatedAt string `json:"updated_at"`

	// ReplyOnRead is a human answering a question while the supervisor polls:
	// their comment appears on the Nth read of the thread from now. Counting
	// reads rather than wall clock keeps the test deterministic — the drain
	// unblocks because the thread moved, never because a timer went off.
	ReplyOnRead int `json:"reply_on_read"`

	// BotOnRead is the same for the comments this issue exists to ignore: CI, a
	// linked-PR notice, a stale-bot nudge. A bot comment lands on the Nth read
	// from now, and the wait must not end because of it.
	BotOnRead int `json:"bot_on_read"`

	// ReplyOnPeek and BotOnPeek are the same two comments landing on the Nth
	// free check of the issue (answerPeek) rather than the Nth comments read.
	ReplyOnPeek int `json:"reply_on_peek"`
	BotOnPeek   int `json:"bot_on_peek"`
	// EditOnPeek is a change that isn't a comment — a label taken off, an
	// edit — landing on the Nth free check; Edits counts them into the ETag.
	EditOnPeek int `json:"edit_on_peek"`
	Edits      int `json:"edits"`

	// CloseOnRead is the fourth ending (#210), standing in for the skill's own
	// `gh issue close`: this issue closes on the Nth `issue view` read from
	// now, counted the same way ReplyOnRead is. Distinct from CloseOnList,
	// which closes it on a *listing* — this is for a run that stays in the
	// open queue's first listing (so dispatchRun gets a turn) and only closes
	// once the state read after that turn asks.
	CloseOnRead int `json:"close_on_read"`

	// CloseOnList is a human dealing with the issue themselves while the
	// supervisor is off working another one: it disappears from the Nth
	// `issue list` from now. Counted the same way and for the same reason.
	CloseOnList int `json:"close_on_list"`

	// Assignees are the issue's assignees in the order GitHub assigned them:
	// `api .../issues/N/events` answers one assigned event each, in this
	// order. The listing serves them sorted by login instead, the way it
	// promises no assignment order, so a test proves the holder came from
	// the events.
	Assignees []string `json:"assignees"`
	// RaceAssignee is a teammate's claim landing just ahead of this shift's:
	// the next `issue edit --add-assignee` adds them first, then the viewer.
	RaceAssignee string `json:"race_assignee"`
	// LabelLag is GitHub not yet showing the label a claim just added: the
	// claim's write assigns but doesn't label.
	LabelLag bool `json:"label_lag"`
	// EventsLag is the events API not yet listing any assignment.
	EventsLag bool `json:"events_lag"`
	// WasAsked is a run having once labelled the issue awaiting-answer: the
	// events read answers with that labeled event, which is how a shift
	// tells a started design request from a fresh one.
	WasAsked bool `json:"was_asked"`
	// HandOverOnRead is a teammate reassigning the issue to alice: it lands on
	// the Nth claim read (`issue view` asking for assignees) from now.
	HandOverOnRead int `json:"hand_over_on_read"`
	// HandOverToNobody makes that hand-over an unassign: nobody holds it.
	HandOverToNobody bool `json:"hand_over_to_nobody"`
	// HandOverOnList is the same reassignment to alice, landing on the Nth
	// `issue list` from now instead.
	HandOverOnList int `json:"hand_over_on_list"`
	// AssignedAt stamps every assigned event's created_at; empty leaves it
	// blank.
	AssignedAt string `json:"assigned_at"`

	// BlockedBy names the issues this one's blockedBy connection reports,
	// rendered with a "state" key read off each named issue's own Open bool
	// in this same ghState — unaffected by any -label filter on the
	// top-level listing, the way a real blockedBy connection is.
	BlockedBy []int `json:"blocked_by"`
	// BlockedByNoState is the same, but rendered with no "state" key at all —
	// a gh whose blockedBy support does not carry one, standing in for
	// whatever the real shape turns out to omit.
	BlockedByNoState []int `json:"blocked_by_no_state"`

	// Mine marks an issue this fake gh's authenticated account created — every
	// issue `issue create` files, and what `issue list --author @me` filters to.
	// It is how `polako plan`'s label pass tells its own run's output from an
	// issue a person filed by hand mid-run.
	Mine bool `json:"mine"`
	// Milestone is the title `issue edit --milestone` set, or an `issue create`
	// carried — all the plan label pass reads or writes here.
	Milestone string `json:"milestone"`

	// Body is the issue body text. The plans derivation (plans.go) is the
	// only reader in this binary — parsePlanFooter searches it for the
	// footer `polako plan` stamps — so no other fake call composes it.
	// `issue create` (retire.go's own write surface) also sets it, on the
	// issue it creates.
	Body string `json:"body"`
	// Title is what `issue create` (retire.go) filed the issue under, and what
	// the health ledger's search answers.
	Title string `json:"title"`
	// Association is the author's authorAssociation, as retireTrust's
	// GraphQL query reads it. Empty answers OWNER.
	Association string `json:"association"`
	// StateReason is that query's stateReason. Empty answers COMPLETED on a
	// closed issue.
	StateReason string `json:"state_reason"`
	// Closer is what the closed event names: "Commit", "PullRequest" (a merged
	// one), or empty for a close by hand. Reclosed adds a later close by hand,
	// after a reopen. ClosingPRs are the PRs that reference the issue, each
	// "owner/name merged" or "owner/name open".
	Closer     string   `json:"closer"`
	Reclosed   bool     `json:"reclosed"`
	ClosingPRs []string `json:"closing_prs"`
	// ClosedAt is when that was, as GitHub spells a time. Empty answers null.
	ClosedAt string `json:"closed_at"`
}

type fakePR struct {
	Number    int    `json:"number"`
	State     string `json:"state"`
	Mergeable string `json:"mergeable"`
	// Files is what `pr view --json files` lists, by path.
	Files []string `json:"files"`

	// MergeState is `pr view`'s mergeStateStatus and ReviewDecision its
	// reviewDecision, both empty unless a test sets them. An accepted
	// update-branch call turns BEHIND into CLEAN; RefuseUpdate turns it down
	// the way GitHub does when the expected head no longer matches, and
	// FlakyUpdate fails that many calls first with a 502.
	MergeState     string `json:"merge_state"`
	ReviewDecision string `json:"review_decision"`
	RefuseUpdate   bool   `json:"refuse_update"`
	FlakyUpdate    int    `json:"flaky_update"`

	// Head is the commit `pr view` reports, and Checks the conclusions of its
	// rollup — "PENDING" for one that has not finished yet. A check is named
	// check-N by its place, or "name:CONCLUSION" names it. A trailing
	// "@RUN/JOB" makes it an Actions check, linked to that run and job. A
	// remediation run that pushes moves Head and turns Checks green; see the "fixci" fake CLI.
	Head   string   `json:"head"`
	Checks []string `json:"checks"`
	// Base is the branch the PR targets; see prListJSON for its default.
	Base string `json:"base"`
	// URL is what the listing says the PR lives at; empty is
	// https://example.invalid/pr/<number>. Set only where the URL is shown to
	// a reader: docsgen_test.go's fixtures render into the README.
	URL string `json:"url"`

	// The review half of `pr view`: the latest verdict per reviewer, and when
	// the newest commit on the branch was made. Timestamps are literals rather
	// than anything derived from the clock, so a test states outright whether
	// the branch moved after the review — which is the whole of what the
	// supervisor decides on. See the "fixreview" fake CLI for a run that pushes.
	Reviews     []fakeReview `json:"reviews"`
	CommittedAt string       `json:"committed_at"`

	// Author opened the PR — the viewer when empty, the way polako's own PRs
	// are opened — and Comments are its conversation, oldest first. A review
	// answered with screenshots alone adds one and moves nothing else; see the
	// "shootreview" fake CLI.
	Author   string        `json:"author"`
	Comments []fakeComment `json:"comments"`
	// CrossRepo is a PR from a fork: `pr list`'s isCrossRepository.
	CrossRepo bool `json:"cross_repo"`
	// Title is `pr list`'s title, read only by the Dependabot listing.
	Title string `json:"title"`
	// AutoMerge is GitHub auto-merge on: `pr view`'s autoMergeRequest, set by
	// `pr merge --auto`. MergeNow is a PR with nothing left to wait on, which
	// gh merges at once instead.
	AutoMerge bool `json:"auto_merge"`
	MergeNow  bool `json:"merge_now"`
	// PushedBy is a commit on top of Dependabot's by that login: `pr view`
	// lists both, with their authors. The "fixci" fake CLI sets it on a
	// Dependabot PR it fixes. Assignees are `pr view`'s, and RaceAssignee
	// a teammate assigned just ahead of the next `pr edit --add-assignee @me`.
	PushedBy     string   `json:"pushed_by"`
	Assignees    []string `json:"assignees"`
	RaceAssignee string   `json:"race_assignee"`

	// Body is the PR description: what `pr view --json body` reads and
	// `pr edit --body-file -` writes — the ran-on block's round trip.
	Body string `json:"body"`

	// MergeOnRead is a human merging the PR while the supervisor polls: it
	// reports MERGED on the Nth `pr view` from now. Counted in reads rather
	// than wall clock for the same reason as ReplyOnRead.
	MergeOnRead int `json:"merge_on_read"`

	// MergedAt, ClosedAt and the size are what stats's own GraphQL query
	// (resolveFromGitHub) reads about a PR, beside its number and state, and
	// nothing else. `pr list` serves the two timestamps too.
	MergedAt     string `json:"merged_at"`
	ClosedAt     string `json:"closed_at"`
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
	ChangedFiles int    `json:"changed_files"`
	// MergeOnPeek is the same merge, landing on the Nth free check
	// (answerPeek) instead, so a test proves the peek noticed it.
	MergeOnPeek int `json:"merge_on_peek"`
	// NoETag is a PR whose peek answers with no ETag header, and SameETag200
	// one that answers 200 with an unchanged ETag instead of a 304.
	NoETag      bool `json:"no_etag"`
	SameETag200 bool `json:"same_etag_200"`
}

// fakeReview is one entry of `pr view --json reviews`. Author is optional:
// the tests here have a single reviewer, and the reduction to one verdict per
// reviewer is exercised by name in pr_test.go. So is Association, which
// defaults to OWNER — the operator reviewing their own repository — and is
// set only by a test about a reviewer who isn't trusted.
type fakeReview struct {
	Author      string `json:"author"`
	Association string `json:"association"`
	State       string `json:"state"`
	SubmittedAt string `json:"submitted_at"`
}

// fakeComment is one entry of `pr view --json comments`. Association
// defaults to OWNER like fakeReview's; ID, when set, is the REST id its url
// carries; Eyes are the logins that put a 👀 on it, which the reactions
// calls read and write.
type fakeComment struct {
	Author      string   `json:"author"`
	Association string   `json:"association"`
	ID          int64    `json:"id"`
	Body        string   `json:"body"`
	CreatedAt   string   `json:"created_at"`
	Eyes        []string `json:"eyes"`
}

// viewerLogin is the account every fake gh call in this test runs as: the
// fixture's own ViewerLogin, or fakeViewerLogin when it never set one.
func viewerLogin(st *ghState) string {
	if st.ViewerLogin != "" {
		return st.ViewerLogin
	}
	return fakeViewerLogin
}

// apiIsBareRepoPath reports whether a is exactly repos/{owner}/{repo} with
// nothing past it — unparkDefaultBranch's own call, told apart from every
// other repos/... path (compare, labels, milestones, ...) by having exactly
// two slashes.
func apiIsBareRepoPath(a string) bool {
	return strings.HasPrefix(a, "repos/") && strings.Count(a, "/") == 2
}

// apiIssue picks the issue number out of the one REST path the drain asks for,
// repos/{owner}/{repo}/issues/N/comments?per_page=100.
func apiIssue(path string) string {
	_, rest, ok := strings.Cut(path, "/issues/")
	if !ok {
		return ""
	}
	n, _, _ := strings.Cut(rest, "/")
	return n
}

func readGhState(path string) (*ghState, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st ghState
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func writeGhState(path string, st *ghState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// fakeGhLogEnv names a file every gh invocation is appended to, one argv per
// line. It is how a test proves which calls a path made, which the state
// afterwards cannot: a mutation gh refused leaves the state untouched too, and
// so does one that wrote back exactly what was already there.
const fakeGhLogEnv = "POLAKO_FAKE_GH_LOG"

// fakeFailure fails the next Times calls of a kind with Stderr, verbatim,
// and exit 1. Apply makes the call first and then fails it: a write that
// landed whose reply was lost, the way a 502 from a proxy in front of
// GitHub leaves it. After lets that many calls through first; only a call that
// changes the state counts, since nothing else is persisted.
type fakeFailure struct {
	After  int    `json:"after"`
	Times  int    `json:"times"`
	Stderr string `json:"stderr"`
	Apply  bool   `json:"apply"`
}

// fakeGh answers one gh invocation and persists anything it changed.
func fakeGh(path string, args []string) int {
	if dest := os.Getenv(fakeGhLogEnv); dest != "" {
		if f, err := os.OpenFile(dest, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintln(f, strings.Join(args, " "))
			f.Close()
		}
	}
	st, err := readGhState(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fake gh: %v\n", err)
		return 1
	}
	out, changed, code := answerGh(st, args)
	if changed {
		if err := writeGhState(path, st); err != nil {
			fmt.Fprintf(os.Stderr, "fake gh: %v\n", err)
			return 1
		}
	}
	fmt.Fprint(os.Stdout, out)
	return code
}

// oldGhRefuses is the field an OldGh turns a --json set down for, if any.
// gh 2.94.0 brought subIssuesSummary, parent and blockedBy together, so an
// older one refuses all three, on every command.
func oldGhRefuses(st *ghState, fields string) (string, bool) {
	if !st.OldGh {
		return "", false
	}
	for _, f := range strings.Split(fields, ",") {
		if f == "subIssuesSummary" || f == "parent" || f == "blockedBy" {
			return f, true
		}
	}
	return "", false
}

// onlyFields cuts a canned listing down to the --json fields asked for, as
// real gh answers: a fixture captured with the sub-issue rollup must not
// hand it to the fallback that stopped asking. Anything that isn't a list
// of objects, or a call with no --json, passes through verbatim.
func onlyFields(raw []byte, fields string) []byte {
	if fields == "" {
		return raw
	}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(raw, &rows) != nil {
		return raw
	}
	want := strings.Split(fields, ",")
	for _, row := range rows {
		for k := range row {
			if !slices.Contains(want, k) {
				delete(row, k)
			}
		}
	}
	out, err := json.Marshal(rows)
	if err != nil {
		return raw
	}
	return out
}

// cannedFor is the fixture file a call is canned to answer with, if any:
// the longest Canned key the call's words start with.
func cannedFor(st *ghState, args []string) (string, bool) {
	call := strings.Join(args, " ")
	best, path := "", ""
	for key, p := range st.Canned {
		if strings.HasPrefix(call, key) && len(key) > len(best) {
			best, path = key, p
		}
	}
	return path, best != ""
}

// fakeLabelPage is how many labels the fake's `api .../labels` puts on a
// page — small, so a test can put a label past the first page with three.
const fakeLabelPage = 2

// answerGh is the fake's whole repertoire: exactly the calls the supervisor
// makes. Anything else fails loudly, so a new gh call added to the drain shows
// up as a named failure rather than an empty answer.
func answerGh(st *ghState, args []string) (out string, changed bool, code int) {
	at := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	flagVal := func(name string) string {
		if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	issue := func() *fakeIssue { return st.Issues[at(2)] }

	if field, ok := oldGhRefuses(st, flagVal("--json")); ok {
		// Checked against gh's own field table, before the repository is
		// asked anything, so no countdown ticks and no canned answer is
		// read: the listing that follows the refusal is the first one the
		// repository sees.
		fmt.Fprintf(os.Stderr, "Unknown JSON field: %q\nAvailable fields:\n  labels\n  number\n", field)
		return "", false, 1
	}
	if path, ok := cannedFor(st, args); ok {
		b, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "fake gh: canned answer: %v\n", err)
			return "", false, 1
		}
		return string(onlyFields(b, flagVal("--json"))), false, 0
	}
	if at(0) == "api" && slices.Contains(args, "-i") {
		// The free check between full polls (peek.go), the only api call that
		// asks for headers.
		return answerPeek(st, args)
	}
	call := at(0) + " " + at(1)
	// `gh api` names its target in a URL path, so the second word is no use as a
	// call name. The drain makes exactly one api call; give it a readable name so
	// a FailReads entry can be flaky about it like any other. `plan` preflight
	// adds a second — the milestone find-or-create — routed on the path, and
	// labelExists a third — the label-exists lookup, routed the same way.
	if at(0) == "api" {
		if slices.ContainsFunc(args, func(a string) bool { return strings.HasSuffix(a, "/update-branch") }) {
			return answerUpdateBranch(st, args)
		}
		if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/reactions") }) {
			// A /polako comment's 👀: "api react" is the write, so a test can
			// fail it alone.
			call = "api reactions"
			if slices.Contains(args, "POST") {
				call = "api react"
			}
		} else if at(1) == "user" {
			// unpark's own viewer-login read: `gh api user --jq .login`, no
			// {owner}/{repo} in the path so it needs no per-issue routing.
			call = "api user"
		} else if at(1) == "graphql" {
			call = "api graphql"
			if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "nameWithOwner visibility") }) {
				// Every verb's startup lookup, under its own name so a test's
				// "api graphql" failures still land on the query it means.
				call = "api stats-repo"
			}
			if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "{ isEmpty }") }) {
				call = "api stats-empty"
			}
			if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "CLOSED_EVENT") }) {
				call = "api health-ledger"
			}
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.HasSuffix(a, "/tarball") }) {
			call = "api stats-tarball"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "milestones") }) {
			return answerMilestones(st, args)
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "contents") }) {
			if statsContentsPath(args) == "" {
				return answerContents(st, args)
			}
			call = "api stats-sha"
			if slices.Contains(args, "PUT") {
				call = "api stats-put"
			}
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/protection") }) {
			return answerBranchProtection(st)
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/rules/branches/") }) {
			// requiredChecks' two reads (requiredchecks.go).
			call = "api rules"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/actions/jobs/") }) {
			call = "api job"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/actions/runs/") }) {
			call = "api run"
			if slices.Contains(args, "POST") {
				call = "api rerun"
			}
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/check-runs/") }) {
			call = "api job notes"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/branches/") }) {
			call = "api branch"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/commits/") }) {
			// The Dependabot pass's base read: repos/{owner}/{repo}/commits/<base>.
			call = "api commit"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/compare/") }) {
			// unpark's own read for a parked issue with no PR
			// (branchAheadOfDefault): repos/{owner}/{repo}/compare/{def}...{branch}.
			call = "api compare"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/labels/") }) {
			call = "api label"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.HasSuffix(a, "/labels") || strings.Contains(a, "/labels?") }) {
			// markedGateLabel's own call: repos/{owner}/{repo}/labels, no
			// name past it — checked after the /labels/<name> case above,
			// since that path also ends in a name that could (in principle)
			// itself be "labels", and Contains would then wrongly match here.
			call = "api labels"
		} else if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/events") }) {
			// claimHolder's read: repos/{owner}/{repo}/issues/N/events.
			call = "api events"
		} else if slices.ContainsFunc(args, apiIsBareRepoPath) {
			// unpark's default-branch read (unparkDefaultBranch) and
			// readMergeSettings: repos/{owner}/{repo}, nothing past it.
			call = "api repo"
		} else {
			call = "api comments"
		}
	}
	// Ahead of everything, so a test can be flaky about a call whatever it would
	// otherwise have answered. The countdown has to be persisted even though
	// nothing else changed, or every invocation would start it over.
	//
	// `gh issue view` serves several field sets on the pickup path — the model:/
	// effort: label read ("issue view labels,parent", or
	// "issue view labels,body,parent" once -effort-by-size adds the Estimate:
	// read, and "issue view labels" for the parent epic's own read), the state
	// read after a merge — so its FailReads key is "issue view " + the exact
	// --json value: "issue view labels,parent", "issue view state".
	failKey := call
	if call == "issue view" {
		if f := flagVal("--json"); f != "" {
			failKey = "issue view " + f
		}
	}
	// "pr list" is every listing; "pr list --head" the branch lookup alone.
	if call == "pr list" && flagVal("--head") != "" && st.FailReads["pr list --head"] > 0 {
		failKey = "pr list --head"
	}
	if n := st.FailReads[failKey]; n > 0 {
		st.FailReads[failKey] = n - 1
		fmt.Fprintf(os.Stderr, "could not connect to api.github.com\n")
		return "", true, 1
	}
	if f := st.FailWith[failKey]; f != nil && f.After > 0 {
		f.After--
	} else if f != nil && f.Times > 0 {
		f.Times--
		if f.Apply {
			// Out of the map for the real answer, or it would fail again.
			delete(st.FailWith, failKey)
			answerGh(st, args)
			st.FailWith[failKey] = f
		}
		fmt.Fprintln(os.Stderr, f.Stderr)
		return "", true, 1
	}

	switch call {
	case "release download":
		return answerReleaseDownload(st, args)

	case "api rules":
		return rulesJSON(st.RulesetChecks), false, 0

	case "api branch":
		return branchJSON(st.ClassicChecks), false, 0

	case "api job":
		_, id, _ := strings.Cut(at(1), "/actions/jobs/")
		job, ok := st.Jobs[id]
		if !ok {
			fmt.Fprintln(os.Stderr, "gh: Not Found (HTTP 404)")
			return "", false, 1
		}
		return job, false, 0

	case "api job notes":
		_, id, _ := strings.Cut(strings.TrimSuffix(at(1), "/annotations"), "/check-runs/")
		if st.JobNotes[id] == "" {
			return "[]", false, 0
		}
		return fmt.Sprintf(`[{"annotation_level":"failure","message":%q}]`, st.JobNotes[id]), false, 0

	case "api run", "api rerun":
		return answerActionsRun(st, args)

	case "repo view":
		// Four shapes: status resolves the name alone through --jq
		// .nameWithOwner, status's own repoVisibility resolves visibility
		// alone through --jq .visibility, preflight asks for plain JSON so
		// visibility comes back with it, and setup adds hasIssuesEnabled to
		// that same pair.
		if jq := flagVal("--jq"); jq != "" {
			if jq == ".visibility" {
				vis := st.Visibility
				if vis == "" {
					vis = "PRIVATE"
				}
				return vis + "\n", false, 0
			}
			return st.Repo + "\n", false, 0
		}
		fields := flagVal("--json")
		if st.NoIssuesEnabledField && strings.Contains(fields, "hasIssuesEnabled") {
			// Checked against gh's own field table, before the repository is
			// asked anything — the same shape NoParentField takes on `issue view`.
			fmt.Fprintf(os.Stderr, "unknown JSON field: %q\n", "hasIssuesEnabled")
			return "", false, 1
		}
		if st.NoDeleteBranchOnMergeField && strings.Contains(fields, "deleteBranchOnMerge") {
			fmt.Fprintf(os.Stderr, "unknown JSON field: %q\n", "deleteBranchOnMerge")
			return "", false, 1
		}
		vis := st.Visibility
		if vis == "" {
			vis = "PRIVATE"
		}
		parts := []string{fmt.Sprintf(`"nameWithOwner":%q`, st.Repo), fmt.Sprintf(`"visibility":%q`, vis)}
		if strings.Contains(fields, "url") && st.URL != "" {
			parts = append(parts, fmt.Sprintf(`"url":%q`, st.URL))
		}
		if strings.Contains(fields, "hasIssuesEnabled") {
			enabled := st.IssuesEnabled == nil || *st.IssuesEnabled
			parts = append(parts, fmt.Sprintf(`"hasIssuesEnabled":%v`, enabled))
		}
		if strings.Contains(fields, "deleteBranchOnMerge") {
			parts = append(parts, fmt.Sprintf(`"deleteBranchOnMerge":%v`, st.DeleteBranchOnMerge))
		}
		if strings.Contains(fields, "viewerPermission") {
			perm := st.ViewerPermission
			switch perm {
			case "":
				perm = "ADMIN"
			case "NONE":
				perm = ""
			}
			parts = append(parts, fmt.Sprintf(`"viewerPermission":%q`, perm))
		}
		if fields == "viewerPermission" {
			// claimsGate's own read asks for this field alone.
			return "{" + parts[len(parts)-1] + "}", false, 0
		}
		return "{" + strings.Join(parts, ",") + "}", false, 0

	case "issue list":
		if phrase := searchPhrases(flagVal("--search"))[0]; strings.HasPrefix(phrase, "checks fail on Dependabot PR") {
			// The Dependabot pass's dedup: issues whose title has the phrase.
			var rows []string
			for k, is := range st.Issues {
				if strings.Contains(is.Title, phrase) {
					state := "CLOSED"
					if is.Open {
						state = "OPEN"
					}
					rows = append(rows, fmt.Sprintf(`{"number":%s,"state":%q,"body":%q}`, k, state, is.Body))
				}
			}
			return "[" + strings.Join(rows, ",") + "]", false, 0
		}
		if flagVal("--search") != "" {
			// The plans derivation's own call: --state all, no --label, no
			// --author — routed on --search alone since that's the one flag
			// unique to it. retire.go's per-doc search adds the doc's file
			// name as a second phrase.
			out, changed, code := listPlanIssues(st, flagVal("--json"), flagVal("--limit"), searchPhrases(flagVal("--search"))[1:]...)
			return out, changed, code
		}
		return listIssues(st, flagVal("--label"), flagVal("--author"), flagVal("--json"))

	case "issue view":
		if strings.Contains(flagVal("--json"), "parent") && st.NoParentField {
			// Checked against gh's own field table, before the repository is
			// asked anything — the same shape as OldGh on the listing.
			fmt.Fprintf(os.Stderr, "unknown JSON field: %q\nAvailable fields:\n  labels\n  number\n", "parent")
			return "", false, 1
		}
		is := issue()
		if is == nil {
			fmt.Fprintf(os.Stderr, "no issue #%s\n", at(2))
			return "", false, 1
		}
		if is.CloseOnRead > 0 {
			is.CloseOnRead--
			if is.CloseOnRead == 0 {
				is.Open = false // the run's own `gh issue close` lands on this read
			}
			changed = true
		}
		if is.HandOverOnRead > 0 && strings.Contains(flagVal("--json"), "assignees") {
			is.HandOverOnRead--
			if is.HandOverOnRead == 0 {
				is.Assignees = []string{"alice"} // reassigned to alice before this read
				if is.HandOverToNobody {
					is.Assignees = nil
				}
			}
			changed = true
		}
		// Compose only the fields --json asked for, the way real gh does — tidy
		// reads state and labels together, the park-label check reads labels
		// alone, the merge check reads state alone.
		want := flagVal("--json")
		var fields []string
		if strings.Contains(want, "state") {
			state := "CLOSED"
			if is.Open {
				state = "OPEN"
			}
			fields = append(fields, `"state":"`+state+`"`)
		}
		if strings.Contains(want, "labels") {
			var labels []string
			for _, l := range is.Labels {
				labels = append(labels, fmt.Sprintf(`{"name":%q}`, l))
			}
			fields = append(fields, `"labels":[`+strings.Join(labels, ",")+`]`)
		}
		if strings.Contains(want, "parent") {
			// gh 2.98.0 serves parent as {number,state,title}; only the number
			// is read. null when the issue has no parent.
			if is.Parent == 0 {
				fields = append(fields, `"parent":null`)
			} else {
				fields = append(fields, fmt.Sprintf(`"parent":{"number":%d,"state":"OPEN","title":"epic #%d"}`,
					is.Parent, is.Parent))
			}
		}
		if strings.Contains(want, "body") {
			// retire.go's read of a container that just closed (the plan
			// footer), and the pickup policy read under -effort-by-size (the
			// Estimate: line).
			fields = append(fields, fmt.Sprintf(`"body":%q`, is.Body))
		}
		if strings.Contains(want, "title") {
			// plan's check of each issue it just filed from an items file.
			fields = append(fields, fmt.Sprintf(`"title":%q`, is.Title))
		}
		if strings.Contains(want, "subIssuesSummary") {
			// design's preflight read: a container is refused.
			fields = append(fields, fmt.Sprintf(`"subIssuesSummary":{"total":%d,"completed":%d}`,
				is.SubIssues, is.SubIssuesCompleted))
		}
		if strings.Contains(want, "number") {
			fields = append(fields, fmt.Sprintf(`"number":%s`, at(2)))
		}
		if strings.Contains(want, "assignees") {
			// claimIssue's read. Sorted, as the listing serves them: only the
			// events say who came first.
			var as []string
			for _, a := range slices.Sorted(slices.Values(is.Assignees)) {
				as = append(as, fmt.Sprintf(`{"login":%q}`, a))
			}
			fields = append(fields, `"assignees":[`+strings.Join(as, ",")+`]`)
		}
		return "{" + strings.Join(fields, ",") + "}", changed, 0

	case "api reactions", "api react":
		return answerReactions(st, args, call == "api react")

	case "api events":
		is := st.Issues[apiIssue(at(1))]
		if is == nil {
			fmt.Fprintf(os.Stderr, "no issue for %s\n", at(1))
			return "", false, 1
		}
		var events []string
		if is.EventsLag {
			return "[]", false, 0
		}
		if is.WasAsked {
			events = append(events, fmt.Sprintf(`{"id":50,"event":"labeled","label":{"name":%q}}`, awaitingAnswerLabel))
		}
		for i, a := range is.Assignees {
			events = append(events, fmt.Sprintf(`{"id":%d,"event":"labeled"}`, 100+2*i),
				fmt.Sprintf(`{"id":%d,"event":"assigned","assignee":{"login":%q},"created_at":%q}`,
					101+2*i, a, is.AssignedAt))
		}
		return "[" + strings.Join(events, ",") + "]", false, 0

	case "api comments":
		is := st.Issues[apiIssue(at(1))]
		if is == nil {
			fmt.Fprintf(os.Stderr, "no issue for %s\n", at(1))
			return "", false, 1
		}
		// Both countdowns run on every read, and both have to be persisted even
		// on the reads before they fire, or each read would start them over.
		counting := is.ReplyOnRead > 0 || is.BotOnRead > 0
		if is.ReplyOnRead > 0 {
			is.ReplyOnRead--
			if is.ReplyOnRead == 0 {
				is.Comments++ // the human's reply lands on this read
			}
		}
		if is.BotOnRead > 0 {
			is.BotOnRead--
			if is.BotOnRead == 0 {
				is.Comments++
				is.Bots = append(is.Bots, is.Comments)
			}
		}
		var comments []string
		for id := 1; id <= is.Comments; id++ {
			author := "User"
			if slices.Contains(is.Bots, id) {
				author = "Bot"
			}
			login := is.CommentLogins[id]
			if login == "" {
				login = viewerLogin(st)
			}
			comments = append(comments, fmt.Sprintf(`{"id":%d,"user":{"type":%q,"login":%q},"created_at":%q,"body":%q}`,
				id, author, login, is.CommentedAt, is.Bodies[id]))
		}
		return "[" + strings.Join(comments, ",") + "]", counting, 0

	case "api user":
		return fmt.Sprintf("%s\n", viewerLogin(st)), false, 0

	case "api stats-repo":
		return answerStatsRepoQuery(st, args)

	case "api stats-put":
		return answerStatsPut(st, args)

	case "api stats-sha":
		return answerStatsSHA(st, args)

	case "api stats-tarball":
		return answerStatsTarball(st)

	case "api stats-empty":
		return fmt.Sprintf("%v\n", st.StatsTarball == nil), false, 0

	case "api health-ledger":
		return answerHealthSearch(st, args)

	case "api graphql":
		if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "query=") && strings.Contains(a, "search(") }) {
			return answerLinkSearch(st, args)
		}
		if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "authorAssociation") }) {
			return answerAuthorQuery(st, args)
		}
		return answerPRQuery(st, args)

	case "api repo":
		if flagVal("--jq") == "" {
			// readMergeSettings wants the whole answer.
			if st.NoMergeSettings {
				return `{"name":"repo"}`, false, 0
			}
			return fmt.Sprintf(`{"allow_auto_merge":%v,"allow_squash_merge":%v,"allow_merge_commit":true,"allow_rebase_merge":true}`,
				st.AutoMergeAllowed, !st.NoSquash), false, 0
		}
		// unparkDefaultBranch's own call: --jq .default_branch.
		def := st.DefaultBranch
		if def == "" {
			def = "main"
		}
		return def + "\n", false, 0

	case "api commit":
		// --jq .commit.committer.date, for any base. Unset answers 404.
		if st.BaseCommittedAt == "" {
			fmt.Fprintf(os.Stderr, "gh: No commit found for SHA (HTTP 404)\n")
			return "", false, 1
		}
		return st.BaseCommittedAt + "\n", false, 0

	case "api compare":
		// branchAheadOfDefault's own call:
		// repos/{owner}/{repo}/compare/{def}...{branch} --jq .ahead_by. A
		// branch CompareAhead never named answers the way GitHub answers a
		// compare against a ref that doesn't exist: 404.
		var path string
		for _, a := range args {
			if strings.Contains(a, "/compare/") {
				path = a
				break
			}
		}
		_, rest, _ := strings.Cut(path, "/compare/")
		_, branch, _ := strings.Cut(rest, "...")
		ahead, ok := st.CompareAhead[branch]
		if !ok {
			fmt.Fprintf(os.Stderr, "gh: No common ancestor (HTTP 404)\n")
			return "", false, 1
		}
		return fmt.Sprintf("%d\n", ahead), false, 0

	case "api label":
		// labelExists's own call: repos/{owner}/{repo}/labels/<name>, name
		// url.PathEscape'd the way the real call encodes it (a colon in
		// "model:opus" among them) — decoded back here the same way gh's own
		// server side would.
		var path string
		for _, a := range args {
			if strings.Contains(a, "/labels/") {
				path = a
				break
			}
		}
		_, enc, _ := strings.Cut(path, "/labels/")
		name, err := url.PathUnescape(enc)
		if err != nil {
			fmt.Fprintf(os.Stderr, "fake gh: unreadable label path %q: %v\n", path, err)
			return "", false, 1
		}
		if !slices.Contains(st.Labels, name) {
			fmt.Fprintf(os.Stderr, "gh: Label not found (HTTP 404)\n")
			return "", false, 1
		}
		return fmt.Sprintf(`{"name":%q,"description":%q}`, name, st.LabelDescriptions[name]), false, 0

	case "api labels":
		// markedGateLabel's own call: every label the repository has
		// defined, name and description — status reads this with no -label
		// given to find the one, if any, carrying setup's gate-label marker.
		// Pages of fakeLabelPage, back-to-back the way --paginate can print
		// them; without --paginate, only the first — the real API's answer,
		// and the bug issue #642 fixed.
		var pages []string
		for i := 0; i == 0 || i < len(st.Labels); i += fakeLabelPage {
			var rows []string
			for _, name := range st.Labels[i:min(i+fakeLabelPage, len(st.Labels))] {
				rows = append(rows, fmt.Sprintf(`{"name":%q,"description":%q}`, name, st.LabelDescriptions[name]))
			}
			pages = append(pages, "["+strings.Join(rows, ",")+"]")
			if !slices.Contains(args, "--paginate") {
				break
			}
		}
		return strings.Join(pages, "\n"), false, 0

	case "issue create":
		// `plan` preflight makes the `--parent` capability probe; a real plan
		// run makes the creates themselves. A gh with sub-issue support lists
		// the flag in its help.
		if slices.Contains(args, "--help") {
			help := "Create a new issue\n\nFLAGS\n  -b, --body string   Supply a body.\n"
			if !st.NoSubIssues {
				help += "  -p, --parent int    Create the issue as a sub-issue of an existing issue\n"
			}
			return help, false, 0
		}
		// A real create: file the next-numbered issue, open, authored by @me.
		// Labels are validated against the repository the way GitHub does, so a
		// smuggled label has to be one a test actually declared.
		next := 1
		for k := range st.Issues {
			if n, err := strconv.Atoi(k); err == nil && n >= next {
				next = n + 1
			}
		}
		created := &fakeIssue{Open: true, Mine: true}
		for i := 0; i+1 < len(args); i++ {
			switch args[i] {
			case "--label":
				if !slices.Contains(st.Labels, args[i+1]) {
					fmt.Fprintf(os.Stderr, "could not add label: '%s' not found\n", args[i+1])
					return "", false, 1
				}
				created.Labels = append(created.Labels, args[i+1])
			case "--assignee":
				// design -brief, filing its issue already claimed.
				if args[i+1] != "@me" {
					fmt.Fprintf(os.Stderr, "fake gh: assigning %q, not @me\n", args[i+1])
					return "", false, 1
				}
				created.Assignees = append(created.Assignees, viewerLogin(st))
			case "--milestone":
				created.Milestone = args[i+1]
			case "--title":
				created.Title = args[i+1]
			case "--body":
				created.Body = args[i+1]
			}
		}
		if st.Issues == nil {
			st.Issues = map[string]*fakeIssue{}
		}
		st.Issues[strconv.Itoa(next)] = created
		return fmt.Sprintf("https://github.com/%s/issues/%d\n", st.Repo, next), true, 0

	case "issue edit":
		is := issue()
		if is == nil {
			return "", false, 1
		}
		if flagVal("--body-file") == "-" {
			// plan's reconciliation edits a body through stdin, the way
			// comments already go: text stays off argv.
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				return "", false, 1
			}
			is.Body = string(b)
			return "", true, 0
		}
		if ms := flagVal("--milestone"); ms != "" {
			is.Milestone = ms
			return "", true, 0
		}
		// claimIssue's writes. Only @me is ever passed, so anything else is a
		// polako touching someone else's assignment, and fails loudly.
		if a := flagVal("--add-assignee"); a != "" {
			if a != "@me" {
				fmt.Fprintf(os.Stderr, "fake gh: assigning %q, not @me\n", a)
				return "", false, 1
			}
			if is.RaceAssignee != "" {
				is.Assignees = append(is.Assignees, is.RaceAssignee)
				is.RaceAssignee = ""
			}
			if !slices.Contains(is.Assignees, viewerLogin(st)) {
				is.Assignees = append(is.Assignees, viewerLogin(st))
			}
			if is.LabelLag {
				return "", true, 0
			}
		}
		if a := flagVal("--remove-assignee"); a != "" {
			if a != "@me" {
				fmt.Fprintf(os.Stderr, "fake gh: unassigning %q, not @me\n", a)
				return "", false, 1
			}
			is.Assignees = slices.DeleteFunc(is.Assignees, func(l string) bool { return l == viewerLogin(st) })
			if flagVal("--add-label") == "" && flagVal("--remove-label") == "" {
				return "", true, 0
			}
		}
		if label := flagVal("--remove-label"); label != "" {
			is.Labels = slices.DeleteFunc(is.Labels, func(l string) bool { return l == label })
			return "", true, 0
		}
		label := flagVal("--add-label")
		if !slices.Contains(st.Labels, label) {
			// What GitHub does with a label the repository never defined.
			fmt.Fprintf(os.Stderr, "could not add label: '%s' not found\n", label)
			return "", false, 1
		}
		is.Labels = append(is.Labels, label)
		return "", true, 0

	case "issue comment":
		is := issue()
		if is == nil {
			return "", false, 1
		}
		is.Comments++
		body := flagVal("--body")
		if flagVal("--body-file") == "-" {
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				return "", false, 1
			}
			body = string(b)
		}
		if body != "" {
			if is.Bodies == nil {
				is.Bodies = map[int]string{}
			}
			is.Bodies[is.Comments] = body
		}
		return "", true, 0

	case "issue close":
		is := issue()
		if is == nil {
			return "", false, 1
		}
		is.Open = false
		is.Comments++
		return "", true, 0

	case "label create":
		if st.DenyLabelCreate {
			fmt.Fprintf(os.Stderr, "HTTP 403: Resource not accessible by integration "+
				"(https://api.github.com/repos/%s/labels)\n", st.Repo)
			return "", false, 1
		}
		if slices.Contains(st.Labels, at(2)) {
			fmt.Fprintf(os.Stderr, "label already exists: %s\n", at(2))
			return "", false, 1
		}
		st.Labels = append(st.Labels, at(2))
		if d := flagVal("--description"); d != "" {
			if st.LabelDescriptions == nil {
				st.LabelDescriptions = map[string]string{}
			}
			st.LabelDescriptions[at(2)] = d
		}
		return "", true, 0

	case "label edit":
		// ensureLabelMarked's own call: -apply's remedy for a gate label
		// that exists but predates setup's own marker.
		if !slices.Contains(st.Labels, at(2)) {
			fmt.Fprintf(os.Stderr, "label not found: %s\n", at(2))
			return "", false, 1
		}
		if d := flagVal("--description"); d != "" {
			if st.LabelDescriptions == nil {
				st.LabelDescriptions = map[string]string{}
			}
			st.LabelDescriptions[at(2)] = d
		}
		return "", true, 0

	case "pr list":
		// With --head, the branch lookup the drain makes. Without one, every PR
		// in the requested state — which is how `status` finds the open PRs on
		// issue branches in a single call.
		if slices.Contains(st.HiddenRepos, flagVal("--repo")) {
			fmt.Fprintf(os.Stderr, "GraphQL: Could not resolve to a Repository with the name '%s'.\n", flagVal("--repo"))
			return "", false, 1
		}
		if head := flagVal("--head"); head != "" {
			// gh's own default is 30 rows, so a caller that wants every PR on
			// the branch has to say so here too.
			limit, err := strconv.Atoi(flagVal("--limit"))
			if err != nil {
				limit = 30
			}
			var rows []string
			for _, pr := range prsOnBranch(st, head) {
				if len(rows) < limit {
					rows = append(rows, prListJSON(head, pr, flagVal("--json"), viewerLogin(st)))
				}
			}
			return "[" + strings.Join(rows, ",") + "]", false, 0
		}
		var branches []string
		for branch, pr := range st.PRs {
			// --author matches the listed login, an empty Author being the viewer.
			if a := flagVal("--author"); a != "" && a != cmp.Or(pr.Author, viewerLogin(st)) {
				continue
			}
			if flagVal("--state") == "" ||
				strings.EqualFold(flagVal("--state"), "all") ||
				strings.EqualFold(flagVal("--state"), pr.State) {
				branches = append(branches, branch)
			}
		}
		// --limit keeps the newest that many, the way gh does, so a lookup
		// that leans on a listing misses an old PR here too.
		if limit, err := strconv.Atoi(flagVal("--limit")); err == nil && len(branches) > limit {
			slices.SortFunc(branches, func(a, b string) int { return st.PRs[b].Number - st.PRs[a].Number })
			branches = branches[:limit]
		}
		slices.Sort(branches)
		rows := make([]string, 0, len(branches))
		for _, branch := range branches {
			rows = append(rows, prListJSON(headBranch(branch), st.PRs[branch], flagVal("--json"), viewerLogin(st)))
		}
		return "[" + strings.Join(rows, ",") + "]", false, 0

	case "pr view":
		for _, pr := range st.PRs {
			if strconv.Itoa(pr.Number) != at(2) {
				continue
			}
			// The ran-on block's read. Not a poll, so it leaves MergeOnRead's
			// countdown alone.
			if flagVal("--json") == "body" {
				return fmt.Sprintf(`{"body":%q}`, pr.Body), false, 0
			}
			// designHandOff's read: which files the design PR added.
			if flagVal("--json") == "files" {
				files := make([]string, len(pr.Files))
				for i, f := range pr.Files {
					files[i] = fmt.Sprintf(`{"path":%q}`, f)
				}
				return `{"files":[` + strings.Join(files, ",") + `]}`, false, 0
			}
			merging := pr.MergeOnRead > 0
			if merging {
				pr.MergeOnRead--
				if pr.MergeOnRead == 0 {
					pr.State = "MERGED" // the human merges it on this read
				}
			}
			// The countdown has to be persisted even on the reads before the
			// merge, or every read would start it over.
			author := pr.Author
			if author == "" {
				author = viewerLogin(st)
			}
			autoMerge := "null"
			if pr.AutoMerge {
				autoMerge = `{"mergeMethod":"SQUASH"}`
			}
			assignees := make([]string, len(pr.Assignees))
			for i, a := range pr.Assignees {
				assignees[i] = fmt.Sprintf(`{"login":%q}`, a)
			}
			return fmt.Sprintf(
					`{"state":%q,"mergeable":%q,"mergeStateStatus":%q,"headRefOid":%q,"baseRefName":%q,"statusCheckRollup":%s,`+
						`"reviewDecision":%q,"reviews":%s,"commits":%s,`+
						`"author":{"login":%q},"comments":%s,"autoMergeRequest":%s,"assignees":[%s]}`,
					pr.State, pr.Mergeable, pr.MergeState, pr.Head, cmp.Or(pr.Base, "main"), rollupJSON(pr.Checks), pr.ReviewDecision,
					reviewsJSON(pr.Reviews), commitsJSON(pr.CommittedAt, pr.PushedBy),
					author, commentsJSON(pr.Comments), autoMerge, strings.Join(assignees, ",")),
				merging, 0
		}
		fmt.Fprintf(os.Stderr, "no PR #%s\n", at(2))
		return "", false, 1

	case "pr comment":
		// The Dependabot pass's rebase ask: posted as the viewer, now.
		for _, pr := range st.PRs {
			if strconv.Itoa(pr.Number) == at(2) {
				pr.Comments = append(pr.Comments, fakeComment{Author: viewerLogin(st), Body: flagVal("--body"),
					CreatedAt: time.Now().UTC().Format(time.RFC3339)})
				return "", true, 0
			}
		}
		fmt.Fprintf(os.Stderr, "no PR #%s\n", at(2))
		return "", false, 1

	case "pr merge":
		// The Dependabot pass's auto mode, and nothing else: only `--auto`
		// pinned to the PR's head is answered, so a plain merge fails loudly.
		for _, pr := range st.PRs {
			if strconv.Itoa(pr.Number) != at(2) {
				continue
			}
			if !slices.Contains(args, "--auto") || flagVal("--match-head-commit") != pr.Head {
				fmt.Fprintf(os.Stderr, "fake gh: pr merge expects --auto --match-head-commit %s\n", pr.Head)
				return "", false, 1
			}
			if pr.MergeNow {
				pr.State = "MERGED"
			} else {
				pr.AutoMerge = true
			}
			return "", true, 0
		}
		fmt.Fprintf(os.Stderr, "no PR #%s\n", at(2))
		return "", false, 1

	case "pr edit":
		// The Dependabot fix run's claim: this account, and nobody else.
		if a, r := flagVal("--add-assignee"), flagVal("--remove-assignee"); a != "" || r != "" {
			for _, pr := range st.PRs {
				if strconv.Itoa(pr.Number) != at(2) {
					continue
				}
				if a == "@me" {
					if pr.RaceAssignee != "" {
						pr.Assignees = append(pr.Assignees, pr.RaceAssignee)
					}
					pr.Assignees = append(pr.Assignees, viewerLogin(st))
				}
				if r == "@me" {
					pr.Assignees = slices.DeleteFunc(pr.Assignees, func(s string) bool { return s == viewerLogin(st) })
				}
				return "", true, 0
			}
			fmt.Fprintf(os.Stderr, "no PR #%s\n", at(2))
			return "", false, 1
		}
		// The ran-on block's write: the whole body, on stdin.
		if flagVal("--body-file") != "-" {
			fmt.Fprintf(os.Stderr, "fake gh: pr edit expects --body-file -\n")
			return "", false, 1
		}
		for _, pr := range st.PRs {
			if strconv.Itoa(pr.Number) == at(2) {
				b, err := io.ReadAll(os.Stdin)
				if err != nil {
					fmt.Fprintf(os.Stderr, "fake gh: %v\n", err)
					return "", false, 1
				}
				pr.Body = string(b)
				return "", true, 0
			}
		}
		fmt.Fprintf(os.Stderr, "no PR #%s\n", at(2))
		return "", false, 1

	case "pr create":
		// setup's own write, issue #416: one PR from
		// polako-setup. --head is the only flag every caller here needs
		// keyed on; --base, --title and --body are accepted but not
		// inspected, the same way real gh accepts them without echoing them
		// back on `pr view`.
		head := flagVal("--head")
		if head == "" {
			fmt.Fprintln(os.Stderr, "fake gh: pr create needs --head")
			return "", false, 1
		}
		if pr, ok := st.PRs[head]; ok && pr.State == "OPEN" {
			fmt.Fprintf(os.Stderr, "a pull request for branch %q already exists\n", head)
			return "", false, 1
		}
		next := 1
		for _, pr := range st.PRs {
			if pr.Number >= next {
				next = pr.Number + 1
			}
		}
		if st.PRs == nil {
			st.PRs = map[string]*fakePR{}
		}
		st.PRs[head] = &fakePR{Number: next, State: "OPEN", Mergeable: "MERGEABLE"}
		return fmt.Sprintf("https://example.invalid/pr/%d\n", next), true, 0
	}
	fmt.Fprintf(os.Stderr, "fake gh: unhandled call %q\n", strings.Join(args, " "))
	return "", false, 1
}
