// Command releasedue says whether a release is overdue: a change to skills/
// or cmd/ has sat on main, unreleased, for more than a day. Its exit code is
// the answer — 0 no, 1 yes, 2 it can't tell — so a person can run it by hand
// and the morning job (.github/workflows/release-due.yml) can act on it.
//
// The plugin and the binary ship from one tagged commit, and an install
// resolves to that tag, never to main (docs/releasing.md). So a fix merged to
// main reaches nobody until plugin.json is bumped and a new tag cut — #169
// parked because the released skill still said `cd`, a day after the commit
// that removed it. This used to be a test, and turned CI red on main for
// every overdue day; now the morning job opens the release PR instead.
//
// Given the repo's release PRs (-prs, gh pr list JSON), it also says what
// the morning job should do about them; see decide.
//
// By hand: `go run ./scripts/releasedue`. `go run` turns any non-zero exit
// into 1, so build it first if 2 matters.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// grace is how long a change on a shipping path may sit above the newest
// release tag before it is overdue. Work between releases is normal, and a
// release on every merge would batch nothing. A day is long
// enough to batch a morning's fixes and short enough that #169's false park —
// a run handed the released skill a day after the fix for it merged — is
// caught first.
const grace = 24 * time.Hour

// botEmail is the committer start-release.yml writes its one commit as. A
// release PR whose only commit is this one is the workflow's to rebuild; any
// other commit on it is a person's, and is left alone.
const botEmail = "41898282+github-actions[bot]@users.noreply.github.com"

var releaseBranch = regexp.MustCompile(`^release-[0-9]+\.[0-9]+\.[0-9]+$`)

// plumbing matches the merges the release notes already drop: the release
// and publish PRs themselves, as a merge commit or a squash. A PR whose base
// moved only by these is not missing anything.
var plumbing = regexp.MustCompile(`^Merge pull request #[0-9]+ from \S+/(release|publish)-[0-9]+\.[0-9]+\.[0-9]+$|^chore\(release\): |^chore: publish `)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now()))
}

func run(args []string, stdout, stderr io.Writer, now time.Time) int {
	fs := flag.NewFlagSet("releasedue", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", ".", "the git checkout to read")
	ref := fs.String("ref", "origin/main", "the branch releases are cut from")
	prsFile := fs.String("prs", "", "the repo's recent PRs as `gh pr list --json number,headRefName,headRefOid,state,closedAt,url,isCrossRepository` output; turns on the action")
	outFile := fs.String("out", "", "append action=, pr= and overdue= lines to this `file` (GITHUB_OUTPUT)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "releasedue:", err)
		return 2
	}
	f, err := readFacts(*repo, *ref)
	if err != nil {
		return fail(err)
	}
	v := verdict{Overdue: f.overdue(now)}
	if *prsFile != "" {
		b, err := os.ReadFile(*prsFile)
		if err != nil {
			return fail(err)
		}
		var prs []pr
		if err := json.Unmarshal(b, &prs); err != nil {
			return fail(fmt.Errorf("%s isn't gh pr list JSON: %v", *prsFile, err))
		}
		if v, err = decide(*repo, *ref, f, prs, now); err != nil {
			return fail(err)
		}
	}
	report(stdout, f, v, now, *prsFile != "")
	if *outFile != "" {
		if err := writeOutput(*outFile, v); err != nil {
			return fail(err)
		}
	}
	if v.Overdue {
		return 1
	}
	return 0
}

type change struct {
	At      time.Time
	Short   string
	Subject string
}

type facts struct {
	LatestTag string
	// InFlight is plugin.json's version on the ref when it is ahead of the
	// newest tag: the release PR merged and cut-release.yml hasn't tagged it
	// yet. The bump is the acknowledgement, so nothing is owed.
	InFlight string
	// Unreleased is every first-parent change on a shipping path since the
	// tag, newest first.
	Unreleased []change
}

func (f facts) overdue(now time.Time) bool {
	if f.InFlight != "" || len(f.Unreleased) == 0 {
		return false
	}
	return now.Sub(f.Unreleased[len(f.Unreleased)-1].At) > grace
}

func git(repo string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func readFacts(repo, ref string) (facts, error) {
	var f facts
	if _, err := git(repo, "rev-parse", "--git-dir"); err != nil {
		return f, fmt.Errorf("%s is not a git checkout", repo)
	}
	if shallow, _ := git(repo, "rev-parse", "--is-shallow-repository"); shallow == "true" {
		return f, fmt.Errorf("%s is a shallow clone, so the release tags aren't there; run `git fetch --unshallow --tags` first", repo)
	}
	// By name, not through origin/HEAD: actions/checkout never sets that
	// symref. And not HEAD: on a feature branch, a first-parent walk from
	// HEAD can name commits that were never on main (#387).
	if _, err := git(repo, "rev-parse", "--verify", "-q", ref+"^{commit}"); err != nil {
		return f, fmt.Errorf("%s not found; fetch it first (git fetch origin main)", ref)
	}

	// The newest release by semver, not by tag date: v0.9.0 sorts after
	// v0.10.0 lexically, and a re-tag can land out of order.
	tags, err := git(repo, "tag", "--list", "v*")
	if err != nil {
		return f, err
	}
	var latest [3]int
	for _, tag := range strings.Fields(tags) {
		v, ok := semver(strings.TrimPrefix(tag, "v"))
		if ok && (f.LatestTag == "" || slices.Compare(v[:], latest[:]) > 0) {
			f.LatestTag, latest = tag, v
		}
	}
	if f.LatestTag == "" {
		return f, fmt.Errorf("no vX.Y.Z release tags in %s; run `git fetch --tags` first", repo)
	}

	manifest, err := git(repo, "show", ref+":.claude-plugin/plugin.json")
	if err != nil {
		return f, err
	}
	var m struct{ Version string }
	if err := json.Unmarshal([]byte(manifest), &m); err != nil {
		return f, fmt.Errorf("%s's plugin.json: %v", ref, err)
	}
	if v, ok := semver(m.Version); ok && slices.Compare(v[:], latest[:]) > 0 {
		f.InFlight = m.Version
		return f, nil
	}

	// First-parent, so a date is when the change landed on main — a merge
	// commit's — not when it was written on a branch. Test files are dropped:
	// they never reach a `go install` user.
	f.Unreleased, err = changes(repo, f.LatestTag+".."+ref, "--", "skills", "cmd", ":(exclude)*_test.go")
	return f, err
}

// changes lists first-parent commits in a range, newest first.
func changes(repo, rng string, paths ...string) ([]change, error) {
	out, err := git(repo, append([]string{"log", "--first-parent", "--format=%ct%x09%h%x09%s", rng}, paths...)...)
	if err != nil || out == "" {
		return nil, err
	}
	var cs []change
	for line := range strings.SplitSeq(out, "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		secs, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			continue
		}
		cs = append(cs, change{At: time.Unix(secs, 0), Short: parts[1], Subject: parts[2]})
	}
	return cs, nil
}

func semver(s string) ([3]int, bool) {
	var v [3]int
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		if p == "" || strings.ContainsFunc(p, func(r rune) bool { return r < '0' || r > '9' }) {
			return v, false
		}
		v[i], _ = strconv.Atoi(p)
	}
	return v, true
}

