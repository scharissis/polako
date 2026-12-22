package main

// Reading a PR's state off GitHub and judging it: the check rollup's verdict,
// which reviews stand and whose count, and the facts a record keeps about a
// PR once it ends. supervisePR (pr.go) acts on what these return.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// The verdicts a whole check rollup reduces to. The supervisor only acts on
// checksFailing; the rest exist so the poll log says which kind of "not red"
// it saw. checksNone is not checksPassing: right after a push nothing has
// registered against the new commit yet, and calling that green is a lie.
// checksMissing is every check that reported green and a required one that
// hasn't (withRequired); classifyChecks alone can't see it. checksLost is a
// check GitHub ended without starting it, once markLost has asked.
const (
	checksNone    = "none"
	checksPending = "pending"
	checksPassing = "passing"
	checksFailing = "failing"
	checksHuman   = "needs a human"
	checksMissing = "missing"
	checksLost    = "never started"
)

// checkFailures are the conclusions that mean the branch itself is broken and a
// run has something to fix. NEUTRAL, SKIPPED and STALE are deliberately absent:
// none of them is something a change to the branch can repair, so dispatching
// at one burns an attempt on healthy code.
var checkFailures = []string{"FAILURE", "TIMED_OUT", "STARTUP_FAILURE", "ERROR"}

// checkStuck is where a check stops until a person moves it. A change to the
// branch cannot repair one of these either, so none is dispatched at — but none
// is green, and a required check sitting here is a PR that will never merge.
// It gets a verdict of its own so the poll log says which kind of "not red" it
// saw, rather than reporting "passing" at a build nobody can merge.
var checkStuck = []string{"CANCELLED", "ACTION_REQUIRED"}

// checkWaiting is the status a run gated on a deployment protection rule sits
// at before it becomes the ACTION_REQUIRED conclusion beside it. It is in
// flight in name only: nothing moves it but an approval.
const checkWaiting = "WAITING"

// checkNode is one entry of `gh pr view --json statusCheckRollup`. The array
// mixes two GraphQL types: a CheckRun reports status plus conclusion and is
// named by `name`, a StatusContext reports a single state and is named by
// `context`. Decoding both into one struct leaves the other's fields empty,
// which is exactly what tells them apart.
type checkNode struct {
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
	// When it finished, for status's broken-since (failedAt). A CheckRun
	// reports completedAt; gh gives a StatusContext only startedAt, its
	// creation time, which for a status posted once is the same moment.
	CompletedAt string `json:"completedAt"`
	StartedAt   string `json:"startedAt"`
	// Where a CheckRun's own page is: for GitHub Actions, its job
	// (actionsJobURL).
	DetailsURL   string `json:"detailsUrl"`
	WorkflowName string `json:"workflowName"`
	// neverStarted and replaced are markLost's answers about that job, not
	// GitHub's. A replaced one never started either, but a newer run of the
	// same check stands in for it, so it counts for nothing.
	neverStarted, replaced bool
}

// classifyChecks reduces a rollup to one verdict and the names that earned it.
// Pending outranks failing: a suite still running can only add to the list of
// failures, and remediating half of one wastes the run. A check stuck on a
// person does not, because nothing it is waiting for will ever arrive on its
// own — counting one as pending would hide a genuine failure beside it for as
// long as nobody approves, which is the silent forever-wait a red build used
// to be. A check waiting on an approval outranks one that never started, since
// GitHub won't rerun a run that hasn't finished; one that ended owing an
// approval doesn't hold a rerun up, so it ranks below.
func classifyChecks(nodes []checkNode) (verdict string, failing []string) {
	pending, waiting, stuck, lost := false, false, false, false
	for _, n := range nodes {
		switch {
		case n.replaced:
		case n.neverStarted:
			lost = true
		case n.Status == checkWaiting:
			waiting = true
		case n.Status != "" && n.Status != "COMPLETED", n.State == "PENDING", n.State == "EXPECTED":
			pending = true
		case slices.Contains(checkFailures, cmp.Or(n.Conclusion, n.State)):
			failing = append(failing, cmp.Or(n.Name, n.Context))
		case slices.Contains(checkStuck, n.Conclusion):
			stuck = true
		}
	}
	switch {
	case pending:
		return checksPending, nil
	case len(failing) > 0:
		return checksFailing, failing
	case waiting:
		return checksHuman, nil
	case lost:
		return checksLost, nil
	case stuck:
		return checksHuman, nil
	case len(nodes) == 0:
		return checksNone, nil
	}
	return checksPassing, nil
}

