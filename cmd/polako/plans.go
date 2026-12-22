package main

// `status` gains a plans section: what state each document under
// docs/designs/ is in, derived from the issues whose footer names it — never
// written down, so it cannot go stale. See
// docs/designs/done/plan-conventions.md for the convention this reads back,
// and footer.go for the parser it reads bodies with.
//
// One gh call for the footers, plus one for issues that link a doc by path
// (plandoclinks.go): every issue, open or closed, whose body carries the
// footer phrase. The search is a pre-filter — parsePlanFooter's
// own strictness is what actually decides whether a hit is a real footer, so
// a body that merely mentions the phrase in prose is dropped here the same
// way its own tests already prove.
//
// A footer may still say docs/plans/<x>.md — a proposal filed before the
// docs/plans → docs/designs rename (issue #554), and footers are never
// edited after the fact. canonicalPlanDocPath resolves that alias before
// grouping, so an old and a new footer for the same document still group
// together, and planDocArchived checks docs/designs/done/ too before
// anything is reported gone.
//
// A finished design moves to docs/designs/done/<x>.md, unchanged (issue
// #620). The folder is the status: a file there reads done whatever its
// footers say, and its footers still name docs/designs/<x>.md, the path it
// had when they were filed.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// planDocsLimit bounds the one search call this derivation makes. A repo
// whose stamped issues outgrow it gets a warning naming the bound, rather
// than a report that quietly shows less than the truth. Same size as the
// queue listing's own bound (backlog.go) — no reasoning here favors a
// different number.
const planDocsLimit = 200

// planDocsDir is where design documents live today. planDocsDirAlias is
// where an issue's footer may still say they live — see the package doc
// comment above. planDocsDoneDir is where a finished one moves to.
const (
	planDocsDir      = "docs/designs"
	planDocsDirAlias = "docs/plans"
	planDocsDoneDir  = planDocsDir + "/done"
)

// planFooterSearchPhrase is what the gh search asks for: planFooterPrefix,
// trimmed of the trailing space GitHub's phrase search does not want. Tied to
// the contract constant rather than a second literal, so the two cannot
// drift apart.
var planFooterSearchPhrase = strings.TrimSpace(planFooterPrefix)

// planDocState is a plan document's derived state — never written down,
// always read back from the issues whose footer names it. See
// docs/designs/done/plan-conventions.md's table.
type planDocState string

const (
	planDraft    planDocState = "draft"
	planProposed planDocState = "proposed"
	planActive   planDocState = "active"
	planDone     planDocState = "done"
)

// planDocStatus is one line of the plans section.
type planDocStatus struct {
	path  string
	state planDocState
	// containers is the subset of the doc's naming issues that are
	// themselves containers (a non-zero sub-issue rollup), ascending by
	// number — reusing containerInfo so containerRefs renders them exactly
	// as the queue's own containers row does.
	containers []containerInfo
	// openChildren is the sum of total-completed across those containers:
	// how much of the work those epics still track is unfinished.
	openChildren int
	// committed is when the doc last changed on this checkout, unix seconds,
	// 0 when git couldn't say. draftDocs orders by it, newest first.
	committed int64
	// open and closed are the naming issues that aren't retire issues, by
	// state; retire is the retire issues (retire.go), either state. What the
	// retire sweep decides on.
	open, closed, retire []int
	// nameTaken is a doc directly under docs/designs/ whose file name done/
	// already has. Footers name docs/designs/<x>.md for both, so the new doc
	// inherits the old one's issues and nothing can tell them apart: it's
	// never a draft and never retired, only asked to be renamed, to renameTo.
	nameTaken bool
	renameTo  string
	// staleReasons is why a draft wants a look rather than a plan run, set by
	// markStaleDrafts against status's now. Empty for a fresh draft.
	staleReasons []string
	// drift is what moved under a draft since it was measured
	// (designdrift.go), nil when git couldn't say or it isn't a draft.
	drift *designDrift
	// mentions is a draft's closed links (plandoclinks.go): issues that name
	// it by path but can't say whether it was planned by hand, so its plan
	// ask names them for a person to check.
	mentions []int
	// verdict is what a work shift does about a done doc still directly under
	// docs/designs/ (plansretire.go), empty for every other doc.
	verdict retireVerdict
	// hold is what holds that retire back (retirewait.go), and dir is -dir,
	// for the ask local edits get.
	hold retireHold
	dir  string
}