type pr struct {
	Number      int       `json:"number"`
	HeadRefName string    `json:"headRefName"`
	HeadRefOid  string    `json:"headRefOid"`
	State       string    `json:"state"`
	ClosedAt    time.Time `json:"closedAt"`
	URL         string    `json:"url"`
	// A fork's PR is never a release PR, whatever its branch is called:
	// anyone can open one on a public repo, and counting it would hold the
	// pipeline.
	IsCrossRepository bool `json:"isCrossRepository"`
}

// The morning job's actions.
const (
	actNone    = "none"    // nothing owed
	actStart   = "start"   // open a release PR
	actWait    = "wait"    // a person closed the last one; wait for a new change
	actRebuild = "rebuild" // regenerate the open, untouched PR
	actLeave   = "leave"   // a person owns the open PR; just report
	actCurrent = "current" // the open PR's notes are up to date
)

type verdict struct {
	Overdue bool
	Action  string
	PR      *pr
	// Open names every open release PR, when there is more than one.
	Open []pr
	// Missing is what merged since the open PR's base: its notes miss these.
	Missing []change
}

// decide says what the morning job does. An open release PR comes first,
// whatever its version — auto can move from a patch to a minor as features
// land, so the next version's branch is not the only one to look for:
//   - untouched (one commit, the workflow's) with merges since its base:
//     rebuild it, since those merges ship in the release but its notes never
//     name them (#71, #599, #782, #783, #920, #955, #974);
//   - a person pushed to it: leave it, and list what its notes miss;
//   - more than one open: leave them; a person picks.
//
// With none open, an overdue release starts one — unless the newest release
// PR was closed unmerged after the newest shipped change. That close means
// "not yet", so it waits for another shipped change to merge.
func decide(repo, ref string, f facts, prs []pr, now time.Time) (verdict, error) {
	v := verdict{Overdue: f.overdue(now), Action: actNone}
	var open []pr
	var lastClose time.Time
	for _, p := range prs {
		if p.IsCrossRepository || !releaseBranch.MatchString(p.HeadRefName) {
			continue
		}
		switch p.State {
		case "OPEN":
			open = append(open, p)
		case "CLOSED":
			if p.ClosedAt.After(lastClose) {
				lastClose = p.ClosedAt
			}
		}
	}
	if len(open) > 1 {
		v.Action, v.Open = actLeave, open
		return v, nil
	}
	if len(open) == 1 {
		p := open[0]
		v.PR = &p
		if _, err := git(repo, "cat-file", "-e", p.HeadRefOid+"^{commit}"); err != nil {
			return v, fmt.Errorf("#%d's head %s isn't in %s; fetch the release branches first (git fetch origin '+refs/heads/release-*:refs/remotes/origin/release-*')", p.Number, p.HeadRefOid, repo)
		}
		base, err := notesBase(repo, ref, p.HeadRefOid)
		if err != nil {
			return v, err
		}
		all, err := changes(repo, base+".."+ref)
		if err != nil {
			return v, err
		}
		for _, c := range all {
			if !plumbing.MatchString(c.Subject) {
				v.Missing = append(v.Missing, c)
			}
		}
		untouched, err := onlyBotCommit(repo, base, p.HeadRefOid)
		if err != nil {
			return v, err
		}
		switch {
		case len(v.Missing) == 0:
			v.Action = actCurrent
		case untouched:
			v.Action = actRebuild
		default:
			v.Action = actLeave
		}
		return v, nil
	}
	if !v.Overdue {
		return v, nil
	}
	if !lastClose.IsZero() && !f.Unreleased[0].At.After(lastClose) {
		v.Action = actWait
		return v, nil
	}
	v.Action = actStart
	return v, nil
}