// The review states that carry a verdict, spelled the same way by a single
// review's state and — for CHANGES_REQUESTED — by the whole PR's
// reviewDecision. A review in any other state (COMMENTED, PENDING) says
// nothing about whether its author is still in the way, which is what
// latestVerdicts turns on.
const (
	reviewChangesRequested = "CHANGES_REQUESTED"
	reviewApproved         = "APPROVED"
	reviewDismissed        = "DISMISSED"
)

// prReview is one submitted review, reduced to what decides whether its author
// is still in the way, and whether that is polako's business (trustedReviewer).
type prReview struct {
	Author struct {
		Login string `json:"login"`
	} `json:"author"`
	AuthorAssociation string `json:"authorAssociation"`
	State             string `json:"state"`
	SubmittedAt       string `json:"submittedAt"`
}

// trustedAssociations are the authorAssociation values whose request for
// changes dispatches a run: the repo's owner, a member of the org that owns it, and a
// collaborator invited to it — each let in by someone who runs the repo.
// reviewPrompt spells the same list for the run, and a test holds the two
// together.
var trustedAssociations = []string{"OWNER", "MEMBER", "COLLABORATOR"}

// trustedReviewer reports whether a review's authorAssociation is one of
// trustedAssociations. On a public repo any account can submit "Request
// changes". It counts toward no branch protection, but acting on it would let
// a passer-by spend paid runs on a PR and say what gets pushed to it — the
// same door queueGate shuts on the queue, reopened one step later. Everyone
// else (CONTRIBUTOR, FIRST_TIME_CONTRIBUTOR, FIRST_TIMER, MANNEQUIN, NONE, or
// a value this build has never seen) is reported, never acted on.
//
// Not "has write access": a read-only collaborator counts. They were still
// let in by name, and checking the permission would cost a call per reviewer
// per poll. On a private repo everyone who can review is normally one of the
// three already, so this is a public-repo rule in practice.
//
// -ungated doesn't widen it. The verdict stays a function of one `pr view`
// payload, which status and unpark read without knowing a shift's flags, so
// a flag here would have them disagree with the drain. Trusting a reviewer is
// said in GitHub instead, by inviting them as a collaborator.
func trustedReviewer(association string) bool {
	return slices.Contains(trustedAssociations, association)
}

// latestVerdicts reduces every review on a PR to the standing verdict of each
// reviewer: their most recent APPROVED, CHANGES_REQUESTED or DISMISSED.
// Anything else — an ordinary comment, an unsubmitted draft — is skipped
// rather than counted, because GitHub does not let a comment clear a request
// for changes.
//
// That skip is the whole reason this reads `reviews` rather than gh's
// `latestReviews`, which is the latest review per user including comment-only
// ones: a reviewer who asks for changes and then leaves one more comment drops
// out of `latestReviews` while still blocking the PR, and a supervisor reading
// it would go back to waiting for a merge nobody was going to perform.
//
// Ordering is GitHub's own — reviews come back oldest first — so a later entry
// simply replaces an earlier one from the same reviewer.
func latestVerdicts(reviews []prReview) map[string]prReview {
	latest := make(map[string]prReview, len(reviews))
	for _, r := range reviews {
		switch r.State {
		case reviewApproved, reviewChangesRequested, reviewDismissed:
			latest[r.Author.Login] = r
		}
	}
	return latest
}