// goneDoc is a footer naming a document that no longer exists on disk, with
// the issue numbers that name it — a deleted plan's leftovers, kept visible
// rather than silently dropped. issues is every naming issue, open or
// closed; openIssues is the subset still open. The text report names only a
// doc with an open issue, by those issues; -json keeps every one.
type goneDoc struct {
	path       string
	issues     []int
	openIssues []int
}

// planDocsSnapshot is the whole plans section.
type planDocsSnapshot struct {
	docs []planDocStatus
	gone []goneDoc
	// truncated is set when the search call hit planDocsLimit — the states
	// above may be derived from an incomplete set of issues, and the render
	// says so rather than presenting them as certain.
	truncated bool
	// linksIncomplete is set when the link search (plandoclinks.go) failed or
	// hit its own bound, so a doc planned by hand may still read as a draft.
	// Kept apart from truncated, which retire.go acts on and links never feed.
	linksIncomplete bool
	// checkout is set when docs/designs was read off disk. Without it the text
	// table has no done/ folder to point at, so it folds done rows by state.
	checkout bool
	// retireLabel is the gate label the verdicts were decided under, for the
	// ask that names it.
	retireLabel string
}

// ghPlanIssue is one row of the plans search:
// `gh issue list --state all --search '"<phrase>" in:body' --json
// number,state,labels,body,subIssuesSummary`.
type ghPlanIssue struct {
	Number    int       `json:"number"`
	State     string    `json:"state"`
	Labels    []ghLabel `json:"labels"`
	Body      string    `json:"body"`
	SubIssues struct {
		Total     int `json:"total"`
		Completed int `json:"completed"`
	} `json:"subIssuesSummary"`
}

// readPlanDocs derives the plans section, counting issues that link a doc by
// path as well as footer ones (plandoclinks.go). Best-effort from the
// caller's point of view (see readStatus): a failure here is not reason
// enough to fail the whole snapshot, the same tolerance the usage probe and
// the quiet spans already get. A failed link search only sets
// linksIncomplete.
func readPlanDocs(ctx context.Context, cfg config) (planDocsSnapshot, error) {
	return readPlanDocsWith(ctx, cfg, true)
}

// readPlanFooters is readPlanDocs from footers alone, one gh call: what
// retire.go decides on.
func readPlanFooters(ctx context.Context, cfg config) (planDocsSnapshot, error) {
	return readPlanDocsWith(ctx, cfg, false)
}

func readPlanDocsWith(ctx context.Context, cfg config, links bool) (planDocsSnapshot, error) {
	// Asks for one row past the bound: that's the only way to tell "exactly
	// planDocsLimit issues, nothing missed" from "more than planDocsLimit,
	// truncated" — both would otherwise come back as exactly planDocsLimit
	// rows and be indistinguishable.
	//
	// A gh too old for the sub-issue rollup refuses the field the way it
	// refuses the queue listing's, and the same per-shift memo skips it: the
	// section then shows each doc's state with no container rows, and the
	// queue listing that runs first has already said why.
	raw, err := retryRead(ctx, cfg, "listing plan-stamped issues", func() ([]byte, error) {
		list := func(fields string) ([]byte, error) {
			return gh(ctx, cfg, "issue", "list", "--state", "all",
				"--search", `"`+planFooterSearchPhrase+`" in:body`,
				"--json", fields,
				"--limit", strconv.Itoa(planDocsLimit+1))
		}
		if !cfg.seesExtendedFields() {
			return list("number,state,labels,body")
		}
		out, err := list("number,state,labels,body," + subIssuesField)
		if unknownJSONField(err) {
			cfg.dropExtendedFields()
			return list("number,state,labels,body")
		}
		return out, err
	})
	if err != nil {
		return planDocsSnapshot{}, err
	}

	var issues []ghPlanIssue
	if err := json.Unmarshal(raw, &issues); err != nil {
		return planDocsSnapshot{}, fmt.Errorf("parsing plan-stamped issue list: %w", err)
	}

	// Links only ever describe a doc on disk, so they're read only with a
	// checkout to check against.
	src := planDocSources{issues: issues, linksComplete: true}
	if _, haveLocal := localPlanDocs(cfg.dir); haveLocal {
		if links {
			src.linked, src.linksComplete = readDocLinks(ctx, cfg)
		}
		src.committed = docCommitTimes(ctx, cfg)
	}
	return planDocsFrom(cfg.dir, src), nil
}