// notesBase is the main commit the PR's notes were written against: the
// parent of the oldest commit on head's first-parent line that main lacks.
// Not the merge-base: once someone merges main into the PR ("Update
// branch"), the merge-base is main's tip, and the PR would read as up to
// date while its notes miss everything that merge brought in.
func notesBase(repo, ref, head string) (string, error) {
	own, err := git(repo, "rev-list", "--first-parent", head, "--not", ref)
	if err != nil {
		return "", err
	}
	if own == "" {
		return git(repo, "merge-base", head, ref)
	}
	lines := strings.Split(own, "\n")
	return git(repo, "rev-parse", lines[len(lines)-1]+"^")
}

// onlyBotCommit reports whether head is base plus start-release.yml's one
// commit and nothing else — no person's commit, and no merge of main.
func onlyBotCommit(repo, base, head string) (bool, error) {
	out, err := git(repo, "log", "--format=%ce%x09%s", base+".."+head)
	if err != nil {
		return false, err
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 1 {
		return false, nil
	}
	email, subject, _ := strings.Cut(lines[0], "\t")
	return email == botEmail && strings.HasPrefix(subject, "chore(release): "), nil
}

func report(w io.Writer, f facts, v verdict, now time.Time, withPRs bool) {
	switch {
	case f.InFlight != "":
		fmt.Fprintf(w, "%s is in flight: plugin.json is bumped and the tag isn't cut yet. Nothing is owed.\n", f.InFlight)
	case len(f.Unreleased) == 0:
		fmt.Fprintf(w, "%s is the newest release, and nothing on skills/ or cmd/ has merged since.\n", f.LatestTag)
	default:
		oldest := f.Unreleased[len(f.Unreleased)-1]
		fmt.Fprintf(w, "%s is the newest release. %d change(s) on skills/ or cmd/ since, the oldest %dh old (grace %dh):\n\n",
			f.LatestTag, len(f.Unreleased), int(now.Sub(oldest.At).Hours()), int(grace.Hours()))
		for _, c := range f.Unreleased {
			fmt.Fprintf(w, "- %s %s\n", c.Short, c.Subject)
		}
		fmt.Fprintln(w)
		if v.Overdue {
			fmt.Fprintln(w, "Overdue: an install resolves to a release tag, so nobody gets these until a release.")
		} else {
			fmt.Fprintln(w, "Not overdue yet.")
		}
	}
	if !withPRs {
		if v.Overdue {
			fmt.Fprintln(w, "To release: Actions → Start a release, or let the morning Release due job open the PR.")
		}
		return
	}
	switch v.Action {
	case actStart:
		fmt.Fprintln(w, "No release PR is open, so this opens one with the auto bump. Nothing ships until a person merges it.")
	case actWait:
		fmt.Fprintln(w, "The last release PR was closed unmerged after the newest change. Waiting for another change to merge.")
	case actRebuild:
		fmt.Fprintf(w, "#%d is untouched, and %d PR(s) merged since it was opened. Rebuilding it so its notes name them:\n\n", v.PR.Number, len(v.Missing))
		missing(w, v.Missing)
	case actLeave:
		if len(v.Open) > 1 {
			fmt.Fprintf(w, "%d release PRs are open. Close all but one:\n\n", len(v.Open))
			for _, p := range v.Open {
				fmt.Fprintf(w, "- #%d %s\n", p.Number, p.HeadRefName)
			}
			return
		}
		fmt.Fprintf(w, "Someone pushed to #%d, so it's left alone. Its notes miss these merges; add them by hand:\n\n", v.PR.Number)
		missing(w, v.Missing)
	case actCurrent:
		fmt.Fprintf(w, "#%d is open and its notes are up to date. It ships once a person merges it.\n", v.PR.Number)
	}
}

func missing(w io.Writer, cs []change) {
	for _, c := range cs {
		fmt.Fprintf(w, "- %s %s\n", c.Short, c.Subject)
	}
}

func writeOutput(path string, v verdict) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	n := 0
	if v.PR != nil && v.Action != actLeave {
		n = v.PR.Number
	}
	pr := ""
	if n > 0 {
		pr = strconv.Itoa(n)
	}
	action := v.Action
	if action == "" {
		action = actNone
	}
	_, err = fmt.Fprintf(f, "action=%s\npr=%s\noverdue=%t\n", action, pr, v.Overdue)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