// prView is what one poll of a PR tells the supervisor.
type prView struct {
	state     string
	mergeable string
	// mergeState is GitHub's mergeStateStatus (BEHIND, BLOCKED, CLEAN, …) and
	// reviewDecision its raw review verdict, empty on a repo that requires no
	// review. Together they say whether the branch only wants updating.
	mergeState     string
	reviewDecision string
	base           string   // the base branch's name
	head           string   // head commit: what a remediation run would have moved
	checks         string   // one of the checks* verdicts
	failing        []string // the checks that earned a checksFailing verdict
	failedAt       time.Time
	reported       []string // every check in the rollup, by name
	missing        []string // required checks not in it, once readMissing has asked
	checksMovedAt  time.Time
	rollup         []checkNode // what checks, failing, failedAt and lost are judged from
	lost           []lostCheck // the checks that earned a checksLost verdict
	again          []lostCheck // the ones of those rerunLost got going again

	// The review half. changesRequested is the verdict; reviewedAt is when the
	// newest review carrying it was submitted, branchAt when the newest commit
	// on the branch was made, and shotsAt when the PR's author last linked an
	// after shot of the current head (latestShots). Those timestamps are what
	// say whether anybody has answered the review yet.
	changesRequested bool
	reviewedAt       time.Time
	branchAt         time.Time
	shotsAt          time.Time

	// outsiderRequest is a standing request for changes from a reviewer
	// trustedReviewer turns away. It is never a verdict, only something to
	// report, so a PR with a red review on it doesn't sit there unexplained.
	outsiderRequest bool

	// The `/polako` half (prcommand.go): who opened the PR, the trusted
	// comments still waiting on a run, whether an outsider left one, and the
	// newest trusted comment that isn't one (readCommands).
	author          string
	commands        []prCommand
	outsiderCommand bool
	lastReply       int64
}

// outsiderNote is what the poll line and status's review cell say about a
// request for changes nothing will act on — never "changes requested", which
// reads as a run on its way or a PR blocked.
const outsiderNote = "outsider's request, not acted on"

// reviewOutstanding reports a review asking for changes that nothing has
// answered yet.
//
// GitHub has no field for "handled": reviewDecision stays CHANGES_REQUESTED
// until somebody re-reviews, so acting on it alone would dispatch a run on
// every poll for one review. A commit newer than the review is the evidence
// instead, and it is evidence any drain can read — including one restarted
// after the run that pushed it, which is why this is not a note kept in memory.
//
// Dates rather than the commit a review names: a review carries a commit.oid,
// but gh reports it empty, so the only thing tying a review to a point in the
// branch's history is when it was submitted.
//
// A rebase counts as an answer, since it rewrites the commits with fresh
// committer dates. That is the right way round: the review is then against a
// diff that no longer exists, and re-reading it would address code nobody has.
//
// So does a newer comment of the PR author's linking an after shot of the
// current head: a review that asks only for screenshots gets them without a
// commit, and without this it would read as unanswered for good. Both dates
// here are GitHub's own, and the shot has to show the current head, so shots
// of code the branch has since moved past answer nothing.
func (p prView) reviewOutstanding() bool {
	return p.changesRequested && p.reviewedAt.After(p.branchAt) && p.reviewedAt.After(p.shotsAt)
}

// shotsAnswer reports that screenshots, not a commit, answered the review: the
// one way a review remediation that left the branch where it was still did
// its job.
func (p prView) shotsAnswer() bool {
	return p.changesRequested && !p.shotsAt.IsZero() && !p.reviewedAt.After(p.shotsAt)
}

// remediable reports whether a poll of this PR would dispatch a run. It names
// the four conditions supervisePR's switch acts on, once, so the spend caps
// can be asked about all of them together instead of at each — and so that a
// fifth kind of remediation has one more place to be added rather than a
// silent hole in the budget. A test holds the two in step.
func (p prView) remediable() bool {
	return p.mergeable == "CONFLICTING" || p.checks == checksFailing || p.reviewOutstanding() ||
		p.commandWaiting()
}

// waitWords is a waiting PR's state in plain words: its checks, whether it
// merges, then any review note. GitHub's own enum values (MERGEABLE,
// CONFLICTING) are an API's spelling, not an operator's, so none of them
// reaches the line.
func (p prView) waitWords() string {
	words := "checks " + p.checks
	switch p.checks {
	case checksNone, "":
		words = "no checks yet"
	case checksHuman:
		words = "a check is waiting on a person"
	case checksMissing:
		words = missingWords(p.missing)
	case checksLost:
		words = lostWaitWords(p.lost, p.again)
	}
	switch p.mergeable {
	case "MERGEABLE":
		words += ", no conflicts"
	case "CONFLICTING":
		words += ", has conflicts"
	case "UNKNOWN":
		words += ", GitHub hasn't worked out yet whether it merges"
	}
	return words + p.reviewNote()
}