// planDocSources is everything planDocsFrom reads besides the checkout:
// the footer search's issues, the link search's grouping and whether it was
// whole, and when each doc last changed.
type planDocSources struct {
	issues        []ghPlanIssue
	linked        map[string][]ghPlanIssue
	linksComplete bool
	committed     map[string]int64
}

// planDocsFrom derives the plans section from what readPlanDocsWith read
// and the checkout at dir. Split out so the snapshot replay
// (snapshot_test.go) runs it on this repo's real issues.
func planDocsFrom(dir string, src planDocSources) planDocsSnapshot {
	local, haveLocal := localPlanDocs(dir)
	localSet := make(map[string]bool, len(local))
	for _, d := range local {
		localSet[d] = true
	}
	issues := src.issues
	snap := planDocsSnapshot{}
	if len(issues) > planDocsLimit {
		snap.truncated = true
		issues = issues[:planDocsLimit]
	}

	byDoc := map[string][]ghPlanIssue{}
	for _, is := range issues {
		footer, ok := parsePlanFooter(is.Body)
		if !ok {
			continue
		}
		if planFooterIsBrief(footer.doc) {
			continue
		}
		// A plan run on a doc outside docs/designs/ — docs/VISION.md, the
		// README's first plan, or any -design path — names a file with no
		// state to show. Not a row, and never gone while it's on disk. The
		// raw path is checked before the aliases: in another repo a live
		// plans/<x>.md is just a doc, not polako's own old layout.
		if !strings.HasPrefix(footer.doc, planDocsDir+"/") && planDocOnDisk(dir, footer.doc) {
			continue
		}
		doc := canonicalPlanDocPath(footer.doc)
		byDoc[doc] = append(byDoc[doc], is)
	}
	// Links only ever describe a doc on disk: one naming a deleted doc is
	// prose, not a footer left behind, so it never reaches the gone line.
	linked := src.linked
	snap.linksIncomplete = !src.linksComplete

	snap.checkout = haveLocal
	if haveLocal {
		for _, path := range local {
			d := planDocStatusFrom(path, byDoc[path], linked[path])
			d.committed = src.committed[path]
			if planDocArchived(dir, path) {
				d.nameTaken, d.renameTo = true, freeDesignName(dir, path, byDoc)
			}
			snap.docs = append(snap.docs, d)
		}
		for _, path := range localDoneDocs(dir) {
			key := planDocsDir + "/" + strings.TrimPrefix(path, planDocsDoneDir+"/")
			d := planDocStatusFrom(path, byDoc[key], linked[key])
			d.state = planDone
			snap.docs = append(snap.docs, d)
		}
		for _, doc := range sortedKeys(byDoc) {
			if localSet[doc] || planDocArchived(dir, doc) {
				continue
			}
			var numbers, openNumbers []int
			for _, is := range byDoc[doc] {
				numbers = append(numbers, is.Number)
				if strings.EqualFold(is.State, "open") {
					openNumbers = append(openNumbers, is.Number)
				}
			}
			slices.Sort(numbers)
			slices.Sort(openNumbers)
			snap.gone = append(snap.gone, goneDoc{path: doc, issues: numbers, openIssues: openNumbers})
		}
	} else {
		// No local docs/designs to check existence against — a -repo run with
		// no matching checkout, most likely. Report what GitHub says without
		// claiming to know which of these are gone.
		for _, doc := range sortedKeys(byDoc) {
			snap.docs = append(snap.docs, planDocStatusFrom(doc, byDoc[doc], nil))
		}
	}
	sortPlanDocs(snap.docs)
	return snap
}

// planDocStateOrder ranks a row's state for sorting: active first (the thing
// most worth a look), proposed next (behind the curation gate but moving),
// draft (nothing filed yet), done last (nothing left to do) — then by path
// within a state.
var planDocStateOrder = map[planDocState]int{
	planActive:   0,
	planProposed: 1,
	planDraft:    2,
	planDone:     3,
}

func sortPlanDocs(docs []planDocStatus) {
	slices.SortFunc(docs, func(a, b planDocStatus) int {
		if r := planDocStateOrder[a.state] - planDocStateOrder[b.state]; r != 0 {
			return r
		}
		return strings.Compare(a.path, b.path)
	})
}

