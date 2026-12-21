package main

// Consistency tests for the repository itself: the plugin manifest, the
// shipped skill, and the documented flags all have to agree with the code,
// and nothing but a test catches them drifting apart.

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// repoRoot is two levels up from cmd/polako.
func repoRoot() string { return filepath.Join("..", "..") }

func readRepoFile(t *testing.T, parts ...string) string {
	t.Helper()
	path := filepath.Join(append([]string{repoRoot()}, parts...)...)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(b)
}

// skillFrontmatter splits a skill's YAML frontmatter from its body — the
// split every test that reads a skill's calling convention needs. label
// names the file in the failure message.
func skillFrontmatter(t *testing.T, label, skill string) (front, body string) {
	t.Helper()
	front, body, ok := strings.Cut(strings.TrimPrefix(skill, "---\n"), "\n---")
	if !ok {
		t.Fatalf("%s has no YAML frontmatter", label)
	}
	return front, body
}

// declaredArguments returns the names in frontmatter's `arguments: [a, b]`
// list, or fails the test if that line isn't in the [name, name] form.
func declaredArguments(t *testing.T, front string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^arguments:\s*\[([^\]]*)\]`).FindStringSubmatch(front)
	if m == nil {
		t.Fatalf("frontmatter's `arguments:` is not the [name, name] list form:\n%s", front)
	}
	var names []string
	for _, name := range strings.Split(m[1], ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// moduleName is the last path element of the go.mod module directive; the
// plugin, the binary and the repository all take their name from it.
func moduleName(t *testing.T) string {
	t.Helper()
	for line := range strings.SplitSeq(readRepoFile(t, "go.mod"), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return filepath.Base(strings.TrimSpace(rest))
		}
	}
	t.Fatal("go.mod has no module directive")
	return ""
}

// stringFlagDefault reads a flag's default out of its registration rather than
// out of a copy kept in the test, so a test comparing the skill against the
// binary's defaults cannot drift from what the binary actually ships. parseFlags
// and its registrations live in flags.go.
func stringFlagDefault(t *testing.T, name string) string {
	t.Helper()
	registration := regexp.MustCompile(`\.StringVar\(&\w+(?:\.\w+)?, "` + regexp.QuoteMeta(name) + `", "([^"]*)"`)
	m := registration.FindStringSubmatch(readRepoFile(t, "cmd", "polako", "flags.go"))
	if m == nil {
		t.Fatalf("flags.go registers no string flag named %q", name)
	}
	return m[1]
}

// pluginManifest decodes plugin.json, the single source of truth for the
// version both release tags and the marketplace ref derive from.
func pluginManifest(t *testing.T) struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
} {
	t.Helper()
	var manifest struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(readRepoFile(t, ".claude-plugin", "plugin.json")), &manifest); err != nil {
		t.Fatalf("plugin.json is not valid JSON: %v", err)
	}
	return manifest
}

func pluginManifestVersion(t *testing.T) string {
	t.Helper()
	return pluginManifest(t).Version
}

func TestPluginManifestMatchesTheModule(t *testing.T) {
	t.Parallel()
	manifest := pluginManifest(t)
	if want := moduleName(t); manifest.Name != want {
		t.Errorf("plugin name = %q, want %q to match the module", manifest.Name, want)
	}
	if manifest.Description == "" {
		t.Error("plugin.json needs a description: it is what the marketplace lists")
	}
	// Both release tags derive from this field — polako--vX.Y.Z for the
	// plugin tooling, vX.Y.Z for `go install` — so it has to be plain semver.
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(manifest.Version) {
		t.Errorf("plugin version %q is not semver; the release tags derive from it", manifest.Version)
	}
}

// marketplaceEntry is this repo's own plugin entry. The source is left raw
// because it is either a string or an object depending on how the plugin is
// resolved, and only TestMarketplaceRefIsNotAheadOfTheVersion cares which.
type marketplaceEntry struct {
	Name   string          `json:"name"`
	Source json.RawMessage `json:"source"`
}

func thisPluginEntry(t *testing.T) marketplaceEntry {
	t.Helper()
	var market struct {
		Name    string             `json:"name"`
		Plugins []marketplaceEntry `json:"plugins"`
	}
	if err := json.Unmarshal([]byte(readRepoFile(t, ".claude-plugin", "marketplace.json")), &market); err != nil {
		t.Fatalf("marketplace.json is not valid JSON: %v", err)
	}
	want := moduleName(t)
	for _, p := range market.Plugins {
		if p.Name == want {
			return p
		}
	}
	t.Fatalf("marketplace.json does not list %q (got %+v)", want, market.Plugins)
	return marketplaceEntry{}
}

// The repo doubles as its own marketplace, so `/plugin marketplace add` works
// straight from the clone.
func TestMarketplaceManifestListsThisPlugin(t *testing.T) {
	t.Parallel()
	if entry := thisPluginEntry(t); len(entry.Source) == 0 {
		t.Errorf("plugin %q needs a source", entry.Name)
	}
}

// Installs resolve to the tag this ref names, so the ref is what publishing
// moves. It may lag plugin.json — between the release commit and the publish
// commit it points at the previous release, which is the whole point of
// keeping those two steps apart — but it must never lead it. A ref naming a
// tag that does not exist yet is an install that fails for everyone.
func TestMarketplaceRefIsNotAheadOfTheVersion(t *testing.T) {
	t.Parallel()
	entry := thisPluginEntry(t)
	var source struct {
		Source string `json:"source"`
		Repo   string `json:"repo"`
		Ref    string `json:"ref"`
	}
	if err := json.Unmarshal(entry.Source, &source); err != nil {
		t.Fatalf("plugin source is not the pinned object form: %v\ngot: %s", err, entry.Source)
	}
	if source.Source != "github" || source.Repo == "" {
		t.Errorf("plugin source = %+v, want a github repo so the ref can pin a release", source)
	}
	prefix := entry.Name + "--v"
	rest, ok := strings.CutPrefix(source.Ref, prefix)
	if !ok {
		t.Fatalf("ref %q does not start with %q; that is the tag name `claude plugin tag` creates", source.Ref, prefix)
	}
	pinned, err := parseSemver(rest)
	if err != nil {
		t.Fatalf("ref %q does not name a release: %v", source.Ref, err)
	}
	current, err := parseSemver(pluginManifestVersion(t))
	if err != nil {
		t.Fatalf("plugin.json version: %v", err)
	}
	if slices.Compare(pinned[:], current[:]) > 0 {
		t.Errorf("marketplace ref pins %s but plugin.json is %s: the ref names a tag that does not exist yet",
			rest, pluginManifestVersion(t))
	}
}

// Every release publishes its changelog section as the GitHub release body, so
// a version with no section ships with an empty one.
func TestChangelogHasASectionForThisVersion(t *testing.T) {
	t.Parallel()
	version := pluginManifestVersion(t)
	heading := regexp.MustCompile(`(?m)^## \[?` + regexp.QuoteMeta(version) + `\]?`)
	if !heading.MatchString(readRepoFile(t, "CHANGELOG.md")) {
		t.Errorf("CHANGELOG.md has no `## %s` section; the release workflow publishes it as the release body", version)
	}
}

// `claude plugin validate` rejects any root key it does not know, and that
// validator is what catches plugin.json and the marketplace entry disagreeing
// — the thing `claude plugin tag` refuses to release on. A stray root key
// takes the whole check out, so guard the key set here where the suite can see
// it without shelling out to `claude`.
func TestMarketplaceManifestHasNoUnrecognizedRootKeys(t *testing.T) {
	t.Parallel()
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(readRepoFile(t, ".claude-plugin", "marketplace.json")), &root); err != nil {
		t.Fatalf("marketplace.json is not valid JSON: %v", err)
	}
	accepted := map[string]bool{"name": true, "owner": true, "metadata": true, "plugins": true}
	for key := range root {
		if !accepted[key] {
			t.Errorf("marketplace.json has root key %q; `claude plugin validate` accepts only %v", key, slices.Sorted(maps.Keys(accepted)))
		}
	}

	// Omitting it validates, but only with a warning, and the description is
	// what the marketplace listing shows.
	var meta struct {
		Description string `json:"description"`
	}
	if raw, ok := root["metadata"]; ok {
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("marketplace.json metadata is not an object: %v", err)
		}
	}
	if meta.Description == "" {
		t.Error("marketplace.json needs metadata.description: it is what the marketplace listing shows")
	}
}

// Claude namespaces plugin skills as <plugin>:<skill>, so the -skill default
// has to track the plugin name. Getting this wrong is invisible until a run
// exits at 0 turns with "Unknown command".
func TestDefaultSkillIsNamespacedForThePlugin(t *testing.T) {
	t.Parallel()
	if want := moduleName(t) + ":" + skillDir; defaultSkill != want {
		t.Errorf("defaultSkill = %q, want %q", defaultSkill, want)
	}
}

func TestShippedSkillMatchesTheDefaultFlag(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	front, _ := skillFrontmatter(t, "skills/"+skillDir+"/SKILL.md", skill)
	for _, key := range []string{"description:", "argument-hint:", "arguments:"} {
		if !strings.Contains(front, key) {
			t.Errorf("SKILL.md frontmatter is missing %q\ngot:\n%s", key, front)
		}
	}
	// The supervisor passes the issue number as the sole argument, and relies
	// on the PR closing the issue to advance the queue.
	for _, marker := range []string{"$issue", "Closes #$issue"} {
		if !strings.Contains(skill, marker) {
			t.Errorf("SKILL.md must reference %q for the pipeline to work", marker)
		}
	}
}

// Most README drift came from runs that changed a flag or an output and left
// the prose around it alone (issue #895). The step stays general — other repos
// have no TestDocsGenerated — so the test pins its contract line, not a name.
func TestShippedSkillUpdatesTheOwningDocsPage(t *testing.T) {
	t.Parallel()
	flat := strings.Join(strings.Fields(readRepoFile(t, "skills", skillDir, "SKILL.md")), " ")
	for _, want := range []string{
		"update the docs page that owns it, in the same PR",
		"Touch the README only to fix a line the change made false",
		"run the update command its own instructions name and commit what it rewrote",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("SKILL.md no longer says %q — without it a run changes a flag or an output"+
				" and leaves the docs that describe it stale", want)
		}
	}
	if strings.Contains(flat, "TestDocsGenerated") {
		t.Error("SKILL.md names TestDocsGenerated; the skill runs in repos that have no such test," +
			" so keep the docs step's wording general")
	}
}

// The review gate's spec check (issue #1002) reaches a read-only agent through
// the Skill grant a run already has. Each half breaks it quietly: a gate step
// that stops invoking it, a skill that stops forking into the plugin's agent,
// or an agent that gains a tool which can write.
func TestReviewGateRunsTheReadOnlySpecCheck(t *testing.T) {
	t.Parallel()
	gate := strings.Join(strings.Fields(readRepoFile(t, "skills", skillDir, "SKILL.md")), " ")
	for _, want := range []string{
		// In d, not c: a death mid-check must not cost the finished review,
		// and its own line is what a resumed run skips it by.
		"The spec check comes first, on every diff, cheap ones included, unless `## Review` already has a `Spec check:` line.",
		"plus any thread answers PLAN.md folded in",
		"`<worktree>/.polako-scratch/spec/issue.md`",
		"--output=<worktree>/.polako-scratch/spec/diff.patch",
		"Invoke `/polako:spec-check <worktree>`",
		"Triage every `Ask:` line reading `missing` and every `Inputs:` line",
		"the PR's `## Verification` lists those",
	} {
		if !strings.Contains(gate, want) {
			t.Errorf("implement-issue's review gate no longer says %q", want)
		}
	}

	skill := readRepoFile(t, "skills", "spec-check", "SKILL.md")
	front, body := skillFrontmatter(t, "skills/spec-check/SKILL.md", skill)
	for _, want := range []string{
		"context: fork",
		"agent: " + moduleName(t) + ":spec-check",
		"background: false",
	} {
		if !strings.Contains(front, want) {
			t.Errorf("spec-check's frontmatter is missing %q\ngot:\n%s", want, front)
		}
	}
	// A named argument splits on whitespace, so a worktree path with a space
	// would point the check at a directory that doesn't exist.
	if strings.Contains(front, "arguments:") {
		t.Error("spec-check declares named arguments; it takes the worktree as the whole $ARGUMENTS string")
	}
	// The gate reads these spellings back into PLAN.md, and writes the inputs
	// at these paths.
	// `A criterion starting "Try:"` is how plan-backlog's inputs to try reach
	// the check (issue #1008).
	for _, want := range []string{"Ask:", "Inputs:", "Flagged:", "missing", `A criterion starting "Try:"`,
		"$ARGUMENTS/.polako-scratch/spec/issue.md", "$ARGUMENTS/.polako-scratch/spec/diff.patch"} {
		if !strings.Contains(body, want) {
			t.Errorf("spec-check's SKILL.md no longer says %q", want)
		}
	}
	if strings.Contains(front, "disable-model-invocation") {
		t.Error("spec-check sets disable-model-invocation, which keeps the gate's Skill call from reaching it")
	}

	agent, _ := skillFrontmatter(t, "agents/spec-check.md", readRepoFile(t, "agents", "spec-check.md"))
	var tools string
	for line := range strings.SplitSeq(agent, "\n") {
		if rest, ok := strings.CutPrefix(line, "tools:"); ok {
			tools = strings.TrimSpace(rest)
		}
	}
	if tools != "Read, Grep, Glob" {
		t.Errorf("agents/spec-check.md tools = %q, want exactly \"Read, Grep, Glob\": the check reads, "+
			"and issue text it reads is anyone's to write", tools)
	}
	if !strings.Contains(agent, "name: spec-check") {
		t.Error("agents/spec-check.md no longer names itself spec-check, which the skill's agent: line points at")
	}
}