// reviewNote explains a PR that is merely waiting on a person. Without it the
// poll line reports a green, mergeable PR every five minutes and says nothing
// about the one thing actually holding it up.
func (p prView) reviewNote() string {
	note := p.reviewVerdictNote()
	switch {
	case p.commandWaiting():
		note += ", " + commandWaitingNote
	case p.outsiderCommand:
		note += ", " + outsiderCommandNote
	}
	return note
}

func (p prView) reviewVerdictNote() string {
	switch {
	case !p.changesRequested && p.outsiderRequest:
		return ", " + outsiderNote
	case !p.changesRequested, p.reviewOutstanding():
		// Nothing to report, or a remediation is being dispatched this poll and
		// says so itself.
		return ""
	case p.reviewedAt.IsZero():
		// reviewDecision said so and no individual review did, so there is no
		// date to hold the branch against. Report the block without claiming to
		// know whether anyone has answered it.
		return ", changes requested"
	default:
		return ", changes requested and answered — waiting on a re-review"
	}
}

func prStatus(ctx context.Context, cfg config, prNumber int) (prView, error) {
	out, err := gh(ctx, cfg, "pr", "view", strconv.Itoa(prNumber),
		"--json", "state,mergeable,mergeStateStatus,headRefOid,baseRefName,statusCheckRollup,reviewDecision,reviews,commits,author,comments")
	if err != nil {
		return prView{}, err
	}
	pr, err := parsePRStatus(out)
	if err != nil {
		return prView{}, err
	}
	if err := dropHandled(ctx, cfg, &pr); err != nil {
		return prView{}, err
	}
	if pr.state == "OPEN" {
		marked, err := markLost(ctx, cfg, pr.rollup)
		if err != nil {
			return prView{}, err
		}
		if marked {
			pr.judgeChecks()
		}
	}
	return pr, nil
}

// judgeChecks works the verdict and what earned it out from the rollup.
func (p *prView) judgeChecks() {
	p.checks, p.failing = classifyChecks(p.rollup)
	p.failedAt, p.lost = time.Time{}, nil
	switch p.checks {
	case checksFailing:
		p.failedAt = failedAt(p.rollup)
	case checksLost:
		p.lost = lostChecks(p.rollup)
	}
}