// canonicalPlanDocPath resolves the docs/plans → docs/designs alias: a
// footer filed before issue #554's rename still says docs/plans/<x>.md, and
// footers are never edited after the fact, so the alias lives here instead.
// Older still, plans/<x>.md predates docs/plans/ (#101–106) and maps the same
// way. A path already under docs/designs/ — or naming none of these — passes
// through unchanged.
func canonicalPlanDocPath(doc string) string {
	for _, alias := range []string{planDocsDirAlias + "/", "plans/"} {
		if rest, ok := strings.CutPrefix(doc, alias); ok {
			return planDocsDir + "/" + rest
		}
	}
	return doc
}

// planFooterIsBrief reports whether a footer's source is a `plan -brief`
// rather than a file. The skill writes that footer itself and the wording
// varies ("an inline brief", "the operator's brief"), so parsePlanFooter's
// first field is a bare word like "an". A path has a / or a dot; a word
// has neither.
func planFooterIsBrief(doc string) bool {
	return !strings.ContainsAny(doc, "/.")
}

// planDocOnDisk reports whether doc, a forward-slash path, is a file under
// dir. The path comes from an issue body, so one reaching outside dir is
// never looked up.
func planDocOnDisk(dir, doc string) bool {
	if !filepath.IsLocal(filepath.FromSlash(doc)) {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(doc)))
	return err == nil && !info.IsDir()
}

// planDocArchived reports whether doc — already canonicalized to
// docs/designs/<name>.md — has been moved under docs/designs/done/, so the
// gone check doesn't report a finished design as deleted.
func planDocArchived(dir, doc string) bool {
	rest, ok := strings.CutPrefix(doc, planDocsDir+"/")
	if !ok {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(planDocsDoneDir), rest))
	return err == nil
}

// freeDesignName is the first docs/designs/<x>-N.md, N from 2, that neither
// docs/designs/ nor done/ has and no footer names — a deleted doc's footers
// would otherwise land on the renamed one.
func freeDesignName(dir, doc string, footers map[string][]ghPlanIssue) string {
	stem := strings.TrimSuffix(doc, ".md")
	for n := 2; ; n++ {
		next := fmt.Sprintf("%s-%d.md", stem, n)
		if _, named := footers[next]; !named && !planDocOnDisk(dir, next) && !planDocArchived(dir, next) {
			return next
		}
	}
}

// sortedKeys returns a map's keys, ascending, so a derivation built from map
// grouping still reports in a stable order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// planDocClauses is status's `needs you` clauses for design docs.
func planDocClauses(plans planDocsSnapshot) []needsYouAsk {
	var parts []needsYouAsk
	// A done design moves to docs/designs/done/
	// (docs/designs/done/plan-conventions.md), through a retire issue. Only
	// a doc no work shift will file one for gets an ask (plansretire.go): the
	// rest are the shift's, or already a queue row a human can close.
	for _, d := range plans.docs {
		if d.nameTaken {
			parts = append(parts, needsYouAsk{
				say:  "rename this design: done/ already has its name, so their issues can't be told apart",
				cmds: []string{fmt.Sprintf("git mv %s %s", d.path, d.renameTo)},
			})
			continue
		}
		if ask, ok := retireAsk(d, plans.retireLabel); ok {
			parts = append(parts, ask)
		}
	}
	// A draft is a design merged into the checkout with nothing proposed from
	// it yet (issue #736). Only a person starts that `plan` run. One ask for
	// them all: the sentence is the same for every draft, and only the
	// commands differ. A stale draft gets its own ask, since its reasons are
	// its own.
	// A draft with mentions gets its own ask too: the issues that name it are
	// its own, and a person should look before a second plan files twice.
	byPath := map[string]planDocStatus{}
	for _, d := range plans.docs {
		byPath[d.path] = d
	}
	var drafts []string
	for _, path := range draftDocs(plans) {
		d := byPath[path]
		switch {
		case len(d.staleReasons) > 0:
			ask := staleDraftAsk(path, d.staleReasons)
			ask.say += mentionsNote(d.mentions)
			parts = append(parts, ask)
		case len(d.mentions) > 0:
			parts = append(parts, needsYouAsk{
				say:  "propose tickets from this draft" + mentionsNote(d.mentions),
				cmds: []string{"polako plan -design " + path},
			})
		default:
			drafts = append(drafts, path)
		}
	}
	if len(drafts) == 0 {
		return parts
	}
	ask := needsYouAsk{say: "propose tickets from this draft"}
	if len(drafts) > 1 {
		ask.say = "propose tickets from these drafts, one run each, newest first"
	}
	for _, d := range drafts {
		ask.cmds = append(ask.cmds, "polako plan -design "+d)
	}
	return append(parts, ask)
}