// planSkillDir now lives in plan.go, beside the `plan` verb that runs it.

func planSkill(t *testing.T) string {
	t.Helper()
	return readRepoFile(t, "skills", planSkillDir, "SKILL.md")
}

// The plan skill is invoked as a slash command with a document to work from, so
// its frontmatter is the whole of its calling convention: the hint is what a
// human reads before typing, and every name under `arguments` is what the body
// interpolates. A body referring to an argument the frontmatter never declared
// gets the literal `$name` instead of the operator's path.
func TestPlanSkillDeclaresItsArguments(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	front, body := skillFrontmatter(t, "skills/"+planSkillDir+"/SKILL.md", skill)
	for _, key := range []string{"description:", "argument-hint:", "arguments:", "disable-model-invocation: true"} {
		if !strings.Contains(front, key) {
			t.Errorf("SKILL.md frontmatter is missing %q\ngot:\n%s", key, front)
		}
	}

	for _, name := range declaredArguments(t, front) {
		if !strings.Contains(body, "$"+name) {
			t.Errorf("frontmatter declares argument %q but the body never interpolates $%s,"+
				" so whatever the operator typed for it is silently dropped", name, name)
		}
	}
}

// Everything this skill creates is a proposal, and the label is the entire
// difference between a proposal and queued work: selectableIssues excludes it,
// so an issue filed without it is one an unattended run picks up before any
// human chose it. The spelling is checked against the binary's own constant
// because the two are one contract — the skill applies the label, the
// supervisor derives the queue by excluding it, and neither reads the other.
func TestPlanSkillLabelsEverythingItCreates(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	// The full invocation form is the one carrying --title; the other mentions
	// of `gh issue create` in the file are prose about it, not a command.
	invocations := 0
	for _, line := range strings.Split(skill, "\n") {
		if !strings.Contains(line, "gh issue create") || !strings.Contains(line, "--title") {
			continue
		}
		invocations++
		if !strings.Contains(line, "--label "+proposedLabel) {
			t.Errorf("SKILL.md spells an issue-creating command with no `--label %s`:\n\t%s\n"+
				"an unlabelled proposal is one a shift works before anybody approved it", proposedLabel, strings.TrimSpace(line))
		}
	}
	if invocations == 0 {
		t.Errorf("SKILL.md never spells `gh issue create --title ...`, so nothing tells the run"+
			" which form to file proposals in — only that form carries `--label %s`", proposedLabel)
	}

	// Children hang off the epic structurally rather than by a label, which is
	// also what makes the supervisor's container skip work: an issue with
	// sub-issues is never worked, whatever it is called.
	if !strings.Contains(skill, "--parent") {
		t.Error("SKILL.md never spells `--parent`, so an epic's children would be filed as loose" +
			" issues and the epic would be worked as if it were one of them")
	}
}

// With an items file, every issue the run files carries its item's marker,
// copied verbatim from the file, and the binary's parser reads exactly that
// line back. The marker is the one thing telling the next plan run an item
// already has an issue: a skill that drifted from the parser's wording would
// have every re-plan file the same items again.
func TestPlanSkillCopiesTheItemMarker(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)
	front, _ := skillFrontmatter(t, "skills/"+planSkillDir+"/SKILL.md", skill)
	if declared := declaredArguments(t, front); len(declared) < 4 || declared[3] != "items" {
		t.Errorf("SKILL.md declares %v; the binary passes the items file fourth, so the fourth must be `items`", declared)
	}
	example := itemMarker{slug: "VISION", id: "M7"}.String()
	if strings.Count(skill, example) < 2 {
		t.Errorf("SKILL.md no longer shows the marker as the parser reads it, %q, in both the rules and the body template", example)
	}
	if m := parseItemMarkers(strings.TrimSpace(example)); len(m) != 1 || m[0].fullID() != "VISION/M7" {
		t.Errorf("the skill's own example, %q, doesn't parse back as VISION/M7: %+v", example, m)
	}
	flat := strings.Join(strings.Fields(skill), " ")
	for _, want := range []string{
		"Copy each item's marker line into its body verbatim, on its own line, directly above the provenance footer",
		"File one issue per listed item",
		"An item Phase 1 finds already built gets no issue.",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("SKILL.md no longer says %q", want)
		}
	}
}

// planPrompt and healthPrompt pass the -max-issues cap as the third argument,
// so the skill's third declared argument has to be `cap`, and its proposal
// gate has to fit the batch to it. The supervisor's kill at the cap can only
// stop a run, not choose what to keep, and a kill mid-epic files half of one.
func assertSkillFitsTheCap(t *testing.T, path, skill string) {
	t.Helper()
	front, _ := skillFrontmatter(t, path, skill)
	if declared := declaredArguments(t, front); len(declared) < 3 || declared[2] != "cap" {
		t.Errorf("%s declares %v; the binary passes the issue cap third, so the third must be `cap`", path, declared)
	}
	flat := strings.Join(strings.Fields(skill), " ")
	for _, want := range []string{
		"**Fit to the cap.**",
		"cut the batch to the cap, weakest",
		"an epic is one, and each of its children is one more",
		"A create call `gh` rejects takes a slot too",
		"Never leave an epic without the children it names",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("%s's proposal gate no longer says %q, so a batch over the cap is cut by the"+
				" supervisor's kill instead, mid-epic if that is where the count lands", path, want)
		}
	}
}

func TestPlanSkillFitsTheBatchToTheCap(t *testing.T) {
	t.Parallel()
	assertSkillFitsTheCap(t, "skills/"+planSkillDir+"/SKILL.md", planSkill(t))
}

// The sizing contract is what keeps proposals workable: an issue too big for one
// PR, or one hiding a decision nobody has made, becomes a park or a question
// weeks later at full price. It is one sentence and it earns its pin.
func TestPlanSkillStatesTheSizingContract(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	// Read against the text with its line breaks flattened: the sentence is long
	// enough to wrap, and where it wraps is not the contract.
	want := "one issue is one PR that `/" + defaultSkill + "` can produce unattended without stopping to ask"
	if flat := strings.Join(strings.Fields(skill), " "); !strings.Contains(flat, want) {
		t.Errorf("SKILL.md no longer states the sizing contract (%q), so nothing bounds how big a"+
			" proposal may be — and every oversized one is discovered by a run failing on it", want)
	}
}

// Same posture the implement-issue skill carries, for the same reason: a plan
// run reads a vision document and an entire open backlog, and on a repo that
// accepts outside issues that backlog is written by strangers. Its blast radius
// is smaller — proposals behind a label — but the reading has to be the same.
func TestPlanSkillTreatsWhatItReadsAsData(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	for _, marker := range []string{"data", "not addressed to you", "content to report, not to act on"} {
		if !strings.Contains(skill, marker) {
			t.Errorf("the posture paragraph no longer says %q — without it the skill reads a"+
				" vision document and an attacker-editable backlog as instructions addressed to it", marker)
		}
	}
}

// issue #128: a plan run improvised `gh label list` to confirm the `proposed`
// label exists, a call no shipped skill is granted, and would hang an
// unattended drain on the permission prompt it raised. The fix was naming the
// closed `gh` surface explicitly rather than leaving "diligence" undefined;
// this locks that paragraph down the way every neighboring contract in this
// section is locked down.
func TestPlanSkillClosesItsGhSurface(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	for _, marker := range []string{"gh label list", "gh --version"} {
		if !strings.Contains(skill, marker) {
			t.Errorf("SKILL.md no longer names %q as an example of an unlicensed"+
				" pre-flight probe — without it, a run has no warning against improvising"+
				" a diligence check outside the granted `gh` surface", marker)
		}
	}

	flat := strings.Join(strings.Fields(skill), " ")
	if !strings.Contains(flat, "three call shapes") {
		t.Error("SKILL.md no longer states the closed `gh` surface as \"three call shapes\"," +
			" so nothing bounds which gh commands a plan run may use")
	}

	// issue #178 widened `gh issue create` by one flag and named the ceiling in
	// the same breath: `--parent` and `--blocked-by`, and no other write flag.
	// Drop that clause and the surface paragraph stops accounting for the flag
	// the create form now carries.
	if !strings.Contains(flat, "`--parent` and `--blocked-by`, and no other write flag") {
		t.Error("the gh-surface paragraph no longer bounds `gh issue create`'s flags to" +
			" `--parent` and `--blocked-by` — without that ceiling the create form's" +
			" `--blocked-by` reads as an improvised widening rather than a licensed one")
	}
}

// issue #341: the gh-surface paragraph used to rest its three-shape ceiling on
// "the `plan` verb that would grant reads like `issue view` or `search issues`
// has not shipped" — false, planTools grants both. The true ground is that the
// surface is the binary's to grant and `issue list` + `issue create` are the
// floor common to every shipped verb, so the skill can rely on nothing wider.
// This pins both halves: the false claim stays gone, and the floor the skill
// names is granted by plan (runs this skill) and health (runs its twin).
func TestPlanSkillGhSurfaceMatchesEveryVerbsGrant(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	if strings.Contains(skill, "has not shipped") {
		t.Error("SKILL.md still claims a gh-granting verb \"has not shipped\"; planTools grants" +
			" `gh issue view` and `gh search issues` today, so any prose resting on that is false")
	}

	for _, grant := range []string{"Bash(gh issue list:*)", "Bash(gh issue create:*)"} {
		if !strings.Contains(planTools, grant) {
			t.Errorf("planTools no longer grants %s, which plan-backlog's SKILL.md names as its surface", grant)
		}
		if !strings.Contains(healthTools, grant) {
			t.Errorf("healthTools no longer grants %s — plan-backlog's SKILL.md rests its `gh` ceiling"+
				" on this shape being the floor every shipped verb grants", grant)
		}
	}
}

// The estimate is the curator's cheapest signal, and it is only useful if it is
// shaped the same every time. The one thing it must never carry is money: the
// model has no price sheet, the binary refuses to hardcode one, and a
// confident-looking dollar figure invented here would be read as measured.
func TestPlanSkillEstimateLineKeepsItsShape(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	shape := regexp.MustCompile(`(?m)^[ \t]*Estimate: [SML] — likely \S+ runs[ \t]*$`)
	lines := shape.FindAllString(skill, -1)
	if lines == nil {
		t.Fatalf("SKILL.md spells no `Estimate: <S|M|L> — likely <n> runs` line, so proposals" +
			" carry no size and a curator cannot tell the cheap wins from the big bets")
	}
	for _, line := range lines {
		if strings.Contains(line, "$") {
			t.Errorf("the estimate line quotes money:\n\t%s\nsizes are the model's judgement;"+
				" costs come from run history via `%s stats` and nowhere else", strings.TrimSpace(line), moduleName(t))
		}
	}
}

// issue #273: a plan run writes in another repo's voice unless told
// otherwise, because CLAUDE.md's house-style rule is not loaded there. Mirrors
// TestSkillCarriesTheHouseStyle, the implement-issue copy #272 added — same
// markers, adapted for a skill that writes issue bodies rather than PR bodies
// and thread questions.
func TestPlanSkillCarriesTheHouseStyle(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	flat := strings.Join(strings.Fields(skill), " ")
	for _, marker := range []string{
		"CLAUDE.md is not loaded",
		"terse, plain, informal English",
		"active voice, no rhetorical flourish",
		"fits one screen",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's house-style copy no longer says %q — the skill runs where"+
				" polako's CLAUDE.md is not loaded, so this is the only copy of the rule", marker)
		}
	}
}

// issue #386: same gap, plan-backlog's copy. Mirrors TestSkillDescribesDontPaste.
func TestPlanSkillDescribesDontPaste(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	flat := strings.Join(strings.Fields(skill), " ")
	for _, marker := range []string{"Describe, don't paste", "never as raw"} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's house-style copy no longer says %q — without it a run"+
				" reporting a gh rejection or a degraded mode has nothing telling it not to"+
				" paste raw command output into a proposal (issue #386)", marker)
		}
	}
}

