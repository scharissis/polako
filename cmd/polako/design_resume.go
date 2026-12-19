package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// A work shift resumes a design request that a design run has already
// started, so answering the run's question is enough to get its PR: nobody
// has to remember to rerun `polako design`. It never starts one. A design run
// is the dearest run polako makes, on the strongest model, and only the
// operator naming the issue — `polako design` — decides to pay for the first.
//
// "Started" is read off GitHub, like every other state here: the issue was
// once labelled awaiting-answer (a run asked on it), or its branch already has
// a PR. Neither is something issue text can fake; both are writes only a run
// or someone with triage rights makes.
//
// The design label skips work's -label gate. On a gated repo the queue lists
// only gated issues, and a design request filed by -brief carries `design`
// alone — so resumable designs come from a listing of their own. That opens
// nothing to strangers: applying `design` takes triage rights, the same bar
// the gate label sets.

// resumableDesigns returns, ascending, the started design requests this pass
// may work now and the ones still waiting on an answer. A read that fails
// skips that issue for the pass with one warning, never the shift.
func (s *shift) resumableDesigns(ctx context.Context, q issueQueues) (ready, blocked []int) {
	designs := q.design
	if s.cfg.label != "" {
		listed, err := listDesignRequests(ctx, s.cfg)
		if err != nil {
			s.cfg.narrate(sevWarning, "Transient: listing design requests failed (%v) — will retry next pass", err)
			return nil, nil
		}
		designs = listed
	}
	for _, d := range designs {
		if d.taken || s.skip[d.number] || !s.designStarted(ctx, d.number) {
			continue
		}
		if s.designs == nil {
			s.designs = map[int]bool{}
		}
		if !s.designs[d.number] {
			s.cfg.logf("Issue #%d is a design request a design run started — this shift resumes it as one", d.number)
			s.designs[d.number] = true
		}
		s.readRefresh(ctx, d.number)
		if d.awaiting {
			blocked = append(blocked, d.number)
		} else {
			ready = append(ready, d.number)
		}
	}
	return ready, blocked
}

// listDesignRequests is the design listing a gated shift adds: open issues
// labelled design, sorted by the same rules as the main listing so a parked,
// proposed, container or taken one is left exactly where work leaves it.
func listDesignRequests(ctx context.Context, cfg config) ([]designInfo, error) {
	fields := issueFields
	if cfg.claims {
		fields += ",assignees"
	}
	if cfg.seesExtendedFields() {
		fields += "," + subIssuesField
	}
	out, err := retryRead(ctx, cfg, "listing design requests", func() ([]byte, error) {
		return gh(ctx, cfg, "issue", "list", "--state", "open", "--limit", "200",
			"--label", designLabel, "--json", fields)
	})
	if err != nil {
		return nil, err
	}
	issues, err := parseIssueList(out)
	if err != nil {
		return nil, err
	}
	claims, err := resolveClaims(ctx, cfg, issues)
	if err != nil {
		return nil, err
	}
	return sortIssueQueues(issues, claims).design, nil
}

// designStarted reports whether a design run has already been at this issue.
// A yes is remembered for the shift, since nothing undoes it; a no is asked
// again next pass, since someone may run `polako design` on it meanwhile.
func (s *shift) designStarted(ctx context.Context, issue int) bool {
	if s.startedDesigns[issue] {
		return true
	}
	started, err := designWasStarted(ctx, s.cfg, issue)
	if err != nil {
		s.cfg.narrate(sevWarning, "Transient: checking whether design request #%d was started failed (%v) — will retry next pass",
			issue, err)
		return false
	}
	if started {
		if s.startedDesigns == nil {
			s.startedDesigns = map[int]bool{}
		}
		s.startedDesigns[issue] = true
	}
	return started
}

// readRefresh looks up a resumed design's refresh path once per shift: a
// refresh request stays one. A read that failed is asked again next pass,
// like designStarted's no, rather than running the shift without the path.
func (s *shift) readRefresh(ctx context.Context, issue int) {
	if _, done := s.refreshes[issue]; done {
		return
	}
	doc, err := refreshPathFor(ctx, s.cfg, issue, false)
	if err != nil {
		s.cfg.narrate(sevWarning, "Transient: %v — will retry next pass", err)
		return
	}
	if s.refreshes == nil {
		s.refreshes = map[int]string{}
	}
	s.refreshes[issue] = doc
}

// designWasStarted is the read behind designStarted: the issue's events for an
// awaiting-answer label, then its branch for a PR.
func designWasStarted(ctx context.Context, cfg config, issue int) (bool, error) {
	out, err := readIssueEvents(ctx, cfg, issue)
	if err != nil {
		return false, err
	}
	events, err := decodeEvents(out, issue)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(events, func(e issueEvent) bool {
		return e.Event == "labeled" && strings.EqualFold(e.Label.Name, awaitingAnswerLabel)
	}) {
		return true, nil
	}
	pr, err := prForBranch(ctx, cfg, cfg.branchPrefix+strconv.Itoa(issue))
	return pr != nil, err
}

// issueConfig is the config an issue runs under: work's own, or for a design
// request this shift resumed, the one `polako design` would have built — its
// skill and tools, its verb for the records, and opus unless -model said
// otherwise. The size policies are off: they read an Estimate a design
// request does not carry.
func (s *shift) issueConfig(issue int) config {
	if !s.designs[issue] {
		return s.cfg
	}
	cfg := s.cfg
	cfg.verb = designVerb
	cfg.skill = defaultDesignSkill
	cfg.tools = designTools
	if cfg.model == "" {
		cfg.model = designModel
	}
	cfg.effortBySize, cfg.sizeEffort, cfg.modelBySize, cfg.sizeModel = "", nil, "", nil
	// design-plan declares no evidence argument; true keeps the prompt bare,
	// as designConfig does.
	cfg.visualEvidence = true
	cfg.designRefresh = s.refreshes[issue]
	return cfg
}

// withDesigns is the pass's ready and blocked queues with the resumable design
// requests merged in, -strict-order folding blocked into ready as openIssues
// does for the rest.
func (s *shift) withDesigns(ctx context.Context, q issueQueues) (ready, blocked []int) {
	designReady, designBlocked := s.resumableDesigns(ctx, q)
	if s.cfg.strictOrder {
		designReady, designBlocked = append(designReady, designBlocked...), nil
	}
	return mergeQueue(q.ready, designReady), mergeQueue(q.blocked, designBlocked)
}

// designDone prints a resumed design's hand-off, the line `polako design`
// ends on, so a merge a shift saw says what to run next the same way.
func (s *shift) designDone(ctx context.Context, issue int, st *issueState) {
	if s.designs[issue] {
		designHandOff(ctx, s.issueConfig(issue), issue, st)
	}
}

// mergeQueue is a and b as one ascending list.
func mergeQueue(a, b []int) []int {
	out := append(slices.Clone(a), b...)
	slices.Sort(out)
	return out
}

// designResumeHint is status's needs-you clause for a design request waiting
// on an answer: who picks it up once you reply.
func designResumeHint(issue int) needsYouAsk {
	return needsYouAsk{say: fmt.Sprintf("reply on #%d — the next polako work shift picks it up, or resume it now", issue),
		cmds: []string{designRunCommand(issue)}}
}