// mentionsNote is the clause a draft's closed links add to its plan ask,
// empty when it has none.
func mentionsNote(mentions []int) string {
	if len(mentions) == 0 {
		return ""
	}
	refs := make([]string, len(mentions))
	for i, n := range mentions {
		refs[i] = "#" + strconv.Itoa(n)
	}
	verb := "mention"
	if len(refs) == 1 {
		verb = "mentions"
	}
	return fmt.Sprintf(" (%s %s it: check they didn't plan it by hand)", andList(refs), verb)
}

// draftDocs is every design doc with nothing proposed from it yet, by path.
// The designs README is the folder's index, never a plan. A truncated search
// may have missed a doc's issues, and telling someone to plan it again on
// that guess files its tickets twice, so it names none — and the same for a
// link search that failed or hit its bound.
func draftDocs(plans planDocsSnapshot) []string {
	if plans.truncated || plans.linksIncomplete {
		return nil
	}
	var drafts []planDocStatus
	for _, d := range plans.docs {
		if d.state == planDraft && d.path != designsReadmePath && !d.nameTaken {
			drafts = append(drafts, d)
		}
	}
	// Newest first: the draft a person most likely means is the design they
	// just merged, not the oldest one left lying in the folder.
	slices.SortStableFunc(drafts, func(a, b planDocStatus) int { return cmp.Compare(b.committed, a.committed) })
	paths := make([]string, len(drafts))
	for i, d := range drafts {
		paths[i] = d.path
	}
	return paths
}

// docCommitTimes is when each file under docs/designs last changed, from one
// `git log` over the folder. Best-effort: an empty map leaves every draft at
// 0, so they keep their folder order. First-parent with -m dates a doc by
// the merge that brought it in, not the branch commit that wrote it: a design
// PR can wait weeks on answers, and its own commit date would call it stale
// the day it lands.
func docCommitTimes(ctx context.Context, cfg config) map[string]int64 {
	out, err := git(ctx, cfg, "log", "--first-parent", "-m", "--format=@%ct", "--name-only", "--", planDocsDir)
	times := map[string]int64{}
	if err != nil {
		return times
	}
	var at int64
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "@"):
			at, _ = strconv.ParseInt(line[1:], 10, 64)
		case line != "":
			if _, seen := times[line]; !seen {
				times[line] = at // newest first, so the first sighting is the latest change
			}
		}
	}
	return times
}

// localPlanDocs lists the *.md files directly under docs/designs in the given
// checkout — not done/, which localDoneDocs reads, so a finished design is
// never mistaken for a draft — logical forward-slash paths (docs/designs/foo.md) matching how a
// footer names them regardless of host OS. ok is false when the directory
// could not be read at all — distinct from a real, empty directory — so the
// caller never mistakes "couldn't check" for "confirmed gone".
func localPlanDocs(dir string) (docs []string, ok bool) {
	entries, err := os.ReadDir(filepath.Join(dir, "docs", "designs"))
	if err != nil {
		return nil, false
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		docs = append(docs, "docs/designs/"+e.Name())
	}
	slices.Sort(docs)
	return docs, true
}

// localDoneDocs lists the *.md files under docs/designs/done, the same shape
// as localPlanDocs. A missing done/ is the common case and just means none.
func localDoneDocs(dir string) []string {
	entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(planDocsDoneDir)))
	if err != nil {
		return nil
	}
	var docs []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		docs = append(docs, planDocsDoneDir+"/"+e.Name())
	}
	slices.Sort(docs)
	return docs
}