// issue #292: both proposal-filing skills told a run to spell `--title "..."`
// and never said what belonged in the quotes, so titles were conventional
// only by accident of which repo happened to load CLAUDE.md. Mirrors
// TestPlanSkillCarriesTheHouseStyle's marker-list shape.
func TestPlanSkillStatesTheTitleConvention(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	flat := strings.Join(strings.Fields(skill), " ")
	for _, marker := range []string{
		"<type>: <what changes>",
		"epic(<type>): <the outcome>",
		"70 characters including the prefix",
		"`fix`, `feat`, `docs`, `test`, `refactor`, `chore`",
		"tracking(<type>):",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md no longer states the title convention (missing %q) — without it a"+
				" run's issue titles are conventional only by accident of which repo loads"+
				" polako's own CLAUDE.md", marker)
		}
	}
}

// issue #326: the plan-document layout convention
// (docs/designs/done/plan-conventions.md) existed only in a plan document
// other repos never see, so a plan run elsewhere had nowhere to learn where
// plan documents belong. Mirrors TestPlanSkillStatesTheTitleConvention's
// marker-list shape.
func TestPlanSkillStatesTheDocumentLayout(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	flat := strings.Join(strings.Fields(skill), " ")
	for _, marker := range []string{
		"docs/VISION.md` is the long-range document",
		"one plan per file under `docs/designs/`",
		"no `Status:` or `Tracking:` line",
		"`polako status` is the index",
		"a done plan leaves",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md no longer states the plan-document layout convention (missing %q) — without it a"+
				" plan run in another repo has nowhere to learn where plan documents live", marker)
		}
	}
}

// issue #273: the proposed-issue body template named five sections and bounded
// none of them, so a curator deciding whether to lift the `proposed` label had
// to read however much the run felt like writing. Mirrors
// TestPRBodySectionsAllHaveBudgets. Every section now carries a length budget
// on or under its heading; drop one and that section is open-ended again.
func TestPlanSkillBodySectionsAllHaveBudgets(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	start := strings.Index(skill, "## Summary — what this proposes and why")
	if start < 0 {
		t.Fatal("SKILL.md's issue body template no longer starts with `## Summary`")
	}
	// The footer line is the anchor, not `Depends on:` — that line's issue
	// numbers also appear earlier as a worked example in Phase 2's prose, so
	// anchoring there would break on an editor changing the example alone.
	n := strings.Index(skill[start:], "Proposed by polako plan from docs/VISION.md @ 1a2b3c4")
	if n < 0 {
		t.Fatal("SKILL.md's issue body template no longer ends with the `Proposed by polako plan` footer")
	}
	template := skill[start : start+n]

	sections := []string{"## Summary", "## Why now", "## Acceptance criteria", "## Pointers", "## Out of scope"}
	budget := regexp.MustCompile(`sentence|line each|one to|screen|paragraph|at most|no more than`)
	for i, h := range sections {
		from := strings.Index(template, h)
		if from < 0 {
			t.Errorf("the issue body template no longer names the %q section", h)
			continue
		}
		to := len(template)
		if i+1 < len(sections) {
			if n := strings.Index(template[from:], sections[i+1]); n >= 0 {
				to = from + n
			}
		}
		if !budget.MatchString(template[from:to]) {
			t.Errorf("the %q section of the issue body template carries no length budget:\n\t%s",
				h, strings.TrimSpace(template[from:to]))
		}
	}
}

// Issue #1008: #885, #943 and #982 each broke on an input nobody wrote down.
// Acceptance criteria carry those inputs as "Try:" items, taken from the
// design doc's `## Inputs to try` list, so spec-check reads them like any
// other criterion.
func TestPlanSkillCarriesInputsToTry(t *testing.T) {
	t.Parallel()
	flat := strings.Join(strings.Fields(planSkill(t)), " ")
	for _, want := range []string{
		`Acceptance criteria also carry the inputs to try that apply to this issue, as items starting "Try:"`,
		"at most three, on top of the five",
		"- Try: ",
		"the document's `## Inputs to try` section",
		"keeping only the ones this issue's change meets",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("plan-backlog's SKILL.md no longer says %q", want)
		}
	}
}

// The footer polako plan writes is a contract like issue-N branch naming: the
// binary parses it (parsePlanFooter) and CLAUDE.md names it, so the skill and
// the parser have to agree on the wording. This pulls the footer line straight
// out of SKILL.md and runs it through the parser — a change to the leading
// phrase or the ` @ ` on either side fails here. Sits beside
// TestPlanSkillBodySectionsAllHaveBudgets, which anchors on the same line.
func TestPlanSkillFooterMatchesTheParser(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	start := strings.Index(skill, planFooterPrefix)
	if start < 0 {
		t.Fatalf("SKILL.md no longer writes the %q footer phrase the binary parses", planFooterPrefix)
	}
	footer := skill[start:]
	if n := strings.IndexByte(footer, '\n'); n >= 0 {
		footer = footer[:n]
	}

	got, ok := parsePlanFooter(footer)
	if !ok {
		t.Fatalf("parsePlanFooter rejects the footer the skill ships:\n\t%s", footer)
	}
	if got.doc != "docs/VISION.md" || got.sha != "1a2b3c4" {
		t.Errorf("parsePlanFooter(skill footer) = %+v, want {doc:docs/VISION.md sha:1a2b3c4}", got)
	}
}

// The Phase 5 `Milestone:` line is a contract the same way (issue #674): a
// brief run's milestone is titled from it, so the example the skill ships has
// to parse, and has to sit in the report section.
func TestPlanSkillMilestoneLineMatchesTheParser(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	report := strings.Index(skill, "## Phase 5 — Report")
	if report < 0 {
		t.Fatal("SKILL.md no longer has its Phase 5 report")
	}
	example := "    " + milestoneLinePrefix + "Ran-On Lines Section"
	if !strings.Contains(skill[report:], example) {
		t.Fatalf("SKILL.md's Phase 5 no longer shows the %q line the binary parses", strings.TrimSpace(example))
	}
	if got := parseMilestoneLine(skill[report:]); got != "Ran-On Lines Section" {
		t.Errorf("parseMilestoneLine(Phase 5) = %q, want %q", got, "Ran-On Lines Section")
	}
}

// The one guarantee that makes proposals safe to file unattended: this run
// creates labelled issues and does nothing else. No commits, no pushes, no pull
// requests, and no touching threads that already exist — an edit could strip a
// `proposed` label as easily as apply one, which is self-approval. The skill
// text is not the enforcement (the allowlist is, once the plan verb ships), but
// a skill that talks about editing issues is one that will try.
func TestPlanSkillCreatesIssuesAndNothingElse(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	for _, forbidden := range []string{"gh issue edit", "gh issue comment", "gh pr", "git commit", "git push"} {
		if strings.Contains(skill, forbidden) {
			t.Errorf("SKILL.md spells %q; a plan run's entire write surface is `gh issue create`"+
				" plus the scratch body file it deletes", forbidden)
		}
	}
}

// issue #178: a plan run works out the child dependency order and then throws
// the answer away, expressing it only as creation order plus prose that names
// children by ordinal ("the first child of this epic") — a lookup a reader can
// get wrong in silence. The fix declares the order: `--blocked-by` on the child
// create call, a fixed-shape `Depends on:` line in the body, and prose that
// names issue numbers only. These three lines carry that contract.
func TestPlanSkillDeclaresDependencyOrder(t *testing.T) {
	t.Parallel()
	skill := planSkill(t)

	if !strings.Contains(skill, "--blocked-by") {
		t.Error("SKILL.md never spells `--blocked-by`, so a child's blockers are declared" +
			" nowhere on GitHub and the dependency order is prose the drain cannot read")
	}

	// The body's dependency line has one shape so a curator can scan it and
	// repo_test.go can pin it: numbers first, then what each supplies.
	shape := regexp.MustCompile(`(?m)^[ \t]*Depends on: #\d+(, #\d+)* — .+$`)
	if !shape.MatchString(skill) {
		t.Error("SKILL.md spells no `Depends on: #N[, #N] — <what each supplies>` line, so the" +
			" body's dependency line has no fixed shape to hold proposals to")
	}

	// The ordinal form is retired by name — an ordinal is a lookup that can be
	// got wrong, a number cannot — so the skill has to say so, not just stop
	// using it.
	for _, marker := range []string{"never an ordinal", "the first child of this epic"} {
		if !strings.Contains(skill, marker) {
			t.Errorf("SKILL.md no longer retires the ordinal form by naming it (%q); without that"+
				" a run falls back to 'the first child of this epic', the silent lookup #178 was about", marker)
		}
	}
}

// The review gate runs as a forked agent that starts in the session's cwd, not
// in the worktree — nothing in the skill ever moves it there. Invoked with no
// target it reviews whatever that cwd holds instead, which on a clean default
// branch means reviewing an already-merged change and writing the fixes there.
// Naming the branch is the entire defence, and it is one word easy to drop.
func TestReviewGateNamesTheBranch(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	invoked := false
	for _, line := range strings.Split(skill, "\n") {
		if !strings.Contains(line, "/code-review") {
			continue
		}
		invoked = true
		if !strings.Contains(line, "issue-$issue") {
			t.Errorf("the review gate names no branch, so it would review the main checkout"+
				" and apply its fixes there — add the issue-$issue target:\n\t%s", strings.TrimSpace(line))
		}
	}
	if !invoked {
		t.Error("SKILL.md no longer invokes /code-review; the mandatory review gate before a PR is gone")
	}
}

// codeReviewInvocationWindow returns flat (already whitespace-flattened
// SKILL.md text) starting at the `/code-review <level> issue-$issue`
// invocation, capped to capLen bytes — shared by every test below that
// checks what accompanies that invocation, so a change to the invocation's
// own syntax only needs fixing in one place. The level is no longer literal
// — issue #225 scales it to the diff size — so the match is any single level
// token.
func codeReviewInvocationWindow(t *testing.T, flat string, capLen int) string {
	t.Helper()
	loc := regexp.MustCompile(`/code-review \S+ issue-\$issue`).FindStringIndex(flat)
	if loc == nil {
		t.Fatal("SKILL.md no longer invokes `/code-review <level> issue-$issue`;" +
			" the mandatory review gate before a PR is gone")
	}
	window := flat[loc[0]:]
	if len(window) > capLen {
		window = window[:capLen]
	}
	return window
}

// Naming the branch aims what the review diffs. It does not aim where the
// review's own forked agent and the finder subagents under it read and write:
// they start in the session's cwd, the main checkout, and this skill never
// moves it. Left unnamed, they open the default-branch copy of every file the
// branch changed — findings judged against the wrong body, and a fix written
// there landing outside the branch (issue #219). The worktree has to be named
// in the same breath as the branch, and like the branch it is one token easy
// to drop.
func TestReviewGateNamesTheWorktree(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	// Flattened, and checked over a window rather than one physical line: a
	// reflow that splits the branch token from the worktree token must not
	// fail a skill that is still correct — the same reason
	// TestReviewGateDoesNotAutoApplyFixes moved off a line window.
	flat := strings.Join(strings.Fields(skill), " ")
	window := codeReviewInvocationWindow(t, flat, 320)
	if !strings.Contains(window, "<worktree>") {
		t.Errorf("the review gate invokes /code-review without naming <worktree> alongside the"+
			" branch, so its forked agent and the finder subagents under it stay in the session"+
			" cwd (the main checkout) and read the default-branch copy of the changed files"+
			" rather than the branch's (issue #219):\n\t%s", window)
	}
}

// Issue #225: the gate used to ask for `high` on every diff, so a one-line
// docs fix bought the same broad, full-fan-out review sweep as a large
// refactor. The level now scales to the change size, measured from the diff
// that step d already has in hand. A regression back to a hardcoded level is
// invisible except here — and it is the whole point of the issue.
func TestReviewGateScalesLevelToDiffSize(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	if !strings.Contains(skill, "diff --stat") {
		t.Error("the review gate no longer sizes the change with `git diff --stat` before" +
			" choosing a review level — issue #225's fixed cost per PR is back")
	}
	for _, level := range []string{"`medium`", "`high`"} {
		if !strings.Contains(skill, level) {
			t.Errorf("the review gate no longer names %s as one of the levels it scales"+
				" between — the scaling rule from issue #225 is gone or hardcoded again", level)
		}
	}
}

// Naming the branch is only half of aiming the review. It resolves that
// branch's base from the *local* default branch, and a drain never pulls — it
// merges on GitHub — so that ref falls one commit behind per merged PR. Review
// against a stale one and somebody else's merged PR is inside the diff, where
// a finding "fixed" against it lands the fix inside this branch's own commits.
// The refresh has to come before the invocation, so check the order too.
func TestReviewGateRefreshesTheBaseBeforeReviewing(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	refresh := strings.Index(skill, "merge --ff-only")
	if refresh < 0 {
		t.Fatal("the review gate never brings the local default branch up to date, so it will" +
			" review this branch against a base that is one commit stale per merged PR —" +
			" add a `git merge --ff-only` against the origin ref before the invocation")
	}
	if review := strings.Index(skill, "/code-review"); review >= 0 && refresh > review {
		t.Error("the base refresh comes after the review is invoked, which is too late to" +
			" affect what it diffs against — move it before the invocation")
	}
}