// parsePRStatus reduces one `pr view` payload to the handful of facts the
// supervisor acts on. Timestamps it cannot read are left zero rather than
// failing the poll: a malformed date is not worth abandoning a PR over, and
// both fields resolve toward the cautious answer — an unreadable review date
// means no review to chase, and an unreadable commit date means the branch
// cannot be shown to have moved.
func parsePRStatus(raw []byte) (prView, error) {
	var v struct {
		State          string      `json:"state"`
		Mergeable      string      `json:"mergeable"`
		MergeState     string      `json:"mergeStateStatus"`
		HeadRefOid     string      `json:"headRefOid"`
		BaseRef        string      `json:"baseRefName"`
		Rollup         []checkNode `json:"statusCheckRollup"`
		ReviewDecision string      `json:"reviewDecision"`
		// Every review on the PR, oldest first, which is what latestVerdicts
		// reduces to one verdict per reviewer. Not gh's `latestReviews`: that
		// is the latest review per user *including* comment-only ones, so a
		// reviewer who asked for changes and then left an ordinary comment
		// drops out of it while still blocking the PR. Each carries its
		// author's authorAssociation, there since gh 1.9 first took --json;
		// one missing reads as an outsider's — reported, never acted on, the
		// safe way to be wrong.
		Reviews []prReview `json:"reviews"`
		// gh asks for the first 100 of each of these, oldest first. A PR
		// carrying more reviews or more commits than that reads as one whose
		// branch stopped moving, so its reviews look permanently outstanding
		// and it parks after -retries runs. Nothing this drain opens comes
		// close, and parking is the safe direction to be wrong in.
		Commits []struct {
			CommittedDate string `json:"committedDate"`
		} `json:"commits"`
		// Who opened the PR, and its conversation, for latestShots. A comment
		// this misses can only leave a review reading as outstanding — the
		// same safe direction.
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
		Comments []prComment `json:"comments"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return prView{}, fmt.Errorf("parsing PR status: %w", err)
	}
	pr := prView{state: v.State, mergeable: v.Mergeable, mergeState: v.MergeState,
		reviewDecision: v.ReviewDecision, base: v.BaseRef, head: v.HeadRefOid, reported: checkNames(v.Rollup), rollup: v.Rollup}
	pr.judgeChecks()

	// The reviews are the authority, not reviewDecision: GitHub leaves that
	// field empty on a repository whose branch protection does not require a
	// review, which is most of them, and a supervisor that read it alone would
	// never see a requested change on any of those. It is still read, so a
	// repository that does require reviews is honoured even if its individual
	// verdicts have since been superseded. It needs no trustedReviewer check:
	// GitHub counts only reviewers with write access toward it, and nobody has
	// that unless someone who runs the repo granted it.
	pr.changesRequested = v.ReviewDecision == reviewChangesRequested
	// Reduced first, then filtered: each reviewer's latest verdict stands,
	// whoever they are now, and only then is its author asked whether it may
	// dispatch anything. The other order would let a login's older, trusted
	// request stand after that same login approved as an outsider — adding a
	// run today's reading wouldn't dispatch. This way round the filter can
	// only ever take one away.
	for _, r := range latestVerdicts(v.Reviews) {
		if r.State != reviewChangesRequested {
			continue
		}
		if !trustedReviewer(r.AuthorAssociation) {
			pr.outsiderRequest = true
			continue
		}
		pr.changesRequested = true
		if at, err := time.Parse(time.RFC3339, r.SubmittedAt); err == nil && at.After(pr.reviewedAt) {
			pr.reviewedAt = at
		}
	}
	for _, c := range v.Commits {
		if at, err := time.Parse(time.RFC3339, c.CommittedDate); err == nil && at.After(pr.branchAt) {
			pr.branchAt = at
		}
	}
	pr.checksMovedAt = checksMovedAt(pr.branchAt, v.Rollup)
	pr.shotsAt = latestShots(v.Author.Login, v.HeadRefOid, v.Comments)
	pr.author = v.Author.Login
	pr.commands, pr.outsiderCommand, pr.lastReply = readCommands(v.Comments)
	return pr, nil
}

// lookupPRFacts asks GitHub what a PR turned out to be: how large the change
// was, how much review it drew, and when it opened and merged. Those are the
// numbers no event stream can know, and the two timestamps are authoritative
// where a record's own are inferred.
//
// It exists for the issue record alone, so a drain that keeps none (-metrics
// off, no stats repo) makes no call at all, and a lookup that fails records the outcome without it — losing
// the record over an enrichment would drop exactly the terminal rows the
// dataset is for.
func lookupPRFacts(ctx context.Context, cfg config, prNumber int) prFacts {
	if prNumber == 0 || !cfg.recording() || ctx.Err() != nil {
		return prFacts{}
	}
	out, err := gh(ctx, cfg, "pr", "view", strconv.Itoa(prNumber),
		"--json", "additions,deletions,changedFiles,createdAt,mergedAt,reviews")
	var facts prFacts
	if err == nil {
		facts, err = parsePRFacts(out)
	}
	if err != nil {
		cfg.logf("Run data: GitHub could not say what PR #%d changed (%v) — recording the outcome without it",
			prNumber, err)
		return prFacts{}
	}
	return facts
}

// parsePRFacts keeps the numbers and drops the rest: the reviews gh returns
// carry their authors and their bodies, and a record counts them rather than
// quoting them.
func parsePRFacts(raw []byte) (prFacts, error) {
	var v struct {
		Additions    int               `json:"additions"`
		Deletions    int               `json:"deletions"`
		ChangedFiles int               `json:"changedFiles"`
		CreatedAt    string            `json:"createdAt"`
		MergedAt     string            `json:"mergedAt"`
		Reviews      []json.RawMessage `json:"reviews"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return prFacts{}, fmt.Errorf("parsing PR facts: %w", err)
	}
	return prFacts{
		Additions:    v.Additions,
		Deletions:    v.Deletions,
		ChangedFiles: v.ChangedFiles,
		Reviews:      len(v.Reviews),
		Opened:       v.CreatedAt,
		Merged:       v.MergedAt,
	}, nil
}