// planDocStatusFrom derives one document's line from the issues whose
// footer names it and the issues that link it (plandoclinks.go). See
// docs/designs/done/plan-conventions.md's table: no issues is draft; all
// closed is done; any issue still open and past the `proposed` gate is
// active; otherwise every naming issue is still open-and-proposed or
// closed-early with nothing past the gate yet, which reads as proposed.
//
// Links never make a doc done (issue #910): a closed issue that mentions a
// path may only have quoted a status table, so with footer issues the
// footers alone decide, the same set retire.go reads. With none, an open
// link lifts the doc out of draft, so it isn't planned twice (#837); once
// every link is closed it's a draft again, with the links kept as mentions
// for its plan ask to name. The containers and the open, closed and retire
// lists stay footer-only.
func planDocStatusFrom(path string, issues, linked []ghPlanIssue) planDocStatus {
	counted := issues
	if len(issues) == 0 {
		for _, is := range linked {
			if strings.EqualFold(is.State, "open") {
				counted = linked
				break
			}
		}
	}
	if len(counted) == 0 {
		d := planDocStatus{path: path, state: planDraft}
		for _, is := range linked {
			d.mentions = append(d.mentions, is.Number)
		}
		slices.Sort(d.mentions)
		return d
	}

	allClosed := true
	anyPastGate := false
	for _, is := range counted {
		if !strings.EqualFold(is.State, "open") {
			continue
		}
		allClosed = false
		if !hasLabel(is.Labels, proposedLabel) {
			anyPastGate = true
		}
	}
	state := planProposed
	switch {
	case allClosed:
		state = planDone
	case anyPastGate:
		state = planActive
	}

	var containers []containerInfo
	openChildren := 0
	for _, is := range issues {
		if is.SubIssues.Total == 0 {
			continue
		}
		containers = append(containers, containerInfo{
			number:    is.Number,
			total:     is.SubIssues.Total,
			completed: is.SubIssues.Completed,
			held:      hasLabel(is.Labels, needsHumanLabel) || hasLabel(is.Labels, proposedLabel),
			closed:    !strings.EqualFold(is.State, "open"),
		})
		openChildren += is.SubIssues.Total - is.SubIssues.Completed
	}
	slices.SortFunc(containers, func(a, b containerInfo) int { return a.number - b.number })

	d := planDocStatus{path: path, state: state, containers: containers, openChildren: openChildren}
	for _, is := range issues {
		switch {
		case isRetireIssue(is.Body):
			d.retire = append(d.retire, is.Number)
		case strings.EqualFold(is.State, "open"):
			d.open = append(d.open, is.Number)
		default:
			d.closed = append(d.closed, is.Number)
		}
	}
	return d
}

// --- rendering ---

// printPlanDocs prints the docs/designs/ section built by readPlanDocs: one
// row per document still in progress, its derived state, and — only when
// some row has one — its container issues and how many of their children are
// still open. Finished docs fold into one count line (issue #868): the repo
// adds a design a week, and a row with nothing to act on buries the ones that
// need you. A done doc not yet moved to done/ keeps its row, since the move is
// still owed. Absent when there is nothing to say — no local docs/designs and
// no gone footer either — the same "no line on a healthy backlog" rule
// formatNeedsYouText (statusrender.go) follows. -json keeps every doc.
func printPlanDocs(w io.Writer, rpt report, plans planDocsSnapshot) {
	// Only a gone doc an open issue still names is worth a line: one whose
	// issues are all closed is a plan that ran its course and was deleted.
	// -json keeps every one.
	var gone []string
	for _, g := range plans.gone {
		if len(g.openIssues) > 0 {
			gone = append(gone, fmt.Sprintf("%s (%s)", g.path, issueRefs(g.openIssues)))
		}
	}
	if len(plans.docs) == 0 && len(gone) == 0 {
		return
	}
	var shown []planDocStatus
	folded := 0
	for _, d := range plans.docs {
		if planDocFolds(d, plans.checkout) {
			folded++
			continue
		}
		shown = append(shown, d)
	}
	withContainers := slices.ContainsFunc(shown, func(d planDocStatus) bool { return len(d.containers) > 0 })
	if len(shown) > 0 {
		header := []string{"Doc", "State"}
		if withContainers {
			header = append(header, "Containers", "Open children")
		}
		// Stale only where needs you says what to do about it: never the
		// designs README, nor any draft while the search is incomplete.
		asked := map[string]bool{}
		for _, p := range draftDocs(plans) {
			asked[p] = true
		}
		rows := make([][]string, 0, len(shown))
		for _, d := range shown {
			state := string(d.state)
			if d.nameTaken {
				state = "name taken"
			} else if d.hold.pr != 0 {
				state += fmt.Sprintf(", retire waits on #%d", d.hold.pr)
			} else if d.hold.local {
				state += ", retire waits on local edits"
			} else if d.verdict == retireFiles {
				state += ", retires next shift"
			} else if len(d.staleReasons) > 0 && asked[d.path] {
				state += ", stale"
			}
			row := []string{d.path, state}
			if withContainers {
				row = append(row, planContainersCell(d), planOpenChildrenCell(d))
			}
			rows = append(rows, row)
		}
		printTable(w, rpt, "Design docs", header, rows, len(header))
	} else {
		fmt.Fprintf(w, "\n%s\n", rpt.bold("Design docs"))
	}
	if folded > 0 {
		if plans.checkout {
			fmt.Fprintf(w, "  (%d done, in %s/)\n", folded, planDocsDoneDir)
		} else {
			fmt.Fprintf(w, "  (%d done)\n", folded)
		}
	}
	if len(gone) > 0 {
		fmt.Fprintf(w, "  (gone — footer names a document no longer on disk: %s)\n", strings.Join(gone, ", "))
	}
	if plans.truncated {
		fmt.Fprintf(w, "  (past the first %d issues carrying the plan footer — state above may be incomplete)\n",
			planDocsLimit)
	}
	if plans.linksIncomplete {
		fmt.Fprintf(w, "  (could not read every issue linking a doc by path — a draft above may be planned by hand)\n")
	}
}