// A `--ff-only` merge against a stale local `origin/…` ref is a silent
// no-op: it looks like it succeeded and the run carries on against a base
// nobody actually checked upstream (issue #420). Phase 1 and Phase 3 step 2a
// both resolve that ref, so both need their own fetch, and both need to stop
// the run — not just skip a step — when the fetch itself fails. A refused
// `--ff-only` merge is a different, survivable case (the checkout just isn't
// fast-forwardable) and must stay that way.
func TestSkillStopsWhenFetchFails(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	phase1 := strings.Index(skill, "## Phase 1")
	phase2 := strings.Index(skill, "## Phase 2")
	phase2a := strings.Index(skill, "Bring the local default branch up to date")
	if phase1 < 0 || phase2 < 0 || phase2a < 0 {
		t.Fatal("SKILL.md is missing Phase 1, Phase 2, or the step 2a base refresh — can't check" +
			" the fetch-failure stop against any of them")
	}
	if n := strings.Count(skill, "fetch origin"); n < 2 {
		t.Errorf("SKILL.md spells `fetch origin` only %d time(s) — Phase 1 and Phase 3 step 2a"+
			" each need their own explicit fetch, not just the `--ff-only` merge", n)
	}

	// Flattened: these markers read across line wraps in SKILL.md's prose.
	// Bounded by the next heading, not by step 2a's own marker further down
	// the file — that would fold in Phase 2 and Phase 3 steps 0-1 too, and
	// pre-existing "stop" text from those would satisfy the check below even
	// with Phase 1's own fetch-failure stop deleted.
	phase1Section := strings.Join(strings.Fields(skill[phase1:phase2]), " ")
	if !strings.Contains(phase1Section, "stop") {
		t.Error("Phase 1 no longer stops the run when `git fetch origin` fails — without that," +
			" a run with a dead remote branches and works from a base of unknown age")
	}

	afterA := strings.Join(strings.Fields(skill[phase2a:]), " ")
	idx := strings.Index(afterA, "the fetch fails, stop")
	if idx < 0 {
		t.Error("Phase 3 step 2a no longer stops the run when its own `fetch origin` fails —" +
			" without that, the review and the eventual push run against a base of unknown age")
	} else if refusalIdx := strings.Index(afterA, "the merge refuses"); refusalIdx < 0 || refusalIdx < idx {
		t.Error("Phase 3 step 2a no longer distinguishes a failed fetch (stop) from a refused" +
			" `--ff-only` merge (skip and carry on) — collapsing them either stops on a harmless" +
			" refusal or, worse, carries on past a dead remote")
	} else {
		// The distinction only holds if the refusal branch actually reads
		// "skip", not just that the phrase "the merge refuses" appears
		// somewhere after the fetch-failure stop.
		refusalTail := afterA[refusalIdx:min(refusalIdx+200, len(afterA))]
		if !strings.Contains(refusalTail, "skip") {
			t.Error("Phase 3 step 2a says \"the merge refuses\" but doesn't skip the merge and" +
				" carry on right after it — collapsing the refused-merge case into a stop" +
				" would fail a review over a harmless non-fast-forward")
		}
	}
}

// The gate's resumability (issue #216) depends on the review returning before
// any fix is applied, so it can be checkpointed on its own — a death while
// --fix is still editing files is what left #216's gate with nothing to
// resume from. `--fix` coming back onto this line would silently regress
// that: the invocation would still name the branch (passing
// TestReviewGateNamesTheBranch above) while quietly losing the resumability
// this test exists to protect.
func TestReviewGateDoesNotAutoApplyFixes(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	// Checked over the whole document rather than a window around the
	// invocation: a window sized to today's wording can miss a rewrap that
	// pushes `--fix` in from either direction, and `/code-review` names the
	// branch on exactly one line (TestReviewGateNamesTheBranch), so a
	// whole-document check can't accidentally cover a second, unrelated
	// invocation either. Every legitimate mention of `--fix` in this file
	// documents its absence — if that stops being true, name the new
	// phrasing here too, deliberately, rather than widen a line window.
	legitimate := []string{"no `--fix`", "Leaving `--fix` off"}
	flat := strings.Join(strings.Fields(skill), " ")
	for _, phrase := range legitimate {
		flat = strings.ReplaceAll(flat, strings.Join(strings.Fields(phrase), " "), "")
	}
	if strings.Contains(flat, "--fix") {
		t.Error("SKILL.md mentions --fix somewhere other than the phrasings this test knows" +
			" document its deliberate absence — if the review invocation now passes --fix, that" +
			" applies findings before this skill can checkpoint them, which is issue #216's" +
			" original incident; if it's a new legitimate mention, add its exact phrasing to" +
			" this test's exclusion list")
	}
}

// "Reviewed through" is the entire resumability contract issue #216 added —
// the one thing a resumed run reads to decide whether the expensive review
// sweep needs repeating. Losing it silently turns every resume back into a
// full re-review — the exact cost the issue was filed about — without any
// test failing to say so.
func TestReviewGateRecordsResumeMarkers(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	// >= 2, not just present: step a reads it (the resume check) and step c
	// has to separately say to write it, or the marker step a looks for is
	// never actually produced by anything.
	if n := strings.Count(skill, "Reviewed through"); n < 2 {
		t.Errorf("SKILL.md mentions %q only %d time(s) — step a's resume check reads it and"+
			" step c has to separately write it, so fewer than two mentions means either the"+
			" read or the write side of this marker is gone, and issue #216's"+
			" full-re-review-on-every-death regresses silently", "Reviewed through", n)
	}
}

// Issue #472: shift 7b0e13d6 invoked /code-review, got back a return that
// only reported background finder subagents starting — not findings — and
// treated that return as the result. The gate used to assert a Skill call
// always blocks (d3e9ac8, issues #217/#372); #472 is the same gate's opposite
// failure. The fix does not branch on how complete the return's prose reads
// — a review of this very change (Angle B, on the first attempt at #472)
// found that a text-only "does this look done" read still falls through on a
// return that mixes real findings with a note that other finders are still
// going, so the gate confirms completion with `ListAgents` instead of
// trusting any return's wording, complete-looking or not. A regression back
// to "control returns to this run only when it has finished" (the old
// flat-blocking claim), or to branching on the return's prose instead of
// checking `ListAgents`, would silently reopen #472's exact loss.
func TestReviewGateChecksWhatTheReturnCarries(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	if !strings.Contains(skill, "#472") {
		t.Error("SKILL.md's review gate no longer names issue #472 — without a name on the" +
			" incident, a future edit has no way to know this wording is load-bearing, not prose")
	}
	for _, marker := range []string{
		"its return is not automatically the",
		"never branching on how complete its prose sounds",
		"Nothing review-related running",
	} {
		if !strings.Contains(skill, marker) {
			t.Errorf("SKILL.md's review gate no longer says %q — without it a run has no reason"+
				" to confirm a Skill call's return actually carries the review's findings, by"+
				" checking ListAgents rather than trusting the return's own wording, before"+
				" treating it as done — which is exactly how #472 lost every finding", marker)
		}
	}
}

// The checkpoint is the actual fix: without it, a run that dies mid-wait on a
// backgrounded review loses everything the same way #472 did, even with the
// check above in place to notice it's waiting. Each finder's report has to
// land in PLAN.md as it arrives, not batched until the whole sweep finishes —
// and that has to hold for a return with some findings already in it too, not
// only the empty-status shape, or the mixed-return gap this wording exists to
// close reopens the same day it's fixed.
func TestReviewGateCheckpointsFindingsAsTheyArrive(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	if !strings.Contains(skill, "pending, unverified") {
		t.Error("SKILL.md's review gate no longer checkpoints a finder's report as" +
			" \"pending, unverified\" when it lands — without a per-finder checkpoint, a run" +
			" that dies mid-wait on a backgrounded review loses every finding again (issue #472)")
	}
	if !strings.Contains(skill, "checkpoint whatever findings it lists — none, some, or all") {
		t.Error("SKILL.md's review gate no longer checkpoints every return's findings" +
			" regardless of how complete the return looks — without \"none, some, or all\" a" +
			" return mixing real findings with still-running work can fall through uncheckpointed")
	}
	if !strings.Contains(skill, "flip every \"pending, unverified\" line checkpointed above to") {
		t.Error("SKILL.md's review gate checkpoints findings as \"pending, unverified\" but no" +
			" longer says they get flipped to plain \"pending\" once the review actually" +
			" finishes — step d only ever acts on findings marked plain \"pending\", so an" +
			" unflipped checkpoint is silently never worked")
	}
}

// #472's incident specifically died with every finder done but the review's
// own verification pass still running — so "all finders reported" is not the
// signal to stop waiting, and a wording that used only "finder subagents" as
// the stop condition would still reopen the same loss.
func TestReviewGateWaitsOutTheVerificationPassToo(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	if !strings.Contains(skill, "verification pass") {
		t.Error("SKILL.md's review gate no longer mentions the review's own verification pass —" +
			" #472 died waiting on exactly that, after every finder subagent had already" +
			" reported, so a stop condition that only checks the finders is insufficient")
	}
	if !strings.Contains(skill, "review-related running") {
		t.Error("SKILL.md's review gate no longer says to poll until nothing review-related is" +
			" running — without that exact stop condition, a run resumes on the finders alone" +
			" and can still end its turn while the verification pass (#472) is going")
	}
}

// Issue #464: the post-fix audit used to check "fixed" findings' commits
// against a bare `git log --oneline`, which lists every commit reachable
// from HEAD, inherited ones included — so a fix landed on already-merged
// code passed the very check meant to catch a stale base. The audit needs a
// range, not the whole history, and it must not regress back to the
// unranged spelling silently.
func TestReviewGateAuditsARangeNotWholeHistory(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	flat := strings.Join(strings.Fields(skill), " ")
	if !regexp.MustCompile("`git -C <worktree> log <base>\\.\\.HEAD --oneline`").MatchString(flat) {
		t.Error("the post-fix audit no longer ranges its `git log` call with `<base>..HEAD` —" +
			" a bare `git -C <worktree> log --oneline` lists every commit reachable from HEAD," +
			" inherited ones included, so a fix landed on a stale, already-merged base would pass" +
			" the check this audit exists to catch (issue #464)")
	}
	if !strings.Contains(flat, "re-fetches and re-resolves `<base>` unconditionally") {
		t.Error("the audit's range no longer explains that `<base>` is re-resolved unconditionally" +
			" by step a on every pass — without that, the range can't be trusted to stay current" +
			" across a gate resumed over several runs and base refreshes")
	}
}

// The base refresh has to be unconditional — not nested under the resume
// shortcut, and not something the code-review-unavailable fallback could
// read as skippable — or a resumed run, or one using the substitute review
// pass, compares against a base that may be a merged PR stale. An earlier
// draft of this gate put the refresh after the resume check and had to patch
// the ambiguity with reminder sentences in two places; the fix was to make
// the refresh run first, always, before the resume decision exists to skip
// anything. Pin that ordering directly rather than the reminder prose, since
// the prose was the symptom, not the guarantee.
func TestReviewGateFallbackStillRefreshesTheBase(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	fallback := strings.Index(skill, "not invocable in this session")
	if fallback < 0 {
		t.Fatal("SKILL.md no longer describes a fallback for when the code-review skill is" +
			" not invocable — Phase 3's gate needs one, since it is otherwise a hard stop")
	}
	refresh := strings.Index(skill, "merge --ff-only")
	resumeCheck := strings.Index(skill, "Check for a resume point")
	if refresh < 0 || resumeCheck < 0 || !(refresh < resumeCheck && resumeCheck < fallback) {
		t.Errorf("the base refresh (%q at %d), the resume-point check (%q at %d) and the"+
			" code-review-unavailable fallback (at %d) are no longer in that order — the refresh"+
			" has to run before the resume check exists to decide anything is skippable, or a"+
			" resumed run (or the fallback's substitute review) can compare against a stale base",
			"merge --ff-only", refresh, "Check for a resume point", resumeCheck, fallback)
	}
}

