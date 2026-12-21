package quality

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// commit is one entry of the ref's full history, as `git log` prints it.
type commit struct {
	sha     string
	parents []string
	when    time.Time
	subject string
	body    string
}

// pr is one pull request, read off the first-parent commit that landed it.
type pr struct {
	number int
	branch string // empty for a squash merge
	title  string
	kind   string // the title's conventional prefix: feat, fix, docs, ...
	merge  string // the first-parent commit
	base   string // where its own diff starts: merge-base, or M^1 for a squash
	head   string // where its own diff ends: M^2, or M for a squash
	when   time.Time
	// own holds the non-merge commits the merge brought in, the branch's work.
	own []*commit
}

func (p *pr) isFix() bool     { return p.kind == "fix" }
func (p *pr) isFeature() bool { return p.kind == "feat" }

// isRun says a polako run made it: the skill names its branch issue-N.
func (p *pr) isRun() bool { return runBranch.MatchString(p.branch) }

var (
	mergeSubject  = regexp.MustCompile(`^Merge pull request #(\d+) from [^/\s]+/(\S+)`)
	squashSubject = regexp.MustCompile(`^(.*\S)\s+\(#(\d+)\)$`)
	conventional  = regexp.MustCompile(`^([a-z]+)(\([^)]*\))?!?:`)
	runBranch     = regexp.MustCompile(`^issue-\d+$`)
	fixSubject    = regexp.MustCompile(`^fix(\([^)]*\))?!?:`)
	// Dependabot's own titles, for a squash merge that has no branch to go by.
	depsTitle = regexp.MustCompile(`^[a-z]+\(deps[^)]*\):`)
)

func git(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// readHistory reads every commit reachable from ref in one call, plus the
// first-parent line through it, oldest first.
func readHistory(repo, ref string) (map[string]*commit, []string, error) {
	// %x1e ends a record and %x1f a field, so a body holding anything at all
	// still parses. --no-show-signature: with log.showSignature set, gpg's
	// lines would land in front of every signed commit's record, and every
	// merge GitHub's web UI makes is signed.
	out, err := git(repo, "log", "--no-show-signature", "--format=%H%x1f%P%x1f%ct%x1f%s%x1f%b%x1e", ref)
	if err != nil {
		return nil, nil, err
	}
	commits := map[string]*commit{}
	for _, rec := range strings.Split(out, "\x1e") {
		rec = strings.TrimLeft(rec, "\n")
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\x1f", 5)
		if len(f) != 5 {
			return nil, nil, fmt.Errorf("git log: unexpected record %q", rec)
		}
		ts, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil {
			return nil, nil, fmt.Errorf("git log: bad time %q", f[2])
		}
		commits[f[0]] = &commit{
			sha:     f[0],
			parents: strings.Fields(f[1]),
			when:    time.Unix(ts, 0).UTC(),
			subject: f[3],
			body:    f[4],
		}
	}
	first, err := git(repo, "rev-list", "--first-parent", "--reverse", ref)
	if err != nil {
		return nil, nil, err
	}
	return commits, strings.Fields(first), nil
}

// landedBy maps every commit to the first-parent commit that brought it into
// the line. Walking the line oldest first, everything reachable from M^1 is
// already claimed by the time M is reached, so what's left reachable from M
// is exactly what M brought in.
func landedBy(commits map[string]*commit, line []string) map[string]string {
	owner := make(map[string]string, len(commits))
	for _, m := range line {
		stack := []string{m}
		for len(stack) > 0 {
			sha := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if _, seen := owner[sha]; seen {
				continue
			}
			c, ok := commits[sha]
			if !ok {
				continue // beyond a shallow clone's edge
			}
			owner[sha] = m
			stack = append(stack, c.parents...)
		}
	}
	return owner
}

// parsePR reads a PR off a first-parent commit, or returns nil when the
// commit isn't one: a direct commit, or a merge with some other subject.
func parsePR(c *commit) *pr {
	if m := mergeSubject.FindStringSubmatch(c.subject); m != nil && len(c.parents) >= 2 {
		n, _ := strconv.Atoi(m[1])
		title, _, _ := strings.Cut(strings.TrimSpace(c.body), "\n")
		return &pr{number: n, branch: m[2], title: strings.TrimSpace(title), merge: c.sha, head: c.parents[1], when: c.when}
	}
	if m := squashSubject.FindStringSubmatch(c.subject); m != nil && len(c.parents) == 1 {
		n, _ := strconv.Atoi(m[2])
		return &pr{number: n, title: m[1], merge: c.sha, base: c.parents[0], head: c.sha, when: c.when}
	}
	return nil
}

// leftOut says a PR isn't anyone's change to the code: a release, a publish,
// or a Dependabot bump.
func leftOut(p *pr) bool {
	b, t := p.branch, p.title
	return strings.HasPrefix(b, "release-") || strings.HasPrefix(b, "publish-") ||
		strings.HasPrefix(b, "dependabot/") ||
		strings.HasPrefix(t, "chore(release)") || strings.HasPrefix(t, "chore: publish") ||
		depsTitle.MatchString(t)
}

// readPRs returns every PR on the line, oldest first, with its own commits
// and, for those merged on or after since, its diff's base resolved: a
// merge-base is a git call apiece, and nothing reads an older PR's diff.
// Left-out PRs are dropped here, so nothing later can count one, or trace a
// fix to one.
func readPRs(repo string, commits map[string]*commit, line []string, since time.Time) ([]*pr, map[string]*pr, error) {
	owner := landedBy(commits, line)
	byMerge := map[string]*pr{}
	var prs []*pr
	for _, sha := range line {
		c, ok := commits[sha]
		if !ok {
			continue // a record the log printed in some shape readHistory missed
		}
		p := parsePR(c)
		if p == nil || leftOut(p) {
			continue
		}
		if m := conventional.FindStringSubmatch(p.title); m != nil {
			p.kind = m[1]
		}
		if p.base == "" && !p.when.Before(since) {
			// Three dots, not two: M^1 also holds whatever main gained after
			// the branch was cut, which isn't this PR's change.
			out, err := git(repo, "merge-base", commits[sha].parents[0], p.head)
			if err != nil {
				return nil, nil, err
			}
			p.base = strings.TrimSpace(out)
		}
		byMerge[sha] = p
		prs = append(prs, p)
	}
	for sha, m := range owner {
		p, ok := byMerge[m]
		if !ok || sha == m {
			continue
		}
		if c := commits[sha]; len(c.parents) < 2 {
			p.own = append(p.own, c)
		}
	}
	return prs, prsByCommit(owner, byMerge), nil
}

// prsByCommit is landedBy with the line's commits swapped for their PRs.
func prsByCommit(owner map[string]string, byMerge map[string]*pr) map[string]*pr {
	out := map[string]*pr{}
	for sha, m := range owner {
		if p, ok := byMerge[m]; ok {
			out[sha] = p
		}
	}
	return out
}