// planDocFolds reports whether the text table counts d instead of giving it a
// row: anything under done/, or, with no checkout to move files in, any done
// doc. A doc moved to done/ while its epics still have open children keeps
// its row: the folder says done, but that work is still there to see.
func planDocFolds(d planDocStatus, checkout bool) bool {
	if d.openChildren > 0 {
		return false
	}
	if strings.HasPrefix(d.path, planDocsDoneDir+"/") {
		return true
	}
	return !checkout && d.state == planDone
}

func planContainersCell(d planDocStatus) string {
	if len(d.containers) == 0 {
		return "—"
	}
	return containerRefs(d.containers)
}

func planOpenChildrenCell(d planDocStatus) string {
	if len(d.containers) == 0 {
		return "—"
	}
	return strconv.Itoa(d.openChildren)
}

// --- JSON rendering ---

// statusDocPlans mirrors planDocsSnapshot: Docs is every doc, the done ones
// the text report folds into a count included, Gone the same footers-with-no-file the "gone" note
// lists, Truncated and LinksIncomplete the same warnings the notes print.
type statusDocPlans struct {
	Docs            []statusDocPlan `json:"docs"`
	Gone            []statusDocGone `json:"gone"`
	Truncated       bool            `json:"truncated"`
	LinksIncomplete bool            `json:"links_incomplete"`
}

// statusDocPlan is one document's line: State is planDocState's string form
// ("draft", "proposed", "active", "done"); Containers reuses
// statusDocContainer (status.go), the same shape the queue's own containers
// carry, so a caller reads a container issue's rollup the same way in both
// places.
type statusDocPlan struct {
	Path         string               `json:"path"`
	State        string               `json:"state"`
	Containers   []statusDocContainer `json:"containers"`
	OpenChildren int                  `json:"open_children"`
	// NameTaken is the text row's "name taken": done/ has this doc's file
	// name. State stays the derived one, from issues both docs share.
	NameTaken bool `json:"name_taken,omitempty"`
	// StaleReasons is a stale draft's reasons, the same ones its needs-you
	// ask joins with "; ".
	StaleReasons []string `json:"stale_reasons,omitempty"`
	// Drift is a draft's designDrift, stale or not.
	Drift *statusDocDrift `json:"drift,omitempty"`
	// Retire is a done doc's retireVerdict: next_shift, filed, or why no
	// shift retires it.
	Retire string `json:"retire,omitempty"`
	// RetireWaitsOn is the open PR changing that doc, which the retire waits
	// for; RetireLocalEdits is the same wait on edits in -dir.
	RetireWaitsOn    int  `json:"retire_waits_on,omitempty"`
	RetireLocalEdits bool `json:"retire_local_edits,omitempty"`
}

// statusDocDrift is designDrift: pointers as the doc spells them.
type statusDocDrift struct {
	Baseline string   `json:"baseline"`
	Moved    []string `json:"moved"`
	Gone     []string `json:"gone"`
	New      []string `json:"new"`
}

// statusDocGone is a footer naming a document with no matching file on disk,
// and the issue numbers whose footer names it — the full list, open or
// closed, unlike the text report's own line, which only names the open
// ones. Open is that count, so a caller can tell "nothing left to act on"
// without re-deriving it from Issues and a second call for each state.
type statusDocGone struct {
	Path   string `json:"path"`
	Issues []int  `json:"issues"`
	Open   int    `json:"open"`
}