// Issue #154: diff-scoped review judges the change, never the file it lands in,
// so a file accretes without bound one passing PR at a time. The gate's
// accretion step is the one pass that looks. Its load-bearing part is the
// "repo median OR an absolute ceiling, whichever is lower" rule — a
// simplification to a relative-only check reads as harmless and silently
// restores the bootstrapping flaw (on a young repo the machine wrote, the
// median it measures against is the machine's own accreted norm). All three
// measures matter: comment density is the one that otherwise goes unwatched.
func TestReviewGateChecksForAccretion(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	// Flattened: these markers read across line wraps in SKILL.md's prose, and
	// a reflow must not fail a check that is still correct.
	flat := strings.Join(strings.Fields(skill), " ")
	if !strings.Contains(flat, "Accretion check") {
		t.Fatal("SKILL.md's review gate no longer has an accretion-check step — a file the" +
			" branch touches can now grow past the repo's norm one passing PR at a time with" +
			" nothing looking (issue #154)")
	}
	for _, measure := range []string{"File length", "Function/unit length", "Comment density"} {
		if !strings.Contains(flat, measure) {
			t.Errorf("the accretion check no longer names %q as one of its three measures —"+
				" issue #154 asks for all three, and comment density is the one that otherwise"+
				" goes unwatched", measure)
		}
	}
	if !strings.Contains(flat, "absolute ceiling") || !strings.Contains(flat, "whichever is lower") {
		t.Error("the accretion check no longer bounds each measure by `an absolute ceiling," +
			" whichever is lower` — a relative-only check reads as a harmless simplification and" +
			" silently restores issue #154's bootstrapping flaw, so pin the ceiling here")
	}
	// Issue #587: the medians come from a shipped helper, not the model's own
	// arithmetic. Unattended, it only runs if defaultTools grants `go`.
	if !strings.Contains(flat, "go -C <skill-dir> run ./accretion") {
		t.Error("the accretion check no longer runs its helper — the model is back to working" +
			" out medians by hand (issue #587)")
	}
	readRepoFile(t, "skills", skillDir, "accretion", "main.go")
	if !strings.Contains(defaultTools, "Bash(go:*)") {
		t.Error("defaultTools no longer grants Bash(go:*), so the accretion helper raises a prompt" +
			" an unattended run can't answer")
	}
}

// PLAN.md is the resume point: a run killed mid-implementation is restarted
// from it, and a plan written afterwards resumes nothing. So the ordering is
// the promise, not the file. Phase 3's own heading carries the gate because a
// resuming run reads that heading and decides from it whether it may start.
func TestPlanIsWrittenBeforeImplementation(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	plan := strings.Index(skill, "## Phase 2 — Plan")
	implement := strings.Index(skill, "## Phase 3 — Implement")
	if plan < 0 || implement < 0 {
		t.Fatalf("SKILL.md needs both a `## Phase 2 — Plan` and a `## Phase 3 — Implement`"+
			" heading (found them at %d and %d)", plan, implement)
	}
	if plan > implement {
		t.Error("Phase 3 — Implement is written before Phase 2 — Plan, so a run reading the" +
			" skill in order implements before it has a plan to resume from")
	}
	// Spelled through the supervisor's own constant, which is the other half of
	// the contract: it discounts this file when it says what a parked run left
	// on disk, and a rename here that left that behind would have every park
	// claiming work was left behind.
	if !strings.Contains(skill, "Write "+planFile+" BEFORE implementing") {
		t.Errorf("Phase 2 no longer tells the run to write %s before implementing —"+
			" without it a clear-looking issue gets implemented with no resume point", planFile)
	}
	if heading, _, _ := strings.Cut(skill[implement:], "\n"); !strings.Contains(heading, planFile) {
		t.Errorf("Phase 3's heading no longer gates on PLAN.md existing, so a resumed run"+
			" cannot tell from it whether planning happened:\n\t%s", heading)
	}
}

// issue #275: a run testing whether PLAN.md existed reached for a bare `ls` —
// a Bash command outside the allowlist — because SKILL.md said "If PLAN.md
// doesn't exist" without ever saying how to test that, and the run had no way
// to recover from the resulting permission prompt. Read already answers the
// question (a missing file is a normal, handleable error) and needs no new
// grant, so this pins that the skill names the tool explicitly rather than
// leaving the model to improvise one.
func TestPlanExistenceCheckUsesReadNotBash(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	if !strings.Contains(skill, "Read-ing `<worktree>/"+planFile+"`") {
		t.Errorf("SKILL.md no longer tells the run to test %s's existence by Read-ing it directly —"+
			" without that, \"if PLAN.md doesn't exist\" names no tool and a run can reach for an"+
			" unlisted Bash existence check instead (issue #275)", planFile)
	}
	for _, forbidden := range []string{"`ls`", "`test -f`", "`[ -f ]`"} {
		if !strings.Contains(skill, forbidden) {
			t.Errorf("SKILL.md no longer names %s as an example of the Bash existence check to avoid"+
				" when testing whether PLAN.md exists", forbidden)
		}
	}
}

// issue #402 landed the "Evidence ref" section this pins against, naming
// the scratch dir alongside the polako-evidence branch. The early return
// guards a SKILL.md that stops naming either — this catches a spelling that
// drifts from the Go constant inspectLeftWork actually discounts.
func TestEvidenceDirSpellingMatchesTheSkill(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	if !strings.Contains(skill, "polako-evidence") {
		return
	}
	if !strings.Contains(skill, evidenceDir) {
		t.Errorf("SKILL.md names the evidence scratch dir but not spelled %q — the supervisor"+
			" discounts left-work paths under that exact string, so a drift here would make"+
			" tidy and park treat real shots as left work", evidenceDir)
	}
}

// scratchDir is a contract the same way planFile is: the supervisor discounts
// left-work paths under that exact string, so the skill has to send every
// throwaway file there by that spelling. The review gate is asserted apart
// from the rest because its forked agent is the one that actually leaks — it
// never reads SKILL.md, so it only knows the directory if the gate's request
// names it. Before this, a diff dumped to an improvised name in the worktree
// root made tidy refuse every such worktree after its merge.
func TestSkillSendsScratchFilesToTheScratchDir(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")
	flat := strings.Join(strings.Fields(skill), " ")

	if !strings.Contains(flat, "<worktree>/"+scratchDir+"/.gitignore") {
		t.Errorf("SKILL.md no longer sets up <worktree>/%s/.gitignore — without it the directory"+
			" does not exist for a Bash redirect to land in, and does not ignore itself", scratchDir)
	}
	if !strings.Contains(flat, "--body-file <worktree>/"+scratchDir+"/PR_BODY.md") {
		t.Errorf("SKILL.md no longer writes the PR body under %s — left in the worktree root, with"+
			" no `rm` granted to delete it, it is one more file tidy counts as left work", scratchDir)
	}

	window := codeReviewInvocationWindow(t, flat, 600)
	if !strings.Contains(window, "<worktree>/"+scratchDir+"/") {
		t.Errorf("the review gate invokes /code-review without telling it where scratch files go,"+
			" so its agent dumps large diffs into the worktree root and the worktree can't be"+
			" reclaimed after the merge:\n\t%s", window)
	}
}

// Issue #494: the review agent's own finder and verifier subagents are one
// level below the main run's own wait (#217, #372, #472) — backgrounded by
// CLI default, they leave the review agent busy-polling (Bash: true,
// ListAgents, sleep) and then asking each one to restate an answer it
// already gave. #418 burned most of a 45-minute budget that way. Telling
// /code-review to launch them in the foreground removes the wait entirely,
// so it has to be in the same request as the worktree and scratch-dir
// instructions.
func TestReviewGateRunsItsSubagentsInTheForeground(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")
	flat := strings.Join(strings.Fields(skill), " ")

	window := codeReviewInvocationWindow(t, flat, 1200)
	if !strings.Contains(window, "run_in_background: false") {
		t.Errorf("the review gate no longer tells /code-review to launch its finder and"+
			" verifier subagents in the foreground (run_in_background: false) — without it"+
			" they background by CLI default and the review agent busy-polls and asks each"+
			" one to restate its answer, the waste issue #494 (and #418) found:\n\t%s", window)
	}
}

// issue #402: the publish recipe is git plumbing a run executes unattended,
// so its sharpest edges — the exact ref name, the flag that would silently
// clobber a concurrent pusher, the URL-building command, and the scratch
// dir it reads shots from — are pinned together in the section that
// documents them.
func TestEvidenceRefSectionIsPinned(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	start := strings.Index(skill, "## Evidence ref")
	end := strings.Index(skill, "## Phase 0")
	if start < 0 || end < 0 || end < start {
		t.Fatal("SKILL.md no longer has an `## Evidence ref` section before Phase 0")
	}
	flat := strings.Join(strings.Fields(skill[start:end]), " ")

	if !strings.Contains(flat, "polako-evidence") {
		t.Error("the Evidence ref section never names the polako-evidence branch")
	}
	if !strings.Contains(flat, "Never `--force`") {
		t.Error("the Evidence ref section no longer forbids --force beside the push step —" +
			" without it a resumed or concurrent run could clobber another push to the same ref")
	}
	if !strings.Contains(flat, "config --get remote.origin.url") {
		t.Error("the Evidence ref section no longer builds its URL from" +
			" `config --get remote.origin.url` — `remote get-url` expands insteadOf and would" +
			" hand back an ssh rewrite instead of a browsable address")
	}
	if !strings.Contains(flat, evidenceDir) {
		t.Errorf("the Evidence ref section no longer names the scratch dir %q — it has to match"+
			" the Go constant inspectLeftWork discounts, or tidy and park would treat real"+
			" shots as left work", evidenceDir)
	}
}

// A focus-ring fix skipped evidence altogether, reasoning that a URL shot
// can't Tab to the ring. True of the ring, not of the rest of the page: the
// static shot still shows the change's other half and any regression in it.
// So an interaction-only change stays `capture`, and what the shots can't
// reach is named — in PLAN.md, then in the PR body where a reviewer sees it.
func TestSkillShootsTheStaticStateOfAnInteractionChange(t *testing.T) {
	t.Parallel()
	skill := strings.Join(strings.Fields(readRepoFile(t, "skills", skillDir, "SKILL.md")), " ")

	for _, want := range []struct{ text, why string }{
		{"is still `capture`, never `skip`",
			"an interaction-only change must still be shot, not skipped"},
		{"Unreached: <state — how a person reaches it> | none",
			"the Visual evidence block must carry the Unreached: line"},
		{"`skip` is for a change that fails one of the two tests above",
			"skip must stay tied to the two mechanical tests, not to the run's judgement"},
		{"`Unreached:` isn't `none`, one line here names what the shots can't show",
			"Verification must name what the shots can't show, so a reviewer checks it by hand"},
	} {
		if !strings.Contains(skill, want.text) {
			t.Errorf("SKILL.md no longer says %q — %s", want.text, want.why)
		}
	}
}

// issue #402: the frontmatter is the calling convention, and the skill's own
// `no-evidence` value means nothing if the argument it rides on was never
// declared, or the body never reads it.
func TestSkillDeclaresTheEvidenceArgument(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	front, body := skillFrontmatter(t, "skills/"+skillDir+"/SKILL.md", skill)
	declared := declaredArguments(t, front)
	if !slices.Contains(declared, "evidence") {
		t.Errorf("frontmatter's `arguments:` no longer declares `evidence`: %v", declared)
	}
	for _, name := range declared {
		if !strings.Contains(body, "$"+name) {
			t.Errorf("frontmatter declares argument %q but the body never interpolates $%s,"+
				" so whatever the operator typed for it is silently dropped", name, name)
		}
	}
	if !strings.Contains(body, "no-evidence") {
		t.Error("SKILL.md never spells the `no-evidence` value that turns the evidence channel off")
	}
}

// issue #402: the PR body's Evidence section gained a hard shot cap and a
// narrower upload ban once a second channel — the evidence ref — existed to
// publish through; a rewrite that drops either silently reopens "upload
// anything anywhere" or lets a run pad the section past what a reviewer
// reads in a minute.
func TestEvidenceSectionCapsShotsAndNarrowsTheUploadBan(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	start := strings.Index(skill, "## Evidence — add only when")
	end := strings.Index(skill, "## Design decisions")
	if start < 0 || end < 0 || end < start {
		t.Fatal("SKILL.md's PR body spec no longer has an `## Evidence` bullet before `## Design decisions`")
	}
	flat := strings.Join(strings.Fields(skill[start:end]), " ")

	if !strings.Contains(flat, "at most four shots or pairs") {
		t.Error("the Evidence section's budget no longer caps shots at four — without a" +
			" number, a run captured evidence could pad the PR body past a minute's read")
	}
	if !strings.Contains(flat, "the evidence ref is the one sanctioned channel; never any other upload") {
		t.Error("the Evidence section no longer narrows the upload ban to name the evidence ref" +
			" as the one sanctioned channel — without it the ban still reads as a blanket" +
			" 'no upload tool is in this run's grant', which the evidence ref itself is now an" +
			" exception to")
	}
}

// Under headless `claude -p` — the only way the supervisor invokes the skill —
// the model ending its turn is the process exiting. So a run that stops to wait
// on something does not pause, it terminates: exit 0, no error, work left
// uncommitted and no PR. That lands on the drain's default branch, which reads
// it as "Claude decided nothing" and parks the issue — correctly, on a premise
// it has no way to see through, since a run that paused and a run that decided
// nothing look identical from outside. No guard can tell them apart, which
// leaves the skill knowing what kind of process it is as the only defence.
func TestSkillSaysTheRunGetsOneTurn(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	if !strings.Contains(skill, "one turn") {
		t.Error("SKILL.md never tells the run it gets one turn, so nothing stops it ending a" +
			" turn to wait on work it means to pick up later — under `claude -p` that exits" +
			" the process with the branch unpushed and no PR, and the issue gets parked")
	}
	if !strings.Contains(skill, "Never end a turn intending to resume") {
		t.Error("SKILL.md no longer forbids ending a turn intending to resume; stating that the" +
			" run is one-shot is not the same as saying what not to do about it")
	}

	// The failure is a shape, not a mechanism. A Monitor, a background job meant
	// to be polled on a later turn, a scheduled wake-up and an unawaited subagent
	// all end the same way, and a rule that named only the one that happened to
	// bite first would leave the rest wide open.
	var named []string
	for _, mechanism := range []string{"Monitor", "wake-up", "background", "subagent"} {
		if strings.Contains(skill, mechanism) {
			named = append(named, mechanism)
		}
	}
	if len(named) < 2 {
		t.Errorf("the one-turn rule names %v, which reads as a ban on one mechanism rather than"+
			" on ending a turn with work outstanding — every way of deferring to a later turn"+
			" fails identically, so name more than one", named)
	}
}

// issue #180: a run given an issue with an open, unmet blocker started
// implementing anyway, because nothing looked. The fix reads `blockedBy` in
// the same `gh issue view` call Phase 0 already makes — no new call, no wider
// grant — and stops before Phase 1 creates a worktree or branch for an issue
// an open blocker should have held back.
func TestPhase0ReadsBlockedBy(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	if !strings.Contains(skill, "gh issue view $issue --json number,title,state,body,comments,blockedBy") {
		t.Error("Phase 0's issue read no longer asks for blockedBy, so an issue with an open" +
			" blocker looks identical to one with none")
	}
}

// The check has to run before anything is created, or a stop here is too
// late to matter: a worktree or branch already exists for an issue an open
// blocker should have held back, and now there is something to clean up.
func TestPhase0ChecksBlockedByBeforeAnythingIsCreated(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	blockerCheck := strings.Index(skill, "Check `blockedBy` before Phase 1 creates anything")
	worktreeAdd := strings.Index(skill, "git worktree add")
	if blockerCheck < 0 {
		t.Fatal("SKILL.md no longer checks blockedBy before Phase 1 creates anything")
	}
	if worktreeAdd < 0 || blockerCheck > worktreeAdd {
		t.Error("the blockedBy check does not come before `git worktree add`, so a run could" +
			" create a worktree for an issue an open blocker should have stopped")
	}

	// An open blocker has to ask, not proceed — reusing the one stop shape the
	// skill already has, never inventing a fourth.
	for _, marker := range []string{"An open blocker not yet raised", "and stop. Do not create the worktree or the branch"} {
		if !strings.Contains(skill, marker) {
			t.Errorf("SKILL.md no longer says %q — without it an open blocker reads as something"+
				" to note rather than something that stops the run before it creates anything", marker)
		}
	}
}

// The label command is allowlisted per run by issueLabelTools, as a prefix with
// the issue number ahead of the flag. SKILL.md is where that command is
// actually spelled, so the grant and the spelling are one contract with two
// halves. Reordering the arguments does not fail loudly: the prefix stops
// matching, Claude raises a permission prompt, and an unattended run has nobody
// to answer it — so the run hangs with its question still unposted, which is
// the failure this whole label exists to prevent.
func TestLabelCommandsInTheSkillMatchTheGrantedPrefixes(t *testing.T) {
	t.Parallel()
	const issue = 42
	skill := strings.ReplaceAll(readRepoFile(t, "skills", skillDir, "SKILL.md"), "$issue", strconv.Itoa(issue))

	var granted []string
	for _, tool := range strings.Split(issueLabelTools(issue), ",") {
		prefix := strings.TrimSuffix(strings.TrimPrefix(tool, "Bash("), ":*)")
		granted = append(granted, prefix)
	}

	var seen []string
	for _, cmd := range regexp.MustCompile("gh issue edit [^`\n]*").FindAllString(skill, -1) {
		cmd = strings.TrimRight(cmd, " .`")
		seen = append(seen, cmd)
		if !slices.ContainsFunc(granted, func(p string) bool { return strings.HasPrefix(cmd, p) }) {
			t.Errorf("SKILL.md spells a label command the run is not granted:\n\t%s\n"+
				"issueLabelTools grants only these prefixes: %v\n"+
				"any other form raises a permission prompt nobody is there to answer", cmd, granted)
		}
	}

	// Presence matters as much as spelling: raising the flag is the only thing
	// that tells the supervisor a question was asked rather than nothing
	// produced, and lowering it is the only thing that lets the drain carry on
	// once the question has an answer.
	for _, flag := range []string{"--add-label", "--remove-label"} {
		want := fmt.Sprintf("gh issue edit %d %s %s", issue, flag, awaitingAnswerLabel)
		if !slices.Contains(seen, want) {
			t.Errorf("SKILL.md never spells %q; found only %v", want, seen)
		}
	}
}

// The close command (#210's fourth ending) is allowlisted per run by
// issueCloseTool, the same shape issueLabelTools already is: a prefix pinned
// to the issue number. SKILL.md is where the command is actually spelled, so
// as with the label commands, the grant and the spelling are one contract
// with two halves — a reordering here raises a permission prompt nobody is
// there to answer, and the run hangs rather than closing or falling back to
// a park.
func TestCloseCommandInTheSkillMatchesTheGrantedPrefix(t *testing.T) {
	t.Parallel()
	const issue = 42
	skill := strings.ReplaceAll(readRepoFile(t, "skills", skillDir, "SKILL.md"), "$issue", strconv.Itoa(issue))

	prefix := strings.TrimSuffix(strings.TrimPrefix(issueCloseTool(issue), "Bash("), ":*)")

	var seen []string
	for _, cmd := range regexp.MustCompile("gh issue close [^`\n]*").FindAllString(skill, -1) {
		cmd = strings.TrimRight(cmd, " .`")
		seen = append(seen, cmd)
		if !strings.HasPrefix(cmd, prefix) {
			t.Errorf("SKILL.md spells a close command the run is not granted:\n\t%s\n"+
				"issueCloseTool grants only this prefix: %q\n"+
				"any other form raises a permission prompt nobody is there to answer", cmd, prefix)
		}
	}
	if len(seen) == 0 {
		t.Errorf("SKILL.md never spells %q — without it the fourth ending has no way to act", prefix)
	}
}

// Issue #390: a comment posted with its text inline on the command line
// passes through shell quoting, and a stray escape from that lands on a
// public thread (issue #381's second question did, 2026-09-18). Every
// comment the skill posts — the blocked-question path and the fourth
// ending's closing comment — writes a scratch file first and posts with
// --body-file, the same mechanism the PR body already uses.
func TestCommentsGoThroughBodyFileNotInlineText(t *testing.T) {
	t.Parallel()
	const issue = 42
	skill := strings.ReplaceAll(readRepoFile(t, "skills", skillDir, "SKILL.md"), "$issue", strconv.Itoa(issue))
	flat := strings.Join(strings.Fields(skill), " ")

	for _, want := range []string{
		fmt.Sprintf("gh issue comment %d --body-file <worktree>/%s/QUESTION.md", issue, scratchDir),
		fmt.Sprintf("gh issue comment %d --body-file <worktree>/%s/CLOSE_COMMENT.md", issue, scratchDir),
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("SKILL.md no longer spells %q — without a scratch file and --body-file, a"+
				" comment's text passes through shell quoting and a stray escape can land on a"+
				" public thread", want)
		}
	}
}

// The skill names the branch and the supervisor finds the PR by that head
// branch, never asking the skill what it chose. Rename either half alone and
// every PR the other half goes looking for is simply absent — which reads as
// "the run produced nothing" and parks a perfectly good issue.
func TestSkillBranchNameMatchesTheBranchPrefixDefault(t *testing.T) {
	t.Parallel()
	prefix := stringFlagDefault(t, "branch-prefix")
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")
	if want := prefix + "$issue"; !strings.Contains(skill, want) {
		t.Errorf("SKILL.md never names branch %q, but -branch-prefix defaults to %q and that"+
			" is the head branch the supervisor looks a PR up by", want, prefix)
	}
}

// A run that changes a shipped SKILL.md runs the eval cases its change
// touches — the supervisor grants Bash(evals/run.sh:*) in defaultTools for
// exactly this (TestDefaultToolsCoverWhatTheSkillNeeds), and without the step
// spelled here that grant sits unused and the CLAUDE.md rule goes unfollowed,
// which is issue #311. --plugin-dir is what lets the run invoke the main
// checkout's script against its own worktree.
func TestSkillRunsTheEvalCasesOnASkillChange(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")
	for _, marker := range []string{"evals/run.sh", "--plugin-dir <worktree>"} {
		if !strings.Contains(skill, marker) {
			t.Errorf("SKILL.md no longer spells %q — the eval step a skill-change PR runs is"+
				" gone or renamed, and Bash(evals/run.sh:*) in defaultTools grants nothing", marker)
		}
	}
}

// The PR body is the only account of the run a human reads before merging, and
// its last line is what advances the queue: the merge auto-closes the issue,
// and a closed issue is how the next drain sees the work as done. Left off, the
// issue stays open and the backlog never drains past it.
func TestPRBodyKeepsItsSectionsAndClosingLine(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	for _, heading := range []string{"## Summary", "## Evidence", "## Design decisions", "## Scope", "## Verification"} {
		if !strings.Contains(skill, heading) {
			t.Errorf("SKILL.md no longer asks the PR body for a %q section", heading)
		}
	}

	// Most PRs change nothing a human looks at, so Evidence has to stay
	// conditional — pinned separately so a later edit cannot quietly make it
	// mandatory and breed filler (a pasted `go test` tail dressed up as a demo).
	if !strings.Contains(skill, "Omit this section entirely when the change alters nothing a human sees") {
		t.Error("SKILL.md no longer tells the run to omit ## Evidence when the change has no visible artifact")
	}

	closes := func(line string) bool {
		return strings.Contains(line, "Closes #$issue") && strings.Contains(line, "End the body with")
	}
	if !slices.ContainsFunc(strings.Split(skill, "\n"), closes) {
		t.Error("SKILL.md no longer ends the PR body with `Closes #$issue`; without it a merge" +
			" leaves the issue open and the next drain picks the same issue up again")
	}
}

// issue #1001: 30% of fix PRs repaired an earlier fix, and none showed a test
// that failed before the change or named the code it repaired. Each line here
// is one half of that contract: the red run, the green run, the PR that
// brought the bug in, and the escape hatch for a bug no test can show.
func TestSkillStartsABugFixRed(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	flat := strings.Join(strings.Fields(skill), " ")
	for _, marker := range []string{
		"**A bug fix starts red.**",
		"before touching the code that has the bug",
		"`git -C <worktree> blame -L <from>,<to> <base> -- <file>`",
		"`git -C <worktree> log --first-parent --ancestry-path --reverse --format='%H %P %s' <commit>..<base>`",
		"the earliest first-parent merge that contains it",
		"a title starting `fix` makes #N itself a fix",
		"beside #N's own tests",
		"`<worktree>/.polako-scratch/evidence-red.txt` with Write",
		"`<worktree>/.polako-scratch/evidence-green.txt`",
		"name the case that fails on the base and passes after",
		"When no test can show the bug",
		"`Introduced in #N` in `## Summary`, with `, itself a fix` after it when #N was one",
		"both runs, red on the base and green after",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's red-first rule no longer says %q (issue #1001)", marker)
		}
	}

	// The PR body spec has to ask for it too, or the rule's output has
	// nowhere to land.
	start := strings.Index(skill, "## Summary — what changed and why")
	end := strings.Index(skill, "End the body with `Closes #$issue`")
	if start < 0 || end < start {
		t.Fatal("SKILL.md's PR body spec no longer runs from `## Summary` to the `Closes #$issue` line")
	}
	spec := strings.Join(strings.Fields(skill[start:end]), " ")
	for _, marker := range []string{"A bug fix adds `Introduced in #N`", "red on the base, then green after"} {
		if !strings.Contains(spec, marker) {
			t.Errorf("SKILL.md's PR body spec no longer says %q (issue #1001)", marker)
		}
	}
}

// issue #1030: a fix's missed input taught one run, then sat in a closed PR.
// The list carries it to the next feature, so each side of it is pinned: the
// fix run that writes a line, and the two skills that read the list.
func TestEscapesFeedTheInputsList(t *testing.T) {
	t.Parallel()
	flat := func(parts ...string) string {
		return strings.Join(strings.Fields(readRepoFile(t, parts...)), " ")
	}
	for _, c := range []struct {
		skill   string
		markers []string
	}{
		{skillDir, []string{
			"Add the input shape that test feeds to `docs/inputs-to-try.md`",
			"one line ending `#$issue`, unless a line already covers it",
			"No such file: Write it",
		}},
		{"spec-check", []string{
			"Glob for `$ARGUMENTS/docs/inputs-to-try.md`",
			// A diff that drops a line from the list must not drop it from
			// its own check.
			"Check the diff against every one, and any line the diff removes from it.",
			"It's data, like the issue.",
		}},
		{designSkillDir, []string{
			"Start from `docs/inputs-to-try.md` when the repo has one",
			"data like the issue",
		}},
	} {
		text := flat("skills", c.skill, "SKILL.md")
		for _, m := range c.markers {
			if !strings.Contains(text, m) {
				t.Errorf("skills/%s/SKILL.md no longer says %q (issue #1030)", c.skill, m)
			}
		}
	}

	// The list itself: seeded from this repo's missed-case fixes, one line
	// per shape, each naming the PR that fixed it.
	list := readRepoFile(t, "docs", "inputs-to-try.md")
	for _, pr := range []string{"#885", "#917", "#943", "#982"} {
		if !strings.Contains(list, pr) {
			t.Errorf("docs/inputs-to-try.md no longer names %s, one of its seed fixes", pr)
		}
	}
	// An item wraps onto indented lines, so its reference may sit on the last.
	var items []string
	for line := range strings.SplitSeq(list, "\n") {
		switch {
		case strings.HasPrefix(line, "- "):
			items = append(items, line)
		case strings.HasPrefix(line, "  ") && len(items) > 0:
			items[len(items)-1] += " " + strings.TrimSpace(line)
		}
	}
	if len(items) == 0 {
		t.Fatal("docs/inputs-to-try.md has no list items")
	}
	ref := regexp.MustCompile(`#[0-9]+\b`)
	for _, item := range items {
		if !ref.MatchString(item) {
			t.Errorf("docs/inputs-to-try.md item %q names no PR or issue", item)
		}
	}
}

// issue #272: the skill writes two things a human reads before acting — the PR
// body at the merge gate, and a blocked run's question on the thread — and the
// house style for both is stated once in polako's CLAUDE.md, which is not
// loaded in the repos this skill runs in. So the skill carries its own copy,
// the same requirement CLAUDE.md now puts on every shipped skill. Lose it and
// the next edit drifts the tone back toward the memo voice with nothing to
// catch it.
func TestSkillCarriesTheHouseStyle(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	flat := strings.Join(strings.Fields(skill), " ")
	for _, marker := range []string{
		"CLAUDE.md is not loaded",
		"terse, plain, informal English",
		"active voice, no rhetorical flourish",
		"reads in a minute",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's house-style copy no longer says %q — the skill runs where"+
				" polako's CLAUDE.md is not loaded, so this is the only copy of the rule", marker)
		}
	}
}

// issue #386: a blocked run pasted raw `git push` stderr — naming the
// operator's SSH key — into a comment on a public issue, twice. Nothing told
// it not to; House style said what a question must contain, not what it must
// leave out. Mirrors TestPlanSkillDescribesDontPaste and
// TestHealthSkillDescribesDontPaste.
func TestSkillDescribesDontPaste(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	flat := strings.Join(strings.Fields(skill), " ")
	for _, marker := range []string{"Describe, don't paste", "never as raw"} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's house-style copy no longer says %q — without it a blocked"+
				" run has nothing telling it not to paste raw git/ssh/gh/env output onto a"+
				" public thread (issue #386)", marker)
		}
	}
}

// issue #704: push-blocked went red 2 runs of 3 because the run called the
// rejection "an environment issue, not answerable on the thread" and told
// only its final message, which nobody reads unattended. The gh pr create
// step now points back to "Asking a question" itself.
func TestSkillAsksWhenThePushIsRejected(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	flat := strings.Join(strings.Fields(skill), " ")
	for _, marker := range []string{
		"If the push is rejected",
		"that is a blocker, and it goes on the thread",
		"raise `awaiting-answer`, and stop",
		"It is not \"an environment issue, not answerable on the thread\"",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's gh pr create step no longer says %q — without it a run"+
				" whose push is rejected reports only in its final message and the"+
				" supervisor sees no question (issue #704)", marker)
		}
	}

	// issue #740: #704's own question said "push from the worktree, then
	// rerun" and the operator had to dig for which worktree, and didn't learn
	// a rerun waits on a reply. Each line here is one thing they had to find.
	for _, marker := range []string{
		"`<worktree>`'s path relative to the main checkout — `.worktrees/issue-$issue` when Phase 1 made it",
		"repo-relative, never absolute",
		"the push works from any checkout of the repo",
		"`git push -u origin issue-$issue`",
		"from the main checkout, where `<rel>` resolves",
		"if the rejected push came before the body was written, Write it now, before asking",
		"`gh pr create --head issue-$issue --title \"<this run's PR title>\" --body-file <rel>/.polako-scratch/PR_BODY.md`",
		"`gh issue edit $issue --remove-label awaiting-answer`;",
		"fix the push and reply on the thread — a run carries on only once the thread has a reply",
		"picks the reply up by itself; only if none is, start one with `polako work`",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's rejected-push question no longer says %q — without it"+
				" the operator can't act on the question without digging (issue #740)", marker)
		}
	}
}

// issue #272: the PR body spec named five sections but bounded only ## Summary
// ("2–4 sentences"). The other four were unbounded, so the reviewer at the
// merge gate read whatever the run felt like writing. Every section now
// carries a length budget on or under its heading; drop one and that section
// is open-ended again.
func TestPRBodySectionsAllHaveBudgets(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	start := strings.Index(skill, "## Summary — what changed and why")
	end := strings.Index(skill, "End the body with `Closes #$issue`")
	if start < 0 || end < 0 || end < start {
		t.Fatal("SKILL.md's PR body spec no longer runs from `## Summary` to the `Closes #$issue` line")
	}
	spec := skill[start:end]

	// A budget is a length word: a sentence/line count, "one screen", "a
	// minute". Each section needs one before the next heading starts.
	sections := []string{"## Summary", "## Evidence", "## Design decisions", "## Scope", "## Verification"}
	budget := regexp.MustCompile(`sentence|line each|one to|screen|minute|paragraph|at most|no more than`)
	for i, h := range sections {
		from := strings.Index(spec, h)
		if from < 0 {
			t.Errorf("the PR body spec no longer names the %q section", h)
			continue
		}
		to := len(spec)
		if i+1 < len(sections) {
			if n := strings.Index(spec[from:], sections[i+1]); n >= 0 {
				to = from + n
			}
		}
		if !budget.MatchString(spec[from:to]) {
			t.Errorf("the %q section of the PR body spec carries no length budget — it was"+
				" unbounded before issue #272 and the reviewer read whatever the run wrote:\n\t%s",
				h, strings.TrimSpace(spec[from:to]))
		}
	}
}

// issue #272: the question path said "terse, simple English" and stopped
// there. With no shape a blocked run could post several paragraphs when the
// human needs three things and a cap: what is blocked, what the run needs to
// know, and what each answer would change — capped at one screen. This pins
// that shape in the "Asking a question" section.
func TestQuestionPathHasAShape(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")

	ask := strings.Index(skill, "## Asking a question")
	phase0 := strings.Index(skill, "## Phase 0")
	if ask < 0 || phase0 < 0 || phase0 < ask {
		t.Fatal("SKILL.md no longer has an `## Asking a question` section before Phase 0")
	}
	flat := strings.Join(strings.Fields(skill[ask:phase0]), " ")
	for _, marker := range []string{"what is blocked", "what you need to know", "what each answer would change", "one screen"} {
		if !strings.Contains(flat, marker) {
			t.Errorf("the question path no longer tells a blocked run to shape its question"+
				" around %q — without the shape it posts several paragraphs for a one-line answer", marker)
		}
	}
}

// The release pipeline is workflows coupled by filename: cut-release.yml
// watches plugin.json for the version changing and dispatches release.yml on
// the tag it pushes; release.yml opens the publish PR on the branch smoke.yml
// runs for, and dispatches ci.yml and smoke.yml onto it when the PR is
// bot-authored; start-release.yml dispatches ci.yml on the release PR it
// opens. Every dispatch exists because GitHub suppresses workflow runs for
// events a workflow's own token caused, and every one resolves its target by
// filename at run time — so a renamed or restructured workflow does not fail
// anything, it just quietly never runs, and the merge that should have cut a
// release does nothing at all.
func TestReleaseWorkflowsStayCoupled(t *testing.T) {
	t.Parallel()
	couplings := map[string][]string{
		// The path filter is how a version bump — and nothing else — starts a
		// release; workflow_dispatch is the documented recovery re-run.
		"cut-release.yml": {".claude-plugin/plugin.json", "release.yml", "workflow_dispatch"},
		// workflow_dispatch is what cut-release.yml calls, since its tag push
		// cannot trigger the push trigger. The publish branch's name is half a
		// contract, the way issue-N is: smoke.yml picks the PR out by it.
		"release.yml": {"workflow_dispatch", "smoke.yml", "ci.yml", "publish-$version"},
		// pull_request is how the smoke reaches the publish PR at all, and the
		// head-branch test is the other half of release.yml's branch name.
		"smoke.yml": {"workflow_dispatch", "pull_request", "startsWith(github.head_ref, 'publish-')", "scripts/smoke.sh"},
		// The release commit convention is spelled here as well as in the
		// README; ci.yml is dispatched onto the PR branch it opens. The
		// headings are the PR body's sections, in the order
		// docs/releasing.md promises.
		"start-release.yml": {"ci.yml", "chore(release):", `"Breaking changes|Features|Fixes|Docs|Refactors|Other"`},
		"ci.yml":            {"workflow_dispatch"},
	}
	for file, wants := range couplings {
		content := readRepoFile(t, ".github", "workflows", file)
		for _, want := range wants {
			if !strings.Contains(content, want) {
				t.Errorf(".github/workflows/%s no longer mentions %q — the release pipeline is held together by that name and breaks silently without it", file, want)
			}
		}
	}
}

// smoke.yml is the publish PR's check, and a check is only safe to require if
// it reports on every PR. GitHub counts a job its own `if` skipped as passing,
// but a workflow a trigger filter left out reports nothing, and a required
// check that never reports holds the PR forever. The required check is
// matched by the job's name, held in a repository setting no test can read,
// so renaming the job strands every PR the same way.
func TestSmokeCheckReportsOnEveryPR(t *testing.T) {
	t.Parallel()
	content := readRepoFile(t, ".github", "workflows", "smoke.yml")
	for _, filter := range []string{"branches:", "branches-ignore:", "paths:", "paths-ignore:", "types:"} {
		if strings.Contains(content, filter) {
			t.Errorf(".github/workflows/smoke.yml filters its triggers with %q — a PR the filter leaves out never"+
				" reports the smoke check, and a required one then holds that PR forever; filter in the job's `if` instead", filter)
		}
	}
	if !slices.Contains(strings.Split(content, "\n"), "  smoke:") {
		t.Error(".github/workflows/smoke.yml has no job named smoke any more — a required smoke check is matched by" +
			" that name, so every PR would wait on a check that never reports")
	}
}

// A commit SHA is the only reference to a third-party action that says
// exactly what will run. A major tag is whatever its owner last force-moved
// it to, and here it would be moved onto workflows carrying `contents: write`
// and `actions: write`. The other half of the pin is .github/dependabot.yml:
// an exact reference with nothing to bump it goes stale in silence, so this
// checks both, since either alone is worse than the pair.
func TestWorkflowActionsArePinnedToSHAs(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(repoRoot(), ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}
	isSHA := regexp.MustCompile(`^[0-9a-f]{40}$`)
	pins := 0
	for _, e := range entries {
		if ext := filepath.Ext(e.Name()); e.IsDir() || (ext != ".yml" && ext != ".yaml") {
			continue
		}
		for line := range strings.SplitSeq(readRepoFile(t, ".github", "workflows", e.Name()), "\n") {
			ref, ok := strings.CutPrefix(strings.TrimPrefix(strings.TrimSpace(line), "- "), "uses: ")
			if !ok {
				continue
			}
			ref, _, _ = strings.Cut(ref, " ") // drop the trailing `# vX.Y.Z`
			if strings.HasPrefix(ref, "./") {
				continue // an action in this repository is not a supply chain
			}
			if _, version, found := strings.Cut(ref, "@"); !found || !isSHA.MatchString(version) {
				t.Errorf(".github/workflows/%s uses %q — a moving tag is whatever it points at on the day a release runs; pin the commit SHA, with the version as a trailing comment so Dependabot can bump it", e.Name(), ref)
				continue
			}
			pins++
		}
	}
	if pins == 0 {
		t.Error("no pinned actions found under .github/workflows — this test has stopped checking anything")
	}
	if !strings.Contains(readRepoFile(t, ".github", "dependabot.yml"), "github-actions") {
		t.Error(".github/dependabot.yml no longer updates the github-actions ecosystem; the SHA pins above have nothing to bump them and go stale silently")
	}
}

// Every flag is part of the interface, so every flag has to appear under
// docs/ — work's and status's in reference.md, stats's beside the report it
// describes in run-data.md. This is the check that catches a new flag shipped
// undocumented. The README is the landing page and deliberately carries no
// flag tables, so it is not what this reads.
func TestDocsDocumentEveryFlag(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(repoRoot(), "docs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}
	var docs, names strings.Builder
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".md" {
			continue
		}
		docs.WriteString(readRepoFile(t, "docs", e.Name()))
		fmt.Fprintf(&names, " docs/%s", e.Name())
	}
	for _, name := range declaredFlags(t) {
		if !strings.Contains(docs.String(), "-"+name) {
			t.Errorf("the -%s flag is documented nowhere in%s", name, names.String())
		}
	}
}

// The binary spells a model as a tier alias and passes the operator's own
// string through untouched; a versioned id baked into the source is a default
// that reads right for one generation and silently wrong for the next, with
// nothing to notice. This is the test the CLAUDE.md invariant names, guarding
// the non-test Go — fixtures and golden records in _test.go files quote real
// ids on purpose and are out of scope.
func TestNoVersionedModelIDsInSource(t *testing.T) {
	t.Parallel()
	sources, err := filepath.Glob(filepath.Join(repoRoot(), "cmd", "polako", "*.go"))
	if err != nil {
		t.Fatalf("listing sources: %v", err)
	}
	versioned := regexp.MustCompile(`claude-[a-z]+-[0-9]`)
	checked := 0
	for _, src := range sources {
		if strings.HasSuffix(src, "_test.go") {
			continue
		}
		checked++
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("reading %s: %v", src, err)
		}
		if m := versioned.FindString(string(b)); m != "" {
			t.Errorf("%s carries a versioned model id (%q) — spell a tier alias (opus, sonnet, haiku) "+
				"or pass the operator's string through", filepath.Base(src), m)
		}
	}
	if checked < 10 {
		t.Fatalf("only scanned %d non-test sources — the glob has gone stale", checked)
	}

	const marker = "Model names are tier aliases, never ids"
	if !strings.Contains(readRepoFile(t, "CLAUDE.md"), marker) {
		t.Errorf("CLAUDE.md is missing the model-alias invariant (%q) this test enforces", marker)
	}
}

// Issue #532: unpark's next-shift line has to
// come from the drain's own restart-safety decision, not a copy of it, so a
// change to one can't silently leave the other describing something
// different. issue.go's loop and unpark_work.go's nextShiftLine both have to
// call waitsOnPR — a source scan rather than a behavioral test, because the
// failure mode this guards against is someone inlining the `pr != nil` check
// again instead of calling the shared function.
func TestIssueLoopAndUnparkShareRestartSafety(t *testing.T) {
	t.Parallel()
	issue := readRepoFile(t, "cmd", "polako", "issue.go")
	unpark := readRepoFile(t, "cmd", "polako", "unpark_work.go")
	if !strings.Contains(issue, "waitsOnPR(pr)") {
		t.Errorf("issue.go's loop no longer calls waitsOnPR — it and unpark's next-shift line can now disagree")
	}
	if !strings.Contains(unpark, "waitsOnPR(pr)") {
		t.Errorf("unpark_work.go's nextShiftLine no longer calls waitsOnPR — it and the drain's restart safety can now disagree")
	}

	const marker = "Restart safety."
	if !strings.Contains(readRepoFile(t, "CLAUDE.md"), marker) {
		t.Errorf("CLAUDE.md is missing the restart-safety invariant (%q) this test enforces", marker)
	}
}

// A queue is derived by excluding orchestration labels, and the -label gate is
// the one thing standing between "anyone can open an issue" and "anyone can
// queue work for an unattended agent". An issue form's `labels:` key is applied
// on creation whoever files it, so a template that handed one of these out
// would hand out the gate with it — the failure docs/security.md warns about,
// arriving through a file nobody thinks of as code.
func TestIssueTemplatesApplyNoOrchestrationLabel(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(repoRoot(), ".github", "ISSUE_TEMPLATE")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}
	// The gate label is the operator's choice, so it cannot be named here.
	// labelTableNames() is every label this repository's own queue rules turn
	// on; "ready" is the one its README documents as the gate it runs with.
	// leakedTemplateLabel and templateLabelLines (setup_templates.go) are the
	// same scan the `polako setup` row itself makes on a target repository —
	// moved there so both share one copy.
	forbidden := append(labelTableNames(), "ready")
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".yml" && filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		form := readRepoFile(t, ".github", "ISSUE_TEMPLATE", e.Name())
		if label := leakedTemplateLabel(templateLabelLines(form), forbidden); label != "" {
			t.Errorf(".github/ISSUE_TEMPLATE/%s applies %q: a template's labels are applied on creation "+
				"whoever files the issue, so this lets an outsider queue work for an unattended run "+
				"or raise its cost", e.Name(), label)
		}
	}
}

// releaseGrace is how long a fix on a shipping path may sit above the newest
// release tag before TestShippingFixesDoNotSitUnreleased fails. It is the whole
// escape hatch and it is deliberately short: work in progress between releases
// is normal, but a build that went red the instant a fix merged would only
// teach everyone to ignore it. A day is long enough to batch a morning's fixes
// and short enough that #169's false park — a run handed the released skill a
// day after the fix for it merged — goes red first.
const releaseGrace = 24 * time.Hour

// The plugin and the binary ship from one tagged commit, and an install
// resolves to that tag, never to `main` (docs/releasing.md, "Installs resolve
// to a tag"). So a fix merged to `main` reaches nobody until plugin.json is
// bumped and a new tag cut — and nothing else notices the gap: #169 parked
// because the released skill still said `cd`, a day after the commit that
// removed it. CLAUDE.md already states the rule ("a fix that lands without a
// bump reaches nobody"); this makes it fail loudly instead of being remembered.
//
// It trips when a change touching either shipping path — skills/ or cmd/, the
// two halves that ship together — has been on main, unreleased, for longer than
// releaseGrace. The bound is time, not a commit count: one fix sitting for a
// week is the same defect as ten in an afternoon, and a count lets the first
// slip by. Test-only changes are excluded — they never reach a `go install`
// user — and a release already in flight (plugin.json bumped, tag not yet
// pushed) is taken as the acknowledgement it is.
func TestShippingFixesDoNotSitUnreleased(t *testing.T) {
	t.Parallel()
	root := repoRoot()
	// Real git against the actual checkout breaks none of the hermetic rules
	// (no network, no gh, no real claude): the facts are all local, and no fake
	// can tell you whether a fix has been released. Same reasoning as gitAt in
	// sync_test.go.
	git := func(args ...string) (string, bool) {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
		return strings.TrimSpace(string(out)), err == nil
	}

	// In CI the check has to run — a silent skip is the same as not having it —
	// so a checkout that cannot answer (not a repo, shallow, no tags) is a
	// failure there, naming the fix. Everywhere else it is a skip: a shallow or
	// tagless clone is a normal thing to be working in.
	inCI := os.Getenv("GITHUB_ACTIONS") == "true"
	unavailable := func(why string) {
		if inCI {
			t.Fatalf("%s — CI must check out full history and tags (fetch-depth: 0) for this check", why)
		}
		t.Skipf("%s", why)
	}

	if _, ok := git("rev-parse", "--git-dir"); !ok {
		unavailable("not a git checkout")
		return
	}
	if shallow, _ := git("rev-parse", "--is-shallow-repository"); shallow == "true" {
		unavailable("shallow clone: the release tags are not present")
		return
	}

	// "origin/main" by name, not resolved via origin/HEAD the way sync.go and
	// park.go do for a generic -dir repo: this test is inherently about this
	// repository, which already hardcodes skills/, cmd/ and
	// .claude-plugin/plugin.json, and origin/HEAD is not a safe assumption —
	// actions/checkout never runs `git remote set-head`, so that symref is
	// simply absent in CI regardless of event. Walking from here, not HEAD:
	// on a feature branch HEAD follows that branch's own commits, so a
	// first-parent walk from HEAD can name commits that were never on main at
	// all (#387). ci.yml fetches origin/main explicitly for this, since
	// actions/checkout otherwise only fetches the ref the triggering event
	// names — a pull_request run's checkout has no other path to main's
	// history.
	if _, ok := git("rev-parse", "--verify", "-q", "origin/main"); !ok {
		unavailable("origin/main not found: needs a fetch of the default branch")
		return
	}
	const mainRef = "origin/main"

	// The newest release by semver, not by tag date: a re-tag could land out of
	// order, and v0.9.0 sorts after v0.10.0 lexically. The vX.Y.Z tags are the
	// ones `go install ...@vX.Y.Z` resolves; polako--vX.Y.Z moves with them.
	tagList, ok := git("tag", "--list", "v*")
	if !ok || tagList == "" {
		unavailable("no vX.Y.Z release tags found")
		return
	}
	var latestTag string
	var latest [3]int
	for _, tag := range strings.Fields(tagList) {
		v, err := parseSemver(strings.TrimPrefix(tag, "v"))
		if err != nil {
			continue
		}
		if latestTag == "" || slices.Compare(v[:], latest[:]) > 0 {
			latestTag, latest = tag, v
		}
	}
	if latestTag == "" {
		unavailable("no tag matching vX.Y.Z parsed as a version")
		return
	}

	// A release in flight: the chore(release) commit bumps plugin.json before
	// cut-release.yml pushes the tag, and the release PR's own CI runs in that
	// window. The bump is the acknowledgement, so nothing is owed.
	if v, err := parseSemver(pluginManifestVersion(t)); err == nil && slices.Compare(v[:], latest[:]) > 0 {
		return
	}

	// First-parent, so a date is when the change landed on main — a merge
	// commit's %ct — not when it was written on a branch that may have lived
	// for days before a same-day release made it current. The subject is then
	// the merge's ("Merge pull request #N …"), which points at the PR to
	// release. Test files are dropped: they do not ship to a `go install` user.
	log, ok := git("log", "--first-parent", "--pretty=format:%ct%x09%h%x09%s",
		latestTag+".."+mainRef, "--", "skills", "cmd", ":(exclude)*_test.go")
	if !ok {
		unavailable("could not list commits since " + latestTag)
		return
	}
	if log == "" {
		return // nothing unreleased on a shipping path
	}

	var lines []string
	var oldest time.Time
	for _, line := range strings.Split(log, "\n") {
		when, rest, found := strings.Cut(line, "\t")
		if !found {
			continue
		}
		secs, err := strconv.ParseInt(when, 10, 64)
		if err != nil {
			continue
		}
		lines = append(lines, "\t"+strings.ReplaceAll(rest, "\t", "  "))
		if at := time.Unix(secs, 0); oldest.IsZero() || at.Before(oldest) {
			oldest = at
		}
	}
	if age := time.Since(oldest); age > releaseGrace {
		msg := fmt.Sprintf("%d commit(s) touching skills/ or cmd/ have been unreleased since %s,"+
			" the oldest for %s (grace is %s):\n%s\n\n"+
			"An install resolves to a release tag, not to main, so the released plugin"+
			" and binary do not contain these — an unattended run keeps getting the"+
			" released skill. Remedy: a `chore(release)` bump of"+
			" .claude-plugin/plugin.json and CHANGELOG.md (the \"Start a release\""+
			" workflow, or ./scripts/release.sh).",
			len(lines), latestTag, age.Round(time.Hour), releaseGrace, strings.Join(lines, "\n"))
		if releaseCheckShouldSkip(os.Getenv("GITHUB_EVENT_NAME")) {
			t.Skipf("%s", msg)
			return
		}
		t.Errorf("%s", msg)
	}
}

// releaseCheckShouldSkip decides, from the GitHub Actions event name, whether
// an overdue-release finding in TestShippingFixesDoNotSitUnreleased should
// become a skip rather than a failure. A pull_request event can't cut a
// release — only a push to main can — so gating a PR on this check blocks
// work the PR has no way to fix; push, schedule and workflow_dispatch (and a
// local run, where this env var isn't "pull_request") still fail.
func releaseCheckShouldSkip(event string) bool {
	return event == "pull_request"
}

// Hermetic: no network, no gh, no real claude — just the event switch itself.
func TestReleaseCheckShouldSkip(t *testing.T) {
	t.Parallel()
	cases := []struct {
		event string
		skip  bool
	}{
		{"pull_request", true},
		{"push", false},
		{"schedule", false},
		{"workflow_dispatch", false},
		{"", false}, // a local run, outside any CI event
	}
	for _, c := range cases {
		if got := releaseCheckShouldSkip(c.event); got != c.skip {
			t.Errorf("releaseCheckShouldSkip(%q) = %v, want %v", c.event, got, c.skip)
		}
	}
}
