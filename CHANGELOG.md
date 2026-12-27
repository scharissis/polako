# Changelog

One section per release, newest first. Since 0.13.0 a section is the release
notes GitHub generates when the release PR opens: every merged PR as a linked
bullet with its author and the issues it closed, capped by a compare link — so
"was #166 in this release?" is answered by searching this file. The versioning
rules — and why minor is the breaking axis before 1.0 — are in
[Publishing and versioning](docs/releasing.md).

Entries carry an **Operator impact** line when a release changes what an
unattended run does, rather than only what the code looks like. That line is
still written by a person, in the release PR, because no PR list can say what
a change means for a machine working a backlog overnight — those lines are the
ones worth reading before upgrading one.

## [0.60.1]

### What's Changed
* test: stop two evals failing good runs, and keep red runs' transcripts by @scharissis in https://github.com/scharissis/polako/pull/1167
* fix: give runs an allowed way to try a terminal or closed stdin by @scharissis in https://github.com/scharissis/polako/pull/1168
* fix: give runs one allowed script for odd input, and rule out writing files from Bash by @scharissis in https://github.com/scharissis/polako/pull/1169


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.60.0...v0.60.1

## [0.60.0]

### What's Changed
* feat: make the Look closely warning a box that quotes the dismissed finding by @scharissis in https://github.com/scharissis/polako/pull/1135 (closes #1098)
* fix: review-health stops trying commands and edits it is refused by @scharissis in https://github.com/scharissis/polako/pull/1138 (closes #1131)
* docs: refresh health-loop before planning it by @scharissis in https://github.com/scharissis/polako/pull/1137
* docs: name health-loop's second measured commit where polako reads it by @scharissis in https://github.com/scharissis/polako/pull/1140
* fix: Ctrl+C at a question quits plan, setup and unpark by @scharissis in https://github.com/scharissis/polako/pull/1153 (closes #1139)
* feat: setup offers a switch that lets shifts run health by @scharissis in https://github.com/scharissis/polako/pull/1156 (closes #1148)
* fix: one stray shallow fetch doesn't turn a checkout's fix history off by @scharissis in https://github.com/scharissis/polako/pull/1157 (closes #1154)
* docs: say polako can merge Dependabot PRs where it promised it never merges by @scharissis in https://github.com/scharissis/polako/pull/1158 (closes #1155)
* test: make the eval judge reliable, and score it on known answers by @scharissis in https://github.com/scharissis/polako/pull/1159 (closes #1125)
* feat: health proposes a ceiling on docs and agent files by @scharissis in https://github.com/scharissis/polako/pull/1160 (closes #1116)
* feat: mark each health proposal with its lens, kind and subject by @scharissis in https://github.com/scharissis/polako/pull/1161 (closes #1141)
* feat: status shows what health filed and what became of it by @scharissis in https://github.com/scharissis/polako/pull/1162 (closes #1142)
* feat: health remembers which findings you closed by @scharissis in https://github.com/scharissis/polako/pull/1163 (closes #1143)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.59.0...v0.60.0

## [0.59.0]

### What's Changed
* feat: stats reads the stats repo beside local files by @scharissis in https://github.com/scharissis/polako/pull/1119 (closes #1072)
* feat: stats uploads local history the stats repo lacks by @scharissis in https://github.com/scharissis/polako/pull/1120 (closes #1073)
* feat: word limits and writing rules with examples in every skill by @scharissis in https://github.com/scharissis/polako/pull/1121 (closes #1111)
* docs: replace the team copy recipe with a shared stats repo by @scharissis in https://github.com/scharissis/polako/pull/1122 (closes #1074)
* feat: setup reports the stats repo by @scharissis in https://github.com/scharissis/polako/pull/1123 (closes #1075)
* feat: the end-of-shift summary says how the shift went, and counts the unfinished issue by @scharissis in https://github.com/scharissis/polako/pull/1126 (closes #1095)
* fix: a shift keeps the plugin version it started with by @scharissis in https://github.com/scharissis/polako/pull/1127 (closes #1096)
* feat: a run checks its PR body for length and style before opening it by @scharissis in https://github.com/scharissis/polako/pull/1128 (closes #1112)
* feat: count what each run wrote and name anything over its limit by @scharissis in https://github.com/scharissis/polako/pull/1129 (closes #1113)
* test: word ceilings for CLAUDE.md and the docs that follow cuts down by @scharissis in https://github.com/scharissis/polako/pull/1130 (closes #1114)
* feat: scripts/quality prints how much there is to read, by month by @scharissis in https://github.com/scharissis/polako/pull/1132 (closes #1115)
* docs: move shared-polako-stats design to done/ by @scharissis in https://github.com/scharissis/polako/pull/1133 (closes #1124)
* chore(deps): Bump the actions group across 1 directory with 2 updates by @dependabot[bot] in https://github.com/scharissis/polako/pull/1060


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.58.0...v0.59.0

## [0.58.0]

### What's Changed
* fix: a check that never started isn't a broken branch by @scharissis in https://github.com/scharissis/polako/pull/1105 (closes #1082)
* feat: work re-runs a check that GitHub never started by @scharissis in https://github.com/scharissis/polako/pull/1106 (closes #1083)
* fix: a fork's PR never counts as polako's own by @scharissis in https://github.com/scharissis/polako/pull/1107 (closes #1101)
* fix: read the repo's auto-merge setting where gh has it by @scharissis in https://github.com/scharissis/polako/pull/1108
* docs: name the stats repo as a destination by @scharissis in https://github.com/scharissis/polako/pull/1109 (closes #1071)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.57.0...v0.58.0

## [0.57.0]

### What's Changed
* fix: plan's "closest" note says it's only a similar title by @scharissis in https://github.com/scharissis/polako/pull/1088 (closes #1068)
* fix: plan and health name the gate label an issue needs to be queued by @scharissis in https://github.com/scharissis/polako/pull/1091 (closes #1076)
* test: run the macOS CI job on an Intel Mac for now by @scharissis in https://github.com/scharissis/polako/pull/1092 (closes #1079)
* test: re-run a CI job that GitHub never started by @scharissis in https://github.com/scharissis/polako/pull/1093 (closes #1080)
* feat: open the release PR when a release is overdue, instead of failing CI by @scharissis in https://github.com/scharissis/polako/pull/1094 (closes #1081)
* feat: find the private stats repo at startup by @scharissis in https://github.com/scharissis/polako/pull/1097 (closes #1069)
* fix: a restarted shift waits on its open PR before a new issue by @scharissis in https://github.com/scharissis/polako/pull/1099
* feat: upload each shift's records to the stats repo by @scharissis in https://github.com/scharissis/polako/pull/1102 (closes #1070)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.56.0...v0.57.0

## [0.56.0]

### What's Changed
* feat: scripts/quality prints the fix share, what each fix repaired, and the hotspots by @scharissis in https://github.com/scharissis/polako/pull/1043 (closes #1000)
* feat: a fix starts from a failing test and names the PR it repairs by @scharissis in https://github.com/scharissis/polako/pull/1044 (closes #1001)
* feat: the review gate checks the ask and hunts untested inputs by @scharissis in https://github.com/scharissis/polako/pull/1046 (closes #1002)
* refactor: share the worktree sentence across remediation prompts by @scharissis in https://github.com/scharissis/polako/pull/1047 (closes #1003)
* feat: the evidence step tries a named read-only verb on the real repo by @scharissis in https://github.com/scharissis/polako/pull/1048 (closes #1004)
* test: pin the seven edges the boundary probe found by @scharissis in https://github.com/scharissis/polako/pull/1049 (closes #1005)
* docs: rules for PRs from sessions outside polako by @scharissis in https://github.com/scharissis/polako/pull/1050 (closes #1006)
* test: replay status, reconcile, retire and stats on a snapshot of this repo by @scharissis in https://github.com/scharissis/polako/pull/1051 (closes #1007)
* feat: design docs and plan issues name the inputs to try by @scharissis in https://github.com/scharissis/polako/pull/1052 (closes #1008)
* feat: an edge probe in the review gate by @scharissis in https://github.com/scharissis/polako/pull/1053 (closes #1009)
* docs: design less-to-read and health-loop by @scharissis in https://github.com/scharissis/polako/pull/1054
* docs: health-loop checks a ref's move back itself by @scharissis in https://github.com/scharissis/polako/pull/1057
* test: split work_test.go by subject by @scharissis in https://github.com/scharissis/polako/pull/1058 (closes #1010)
* test: fuzz the contract parsers by @scharissis in https://github.com/scharissis/polako/pull/1059 (closes #1011)
* feat: health reads git history and files one issue per fix hotspot by @scharissis in https://github.com/scharissis/polako/pull/1061 (closes #1012)
* test: a daily canary on the Claude CLI and gh by @scharissis in https://github.com/scharissis/polako/pull/1062 (closes #1013)
* feat: review PRs that don't come from a polako run by @scharissis in https://github.com/scharissis/polako/pull/1063 (closes #1014)
* feat: a fix adds its input to a list, and the gate reads it by @scharissis in https://github.com/scharissis/polako/pull/1065 (closes #1030)
* docs: refresh the shared stats draft before planning it by @scharissis in https://github.com/scharissis/polako/pull/1064
* feat: a Look closely line on risky PRs by @scharissis in https://github.com/scharissis/polako/pull/1066 (closes #1031)
* feat: the spec check reads every new message a person sees by @scharissis in https://github.com/scharissis/polako/pull/1067 (closes #1032)
* fix: name a required check that never started, instead of "checks passing" by @scharissis in https://github.com/scharissis/polako/pull/1077
* feat: stats -by tables show which merged PRs needed a fix later by @scharissis in https://github.com/scharissis/polako/pull/1078 (closes #1033)
* test: scripts and workflows read JSON or exit codes, not printed text by @scharissis in https://github.com/scharissis/polako/pull/1085 (closes #1034)
* test: staticcheck and deadcode in check.sh and CI by @scharissis in https://github.com/scharissis/polako/pull/1086 (closes #1035)
* feat: health finds dead code, including code only tests keep alive by @scharissis in https://github.com/scharissis/polako/pull/1087 (closes #1045)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.55.0...v0.56.0

## [0.55.0]

### What's Changed
* fix: match label names case-insensitively at every check by @scharissis in https://github.com/scharissis/polako/pull/1020 (closes #994)
* test: release every queue lock a test's preflight takes by @scharissis in https://github.com/scharissis/polako/pull/1021
* fix: order stats statuses the same way in text and html by @scharissis in https://github.com/scharissis/polako/pull/1022 (closes #995)
* refactor: one helper owns the issue-N branch name by @scharissis in https://github.com/scharissis/polako/pull/1023 (closes #996)
* refactor: claims reuse the dependabot switch helpers by @scharissis in https://github.com/scharissis/polako/pull/1024 (closes #997)
* refactor: share one filer for design-labelled issues by @scharissis in https://github.com/scharissis/polako/pull/1025 (closes #998)
* test: a word budget for each SKILL.md by @scharissis in https://github.com/scharissis/polako/pull/1026 (closes #1015)
* docs: name run data's three readers and the ran-on block's spot by @scharissis in https://github.com/scharissis/polako/pull/1027 (closes #1016)
* docs: bring setup.md's samples and tool list up to date by @scharissis in https://github.com/scharissis/polako/pull/1028 (closes #1017)
* docs: match the hand-typed output samples to sentence case by @scharissis in https://github.com/scharissis/polako/pull/1029 (closes #1018)
* chore: set up polako by @scharissis in https://github.com/scharissis/polako/pull/1036
* feat: show what each issue cost, and keep it in the PR body under -post-summary by @scharissis in https://github.com/scharissis/polako/pull/1037
* fix: setup's PR body names only the scaffold pages it adds by @scharissis in https://github.com/scharissis/polako/pull/1038
* fix: keep status rows and asks to one line however big the backlog by @scharissis in https://github.com/scharissis/polako/pull/1040
* feat: give setup -apply its own section, and say Next once by @scharissis in https://github.com/scharissis/polako/pull/1039


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.54.0...v0.55.0

## [0.54.0]

### What's Changed
* feat: add -by repo to polako stats by @scharissis in https://github.com/scharissis/polako/pull/977 (closes #963)
* feat: show the by-repo table on the stats html page for several repos by @scharissis in https://github.com/scharissis/polako/pull/979 (closes #964)
* fix: plan never guesses another doc's issue, and asks about every guess it holds by @scharissis in https://github.com/scharissis/polako/pull/982
* feat: list open Dependabot PRs in polako status by @scharissis in https://github.com/scharissis/polako/pull/981 (closes #968)
* feat: add the Dependabot switches to polako setup by @scharissis in https://github.com/scharissis/polako/pull/983 (closes #969)
* feat: rebase and wait on Dependabot PRs after work's queue empties by @scharissis in https://github.com/scharissis/polako/pull/984 (closes #970)
* feat: show the shift's tokens in the live footer by @scharissis in https://github.com/scharissis/polako/pull/985
* feat: file an issue for red Dependabot PRs and note major bumps by @scharissis in https://github.com/scharissis/polako/pull/986 (closes #971)
* feat: auto-merge green minor and patch Dependabot PRs in auto mode by @scharissis in https://github.com/scharissis/polako/pull/987 (closes #972)
* feat: run one fix on a red Dependabot branch in auto mode by @scharissis in https://github.com/scharissis/polako/pull/988 (closes #973)
* fix: a renamed file that kept changing doesn't make a design stale by @scharissis in https://github.com/scharissis/polako/pull/990 (closes #975)
* docs: move break-stats-down-by-repository design to done/ by @scharissis in https://github.com/scharissis/polako/pull/991 (closes #980)
* docs: move should-we-add-dependabot-support-to design to done/ by @scharissis in https://github.com/scharissis/polako/pull/992 (closes #989)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.53.0...v0.54.0

## [0.53.0]

### What's Changed
* fix: count a resumed run's own cost, not the session's running total by @scharissis in https://github.com/scharissis/polako/pull/960 (closes #950)
* fix: smoke reads the binary's lines whatever their case by @scharissis in https://github.com/scharissis/polako/pull/961
* feat: update says what it did, while it does it by @scharissis in https://github.com/scharissis/polako/pull/962
* fix: a park says how its runs ended, how far they got, and where the work is by @scharissis in https://github.com/scharissis/polako/pull/965
* fix: status asks for a design move only when work won't do it, and never as a git mv by @scharissis in https://github.com/scharissis/polako/pull/966 (closes #912)
* docs: refresh should-we-add-dependabot-support-to by @scharissis in https://github.com/scharissis/polako/pull/967


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.52.0...v0.53.0

## [0.52.0]

### What's Changed
* fix: design refuses a brief that is a file path, and its title call adds no intent by @scharissis in https://github.com/scharissis/polako/pull/941 (closes #904)
* fix: a closed mention never makes a design done by @scharissis in https://github.com/scharissis/polako/pull/943 (closes #910)
* feat: name the changed skill files, their PRs and verbs in the publish PR body by @scharissis in https://github.com/scharissis/polako/pull/942
* fix: name held-back issues once, when they are all that's left by @scharissis in https://github.com/scharissis/polako/pull/944
* feat: polako plan -retire <doc> files the retire issue by hand by @scharissis in https://github.com/scharissis/polako/pull/945 (closes #911)
* feat: run a changed skill's eval cases on its publish PR by @scharissis in https://github.com/scharissis/polako/pull/946
* fix: wait out a usage limit whatever words the CLI puts it in by @scharissis in https://github.com/scharissis/polako/pull/948
* feat: end a shift with what shipped and what's your turn by @scharissis in https://github.com/scharissis/polako/pull/947 (closes #929)
* feat: errors that end in the fix by @scharissis in https://github.com/scharissis/polako/pull/949 (closes #930)
* feat: setup as a checklist by @scharissis in https://github.com/scharissis/polako/pull/951 (closes #932)
* feat: help that leads with examples by @scharissis in https://github.com/scharissis/polako/pull/952 (closes #931)
* feat: status with marks, titles and links by @scharissis in https://github.com/scharissis/polako/pull/953 (closes #933)
* feat: sentence case and marks for stats, tidy, unpark and update by @scharissis in https://github.com/scharissis/polako/pull/954 (closes #935)
* feat: polako status -watch by @scharissis in https://github.com/scharissis/polako/pull/956 (closes #936)
* feat: tab progress and history links during a shift by @scharissis in https://github.com/scharissis/polako/pull/957 (closes #934)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.51.0...v0.52.0

## [0.51.0]

### What's Changed
* docs: add a writing guide and a prose check for the docs by @scharissis in https://github.com/scharissis/polako/pull/921 (closes #894)
* feat: health reads the docs against the code by @scharissis in https://github.com/scharissis/polako/pull/923 (closes #896)
* feat: keep the GitHub About text short, and check it at release by @scharissis in https://github.com/scharissis/polako/pull/924 (closes #897)
* fix: shorten status's public-repo note to one line naming the fix by @scharissis in https://github.com/scharissis/polako/pull/925 (closes #901)
* feat: mark the lines that matter and say them in sentence case by @scharissis in https://github.com/scharissis/polako/pull/937 (closes #927)
* feat: a live footer under a work shift by @scharissis in https://github.com/scharissis/polako/pull/938 (closes #928)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.50.0...v0.51.0

## [0.50.0]

### What's Changed
* docs: design shared-polako-stats-in-a-private-github by @scharissis in https://github.com/scharissis/polako/pull/907 (closes #905)
* feat: status flags a draft whose code moved since it was measured by @scharissis in https://github.com/scharissis/polako/pull/908 (closes #878)
* feat: plan warns before planning a stale draft by @scharissis in https://github.com/scharissis/polako/pull/909 (closes #879)
* feat(design-plan): refresh an existing draft in place by @scharissis in https://github.com/scharissis/polako/pull/915 (closes #880)
* feat: polako design -refresh <doc> by @scharissis in https://github.com/scharissis/polako/pull/916 (closes #881)
* fix: a second work shift on the same queue refuses to start by @scharissis in https://github.com/scharissis/polako/pull/917 (closes #889)
* test: check every command, flag, link and page the docs name by @scharissis in https://github.com/scharissis/polako/pull/918 (closes #893)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.49.0...v0.50.0

## [0.49.0]

### What's Changed
* fix: stats counts a run record once, however many files hold it by @scharissis in https://github.com/scharissis/polako/pull/876 (closes #862)
* fix: plan's reconcile output says what it means by @scharissis in https://github.com/scharissis/polako/pull/877 (closes #864)
* docs: move reconcile.md to done/, it shipped by hand by @scharissis in https://github.com/scharissis/polako/pull/883 (closes #866)
* docs: design break-stats-down-by-repository by @scharissis in https://github.com/scharissis/polako/pull/886 (closes #884)
* fix: status's gone line names only docs that are really missing by @scharissis in https://github.com/scharissis/polako/pull/885 (closes #867)
* feat: status lists design docs in progress and counts the done ones by @scharissis in https://github.com/scharissis/polako/pull/887 (closes #868)
* fix: status and retire catch a design that reuses a done design's name by @scharissis in https://github.com/scharissis/polako/pull/888 (closes #869)
* fix(design-plan): never name a new design after a done one by @scharissis in https://github.com/scharissis/polako/pull/890 (closes #870)
* feat: status calls a draft untouched for 14 days stale, and says why by @scharissis in https://github.com/scharissis/polako/pull/898 (closes #871)
* docs: make the README a landing page, with output the code generates by @scharissis in https://github.com/scharissis/polako/pull/892 (closes #891)
* feat: group release PR changes by type, most impactful first by @scharissis in https://github.com/scharissis/polako/pull/899 (closes #873)
* docs: say what the publish PR actually gates and how to undo a release by @scharissis in https://github.com/scharissis/polako/pull/902 (closes #875)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.48.0...v0.49.0

## [0.48.0]

### What's Changed
* feat: count hand-filed issues that link a design doc as planning it by @scharissis in https://github.com/scharissis/polako/pull/840 (closes #837)
* feat: shorter release PRs, auto bump, and a self-merging publish PR by @scharissis in https://github.com/scharissis/polako/pull/839
* refactor: move the park write path from drain.go into park.go by @scharissis in https://github.com/scharissis/polako/pull/849 (closes #842)
* refactor: move pr.go's check and review parsing into prstatus.go by @scharissis in https://github.com/scharissis/polako/pull/850 (closes #843)
* refactor: move the run-data recorder out of metrics.go into recorder.go by @scharissis in https://github.com/scharissis/polako/pull/851 (closes #844)
* refactor: move stats.go's summary builders into statssummary.go by @scharissis in https://github.com/scharissis/polako/pull/852 (closes #845)
* refactor: move the usage-limit parsing out of refusals.go into limit.go by @scharissis in https://github.com/scharissis/polako/pull/853 (closes #846)
* feat: let the publish PR merge itself behind a required smoke check by @scharissis in https://github.com/scharissis/polako/pull/841
* docs: split reference.md and behaviour.md back under the docs budget by @scharissis in https://github.com/scharissis/polako/pull/855 (closes #847)
* refactor: rename drain.go to work.go by @scharissis in https://github.com/scharissis/polako/pull/856 (closes #848)
* docs: design let-polako-auto-merge-narrow-proven-size by @scharissis in https://github.com/scharissis/polako/pull/858 (closes #854)
* feat: show token counts in the run's finish line by @scharissis in https://github.com/scharissis/polako/pull/860 (closes #857)
* docs: move shared-backlog design to done/ by @scharissis in https://github.com/scharissis/polako/pull/861 (closes #859)
* feat: put needs-you commands on their own lines by @scharissis in https://github.com/scharissis/polako/pull/863


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.47.0...v0.48.0

## [0.47.0]

### What's Changed
* docs: make Dependabot support a per-repo switch, on by default by @scharissis in https://github.com/scharissis/polako/pull/833
* feat: retire finished design docs with no human step by @scharissis in https://github.com/scharissis/polako/pull/835 (closes #834)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.46.0...v0.47.0

## [0.46.0]

### What's Changed
* feat: act on a /polako comment on the PR polako is watching by @scharissis in https://github.com/scharissis/polako/pull/826 (closes #819)
* fix: clearer refusal note and needs-you block in status by @scharissis in https://github.com/scharissis/polako/pull/827
* docs: design should-we-add-dependabot-support-to by @scharissis in https://github.com/scharissis/polako/pull/828 (closes #820)
* feat: let a work shift resume a design a design run started by @scharissis in https://github.com/scharissis/polako/pull/829
* fix: name the exact plan command after a design merges by @scharissis in https://github.com/scharissis/polako/pull/830


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.45.0...v0.46.0

## [0.45.0]

### What's Changed
* Distinguish Ctrl+C interrupts from real failures in report verbs by @scharissis in https://github.com/scharissis/polako/pull/821
* fix: name the right verb in the no-verb hint, and take a bare idea in design by @scharissis in https://github.com/scharissis/polako/pull/822
* feat: give design briefs a real title and summary by @scharissis in https://github.com/scharissis/polako/pull/823


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.44.0...v0.45.0

## [0.44.0]

### What's Changed
* fix: keep the stub scan from reporting its own source by @scharissis in https://github.com/scharissis/polako/pull/808
* feat: status flags a broken PR nothing is fixing by @scharissis in https://github.com/scharissis/polako/pull/809 (closes #800)
* feat: update a PR that's behind main when the repo requires it by @scharissis in https://github.com/scharissis/polako/pull/810 (closes #801)
* feat: turn claims on per repo with a marked polako label by @scharissis in https://github.com/scharissis/polako/pull/811 (closes #802)
* feat: skip issues claimed by someone else by @scharissis in https://github.com/scharissis/polako/pull/812 (closes #803)
* feat: claim an issue when a shift picks it up by @scharissis in https://github.com/scharissis/polako/pull/813 (closes #804)
* feat: trust a teammate's park comments when they hold the claim by @scharissis in https://github.com/scharissis/polako/pull/814 (closes #806)
* feat: step back when an issue is reassigned by @scharissis in https://github.com/scharissis/polako/pull/815 (closes #805)
* docs: write the team guide and say one issue at a time per person by @scharissis in https://github.com/scharissis/polako/pull/816 (closes #807)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.43.1...v0.44.0

## [0.43.1]

### What's Changed
* docs: design a shared backlog with per-repo claims by @scharissis in https://github.com/scharissis/polako/pull/796
* fix: plan and status work on a gh older than 2.94.0 by @scharissis in https://github.com/scharissis/polako/pull/797


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.43.0...v0.43.1

## [0.43.0]

### What's Changed
* refactor: drop refList, a copy of issueRefs by @scharissis in https://github.com/scharissis/polako/pull/787 (closes #780)
* docs: mark polako's own issue numbers as polako's in shipped skills by @scharissis in https://github.com/scharissis/polako/pull/788 (closes #781)
* feat: run the smoke test as a check on the publish PR by @scharissis in https://github.com/scharissis/polako/pull/789
* feat: tighten work's startup block — version up top, model always, no epics row by @scharissis in https://github.com/scharissis/polako/pull/790 (closes #784)
* docs: the publish PR says "skill files", not "the skill half" by @scharissis in https://github.com/scharissis/polako/pull/791
* feat: stamp only the first line of the startup block on a terminal by @scharissis in https://github.com/scharissis/polako/pull/792 (closes #785)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.42.0...v0.43.0

## [0.42.0]

### What's Changed
* fix: retry the ran-on write and stop blaming auth for a 502 by @scharissis in https://github.com/scharissis/polako/pull/776 (closes #775)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.41.0...v0.42.0

## [0.41.0]

### What's Changed
* fix: plan's issue cap follows the items it files, not a flat 10 by @scharissis in https://github.com/scharissis/polako/pull/770 (closes #769)
* fix: plan's create line says to rerun plan for any items left over by @scharissis in https://github.com/scharissis/polako/pull/772
* docs: land the reconcile design's two post-merge fixes by @scharissis in https://github.com/scharissis/polako/pull/771


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.40.1...v0.41.0

## [0.40.1]

### What's Changed
* fix: plan's guess prompt uses placeholders and stops repeating itself by @scharissis in https://github.com/scharissis/polako/pull/766


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.40.0...v0.40.1

## [0.40.0]

### What's Changed
* test: add report-evidence, an eval case where help output is the wrong evidence by @scharissis in https://github.com/scharissis/polako/pull/757 (closes #755)
* fix: CLI evidence shows what the change does, not the new flag by @scharissis in https://github.com/scharissis/polako/pull/758 (closes #756)
* docs: design plan reconciliation by @scharissis in https://github.com/scharissis/polako/pull/759
* feat: parse plan-doc items and the item marker by @scharissis in https://github.com/scharissis/polako/pull/760
* feat: status -design prints a plan doc's reconciliation table by @scharissis in https://github.com/scharissis/polako/pull/761
* feat(plan-backlog): file exactly the items handed in, each with its marker by @scharissis in https://github.com/scharissis/polako/pull/762
* feat: plan reconciles a doc with items before it proposes by @scharissis in https://github.com/scharissis/polako/pull/763


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.39.0...v0.40.0

## [0.39.0]

### What's Changed
* test: give design-plan, plan-vision and review-health the refusal grader by @scharissis in https://github.com/scharissis/polako/pull/739 (closes #705)
* fix: ask on the thread when the push is rejected by @scharissis in https://github.com/scharissis/polako/pull/741 (closes #704)
* fix: say $? is refused anywhere, and name the calls implement-issue's runs still get refused by @scharissis in https://github.com/scharissis/polako/pull/742
* docs: bare polako lists the verbs in the order you use them by @scharissis in https://github.com/scharissis/polako/pull/743 (closes #730)
* docs: one name, design doc, for the file design writes and plan reads by @scharissis in https://github.com/scharissis/polako/pull/744 (closes #731)
* docs: README walkthrough from a vision doc to a first PR by @scharissis in https://github.com/scharissis/polako/pull/745 (closes #732)
* fix: setup on a folder that isn't a git repo says how to make one by @scharissis in https://github.com/scharissis/polako/pull/746 (closes #733)
* feat: setup's last line names the command to run next by @scharissis in https://github.com/scharissis/polako/pull/747 (closes #734)
* fix: errors for a folder with no GitHub repo say what to do by @scharissis in https://github.com/scharissis/polako/pull/748 (closes #735)
* feat: work and status on an empty backlog say how to fill it by @scharissis in https://github.com/scharissis/polako/pull/749 (closes #736)
* fix: five wrong lines in the verbs' -h output by @scharissis in https://github.com/scharissis/polako/pull/750 (closes #737)
* fix: two setup rows misreport a new private repo by @scharissis in https://github.com/scharissis/polako/pull/751 (closes #738)
* fix: a rejected-push question says where the branch is and how to finish by @scharissis in https://github.com/scharissis/polako/pull/752 (closes #740)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.38.1...v0.39.0

## [0.38.1]

### What's Changed
* chore(deps): Bump actions/setup-node from 7.0.0 to 7.1.0 in the actions group by @dependabot[bot] in https://github.com/scharissis/polako/pull/720

### New Contributors
* @dependabot[bot] made their first contribution in https://github.com/scharissis/polako/pull/720

**Full Changelog**: https://github.com/scharissis/polako/compare/v0.38.0...v0.38.1

## [0.38.0]

### What's Changed
* docs: check the README's cost table against GitHub by @scharissis in https://github.com/scharissis/polako/pull/721
* fix: count a parked issue that later merged as merged in stats by @scharissis in https://github.com/scharissis/polako/pull/722
* fix: count off-shift merges in stats' change line by @scharissis in https://github.com/scharissis/polako/pull/723
* fix: settle stats' outcomes by GraphQL, past the newest 1000 PRs by @scharissis in https://github.com/scharissis/polako/pull/724


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.37.2...v0.38.0

## [0.37.2]

### What's Changed
* test: stop the live week-window test failing across a DST change by @scharissis in https://github.com/scharissis/polako/pull/714
* docs: refresh the README's cost table and stale counts by @scharissis in https://github.com/scharissis/polako/pull/715
* fix: read refused calls off the CLI's permission_denied event by @scharissis in https://github.com/scharissis/polako/pull/716
* docs: move three finished designs to docs/designs/done/ by @scharissis in https://github.com/scharissis/polako/pull/717


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.37.1...v0.37.2

## [0.37.1]

### What's Changed
* fix: smoke checks the pair with a dry run by @scharissis in https://github.com/scharissis/polako/pull/697
* docs: move docs/designs/interaction-shots.md to done/ — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/699 (closes #693)
* fix: treat git's ref-lock race on fetch as benign, not a warning by @scharissis in https://github.com/scharissis/polako/pull/707 (closes #695)
* fix: reclaim a merged branch whose tip matches its merged PR's head by @scharissis in https://github.com/scharissis/polako/pull/708 (closes #698)
* fix: keep the ran-on success line off the terminal by @scharissis in https://github.com/scharissis/polako/pull/709 (closes #700)
* test: hold eval cases to production's prefix grant by @scharissis in https://github.com/scharissis/polako/pull/701
* test: anchor Bash eval graders to the command, not the description by @scharissis in https://github.com/scharissis/polako/pull/710 (closes #702)
* test: let clear-issue's no-evidence grader skip the scratch dir by @scharissis in https://github.com/scharissis/polako/pull/711 (closes #703)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.37.0...v0.37.1

## [0.37.0]

### What's Changed
* docs: sdlc.svg no longer says -notify pings on a merge wait by @scharissis in https://github.com/scharissis/polako/pull/683 (closes #643)
* docs: name the run data's readers and file modes as the code has them by @scharissis in https://github.com/scharissis/polako/pull/684 (closes #644)
* fix: design-plan names the run behind an absence claim by @scharissis in https://github.com/scharissis/polako/pull/685 (closes #647)
* test: hold design-plan's gh calls to the design grant by @scharissis in https://github.com/scharissis/polako/pull/686 (closes #648)
* docs: move docs/designs/model-selection.md to done/ — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/687 (closes #661)
* feat: put the ran-on lines in a ## Ran on section above Closes #N by @scharissis in https://github.com/scharissis/polako/pull/688 (closes #673)
* feat: a brief's milestone says what the batch does, not its first words by @scharissis in https://github.com/scharissis/polako/pull/689 (closes #674)
* feat: shoot focus and hover states from a pinned scratch playwright script by @scharissis in https://github.com/scharissis/polako/pull/690 (closes #678)
* feat: review runs shoot focus and hover states too by @scharissis in https://github.com/scharissis/polako/pull/691 (closes #679)
* docs: say capture can shoot focus and hover states by @scharissis in https://github.com/scharissis/polako/pull/692 (closes #680)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.36.1...v0.37.0

## [0.36.1]

### What's Changed
* docs: an open PR holds the queue, a question doesn't by @scharissis in https://github.com/scharissis/polako/pull/669 (closes #640)
* test: pin every doc's verb count to verbUsage by @scharissis in https://github.com/scharissis/polako/pull/671 (closes #641)
* fix: markedGateLabel reads every page of labels by @scharissis in https://github.com/scharissis/polako/pull/672 (closes #642)
* docs: design interaction-shots by @scharissis in https://github.com/scharissis/polako/pull/675
* fix: an interaction-only visual change still gets static shots by @scharissis in https://github.com/scharissis/polako/pull/676


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.36.0...v0.36.1

## [0.36.0]

### What's Changed
* feat: notice a merge or a reply within seconds, not at the next -poll by @scharissis in https://github.com/scharissis/polako/pull/663 (closes #615)
* feat: a done design moves to docs/designs/done/ instead of leaving by @scharissis in https://github.com/scharissis/polako/pull/664 (closes #620)
* fix: stats asks GitHub how in-flight issues' PRs ended by @scharissis in https://github.com/scharissis/polako/pull/665 (closes #621)
* feat: stats -by version, for run history nobody tagged by @scharissis in https://github.com/scharissis/polako/pull/666 (closes #622)
* docs: move docs/designs/design.md to done/ — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/667 (closes #627)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.35.0...v0.36.0

## [0.35.0]

### What's Changed
* fix: plan and health tell their skill the -max-issues cap by @scharissis in https://github.com/scharissis/polako/pull/634 (closes #589)
* fix: review-health eval fails a gh read the skill forbids by @scharissis in https://github.com/scharissis/polako/pull/635 (closes #590)
* fix: don't start a run after polako's own fetch fails on auth by @scharissis in https://github.com/scharissis/polako/pull/636 (closes #595)
* fix: name all three run-data readers and show remediation settings at startup by @scharissis in https://github.com/scharissis/polako/pull/637 (closes #600)
* fix: pass effort on a resume, and refuse an effort the env overrides by @scharissis in https://github.com/scharissis/polako/pull/638 (closes #605)
* feat: stats lists the models inherited runs ran on by @scharissis in https://github.com/scharissis/polako/pull/639 (closes #606)
* test: port the eval suite to claude plugin eval by @scharissis in https://github.com/scharissis/polako/pull/646 (closes #77)
* feat: stats -by tag notes a batch whose model moved under it by @scharissis in https://github.com/scharissis/polako/pull/649 (closes #607)
* feat: the session line says where its model came from by @scharissis in https://github.com/scharissis/polako/pull/650 (closes #608)
* feat: status's last-shift line names the model by @scharissis in https://github.com/scharissis/polako/pull/651 (closes #609)
* docs: plan and health runs compare by a jq recipe, not stats by @scharissis in https://github.com/scharissis/polako/pull/652 (closes #610)
* docs: the improvement ritual learns about model changes by @scharissis in https://github.com/scharissis/polako/pull/653 (closes #611)
* docs: retire docs/designs/status.md — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/654 (closes #612)
* feat: a review remediation can take and post screenshots by @scharissis in https://github.com/scharissis/polako/pull/655
* fix: a closed PR's park names a way out that works by @scharissis in https://github.com/scharissis/polako/pull/656
* fix: only a collaborator's review dispatches a review run by @scharissis in https://github.com/scharissis/polako/pull/657
* feat: stats always shows each run's provider, model and effort by @scharissis in https://github.com/scharissis/polako/pull/658 (closes #613)
* feat: every PR says which provider, model and effort worked on it by @scharissis in https://github.com/scharissis/polako/pull/659 (closes #614)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.34.0...v0.35.0

## [0.34.0]

### What's Changed
* docs: fold the code review into the model-selection tickets by @scharissis in https://github.com/scharissis/polako/pull/602
* docs: say when and how to run the eval suite by @scharissis in https://github.com/scharissis/polako/pull/616
* feat: a design label keeps work off design requests by @scharissis in https://github.com/scharissis/polako/pull/617 (closes #546)
* feat: design runs write design-run and design-issue record kinds by @scharissis in https://github.com/scharissis/polako/pull/618 (closes #549)
* feat: polako design -issue N runs one design request to a merged PR by @scharissis in https://github.com/scharissis/polako/pull/619 (closes #550)
* fix: halve Windows CI's go test step — no test-result cache, TEMP on D: by @scharissis in https://github.com/scharissis/polako/pull/623
* feat: polako design -brief files the request issue, then works it by @scharissis in https://github.com/scharissis/polako/pull/624 (closes #551)
* docs: document the design verb, its label and its write surface by @scharissis in https://github.com/scharissis/polako/pull/625 (closes #552)
* feat: unpark and status name polako design for a parked design issue by @scharissis in https://github.com/scharissis/polako/pull/626 (closes #553)
* fix: the shift log's reclaim line says what it removed by @scharissis in https://github.com/scharissis/polako/pull/628 (closes #583)
* fix: plan's review link survives a quote in the milestone title by @scharissis in https://github.com/scharissis/polako/pull/629 (closes #584)
* fix: evals' Closes #1 graders allow a trailing attribution line by @scharissis in https://github.com/scharissis/polako/pull/630 (closes #586)
* feat: accretion check gets its medians from code, not the model by @scharissis in https://github.com/scharissis/polako/pull/631 (closes #587)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.33.0...v0.34.0

## [0.33.0]

### What's Changed
* fix: status's plans section says only what someone can act on by @scharissis in https://github.com/scharissis/polako/pull/580 (closes #510)
* feat: status gets a held-back row for issues behind a blocker by @scharissis in https://github.com/scharissis/polako/pull/582 (closes #511)
* fix: prompt-audit cleanup of the skills and the eval judge by @scharissis in https://github.com/scharissis/polako/pull/588
* feat: health audits the repo's prompts with Claude Code's own recipe by @scharissis in https://github.com/scharissis/polako/pull/591
* feat: setup marks the gate label, and status scopes itself to it by @scharissis in https://github.com/scharissis/polako/pull/585 (closes #512)
* feat: status under a gate label keeps proposals and outside issues by @scharissis in https://github.com/scharissis/polako/pull/592 (closes #513)
* feat: status shows the last shift here, from run data by @scharissis in https://github.com/scharissis/polako/pull/593 (closes #514)
* feat: the design-plan skill, its contract tests and its eval case by @scharissis in https://github.com/scharissis/polako/pull/594 (closes #547)
* refactor: split the verb-neutral half out of work's preflight by @scharissis in https://github.com/scharissis/polako/pull/596 (closes #548)
* feat: status prices the ready queue and names park reasons by @scharissis in https://github.com/scharissis/polako/pull/597 (closes #515)
* feat: status shows issue age and model/effort labels from the listing by @scharissis in https://github.com/scharissis/polako/pull/598 (closes #516)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.32.0...v0.33.0

## [0.32.0]

### What's Changed
* refactor: rename docs/plans to docs/designs and -vision to -design by @scharissis in https://github.com/scharissis/polako/pull/561 (closes #554)
* fix: implement-issue omits ## Evidence for visible CLI output, grader over-asks by @scharissis in https://github.com/scharissis/polako/pull/568 (closes #460)
* fix: evals/run.sh can't write to its workspace when it sits inside --plugin-dir by @scharissis in https://github.com/scharissis/polako/pull/569 (closes #459)
* docs: retire docs/designs/unpark.md — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/570 (closes #559)
* refactor: one repo resolver for tidy, unpark and status configs by @scharissis in https://github.com/scharissis/polako/pull/571 (closes #562)
* refactor: one helper for origin's default branch, used at all four sites by @scharissis in https://github.com/scharissis/polako/pull/572 (closes #563)
* refactor: split drain's loop body and retire its funcDebt entry by @scharissis in https://github.com/scharissis/polako/pull/573 (closes #564)
* refactor: move runAttempt's outcome helpers out of issue.go by @scharissis in https://github.com/scharissis/polako/pull/574 (closes #565)
* refactor: drop the test-only permission-park reason wrappers by @scharissis in https://github.com/scharissis/polako/pull/575 (closes #566)
* test: move main_test.go's per-file unit tests into their own files by @scharissis in https://github.com/scharissis/polako/pull/576 (closes #567)
* fix: status prints one report on stdout, notes under the header by @scharissis in https://github.com/scharissis/polako/pull/577 (closes #508)
* fix: the plan footer parser accepts only a document path by @scharissis in https://github.com/scharissis/polako/pull/578 (closes #509)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.31.0...v0.32.0

## [0.31.0]

### What's Changed
* docs: retire docs/plans/visual-evidence.md — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/525 (closes #484)
* fix: unpark prints a named issue's reason whole and says what to run next by @scharissis in https://github.com/scharissis/polako/pull/526
* fix: unpark no longer opens with the proposed-issues notice by @scharissis in https://github.com/scharissis/polako/pull/527
* docs: plan for unpark to cover every park, not just permission ones by @scharissis in https://github.com/scharissis/polako/pull/528
* test: a guard so new tests can't land serial by @scharissis in https://github.com/scharissis/polako/pull/536 (closes #467)
* fix: eval timeline truncates long paths, judge fails ordering graders on it by @scharissis in https://github.com/scharissis/polako/pull/537 (closes #469)
* docs: retire docs/plans/setup.md — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/538 (closes #506)
* feat: every park comment names its category in a Park: footer by @scharissis in https://github.com/scharissis/polako/pull/539 (closes #530)
* fix: post thread comments through --body-file instead of inline text by @scharissis in https://github.com/scharissis/polako/pull/540 (closes #390)
* feat: unpark shows each parked issue's branch, PR and CI by @scharissis in https://github.com/scharissis/polako/pull/541 (closes #531)
* feat: unpark says what the next shift will do by @scharissis in https://github.com/scharissis/polako/pull/542 (closes #532)
* feat: unpark prints a next step for each park category by @scharissis in https://github.com/scharissis/polako/pull/543 (closes #533)
* docs: plan the design verb and the design-plan skill by @scharissis in https://github.com/scharissis/polako/pull/544
* docs: two runs with disjoint labels are the operator's trade by @scharissis in https://github.com/scharissis/polako/pull/504
* docs: retire docs/plans/permission-parks.md — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/555 (closes #522)
* feat: unpark reports unpushed local work when -dir is a checkout by @scharissis in https://github.com/scharissis/polako/pull/556 (closes #534)
* feat: status names each park's category from the thread by @scharissis in https://github.com/scharissis/polako/pull/557 (closes #535)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.30.0...v0.31.0

## [0.30.0]

### What's Changed
* docs: plan for a status report that kept up by @scharissis in https://github.com/scharissis/polako/pull/505
* refactor: one shutdown-context helper for dispatchVerb's cases by @scharissis in https://github.com/scharissis/polako/pull/517 (closes #477)
* feat: a permission park names its -add-tools entries on the thread by @scharissis in https://github.com/scharissis/polako/pull/518 (closes #432)
* feat: the exit summary ends with the -add-tools line to paste by @scharissis in https://github.com/scharissis/polako/pull/519 (closes #433)
* feat: polako unpark, the attended morning-after step for parks by @scharissis in https://github.com/scharissis/polako/pull/520 (closes #434)
* feat: status names the grant each parked issue is waiting on by @scharissis in https://github.com/scharissis/polako/pull/521 (closes #435)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.29.0...v0.30.0

## [0.29.0]

### What's Changed
* feat: re-arm -remote through the stream-json remote_control request by @scharissis in https://github.com/scharissis/polako/pull/501 (closes #471)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.28.0...v0.29.0

## [0.28.0]

### What's Changed
* feat: setup writes a marked polako block into CLAUDE.md and scaffolds docs by @scharissis in https://github.com/scharissis/polako/pull/490 (closes #417)
* fix: implement-issue stops when origin can't be fetched, doesn't work from a stale base by @scharissis in https://github.com/scharissis/polako/pull/493 (closes #420)
* feat: keep every refused tool call, with the part the CLI named by @scharissis in https://github.com/scharissis/polako/pull/495 (closes #430)
* feat: derive the -add-tools entry from a refusal by @scharissis in https://github.com/scharissis/polako/pull/496 (closes #431)
* fix: run the review gate's finder and verifier subagents in the foreground by @scharissis in https://github.com/scharissis/polako/pull/497 (closes #494)
* feat: setup flags uncovered build tools and leaky issue templates by @scharissis in https://github.com/scharissis/polako/pull/498 (closes #418)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.27.0...v0.28.0

## [0.27.0]

### What's Changed
* feat: setup -apply proposes .gitignore lines through one PR by @scharissis in https://github.com/scharissis/polako/pull/486 (closes #416)
* fix: a worked-around refusal blocks the clean-exit resume by @scharissis in https://github.com/scharissis/polako/pull/487 (closes #461)
* fix: a budget park pushes unpushed work and merges a stale resumed branch by @scharissis in https://github.com/scharissis/polako/pull/488 (closes #466)
* fix: the review gate confirms it's done via ListAgents, not a Skill call's return by @scharissis in https://github.com/scharissis/polako/pull/489 (closes #472)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.26.0...v0.27.0

## [0.26.0]

### What's Changed
* fix: make the review gate's blocking-call shape unmissable, add a polling-regression grader by @scharissis in https://github.com/scharissis/polako/pull/468 (closes #372)
* fix: describe failures, don't paste raw command output by @scharissis in https://github.com/scharissis/polako/pull/470 (closes #386)
* test: run the suite in parallel — t.Parallel() on 642 of 656 tests by @scharissis in https://github.com/scharissis/polako/pull/473 (closes #318)
* feat: -visual-evidence on work turns evidence capture off by @scharissis in https://github.com/scharissis/polako/pull/474 (closes #403)
* docs: retire docs/plans/update.md — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/475 (closes #452)
* docs: record probes 1, 2 and 7 in the visual-evidence plan by @scharissis in https://github.com/scharissis/polako/pull/476
* fix: range the review gate's post-fix audit instead of reading whole history by @scharissis in https://github.com/scharissis/polako/pull/478 (closes #464)
* feat: polako setup, a read-only readiness report by @scharissis in https://github.com/scharissis/polako/pull/479 (closes #413)
* feat: capture a visual change as after shots from the dev server by @scharissis in https://github.com/scharissis/polako/pull/480 (closes #404)
* feat: setup -apply creates missing labels, asking first by @scharissis in https://github.com/scharissis/polako/pull/481 (closes #415)
* feat: before shots, so Evidence shows the change by @scharissis in https://github.com/scharissis/polako/pull/482 (closes #405)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.25.0...v0.26.0

## [0.25.0]

### What's Changed
* docs: record answers to visual-evidence probes 3 to 6 by @scharissis in https://github.com/scharissis/polako/pull/454
* fix: a fetch auth failure no longer stops the shift, and a park after it leads with the real cause by @scharissis in https://github.com/scharissis/polako/pull/456 (closes #425)
* docs: name all seven verbs in the README, demo and docs by @scharissis in https://github.com/scharissis/polako/pull/455
* docs: retire docs/plans/tiered-orchestration.md — every issue it proposed is closed by @scharissis in https://github.com/scharissis/polako/pull/457 (closes #428)
* fix: review diff dumps no longer strand a merged issue's worktree by @scharissis in https://github.com/scharissis/polako/pull/458
* feat: evidence images get a channel, the polako-evidence ref by @scharissis in https://github.com/scharissis/polako/pull/462 (closes #402)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.24.0...v0.25.0

## [0.24.0]

### What's Changed
* docs: plan for permission parks that name their fix by @scharissis in https://github.com/scharissis/polako/pull/427
* test: a visual-change eval case with a page to shoot by @scharissis in https://github.com/scharissis/polako/pull/436 (closes #401)
* refactor: one label table and a label-exists lookup by @scharissis in https://github.com/scharissis/polako/pull/437 (closes #412)
* docs: plan for polako update by @scharissis in https://github.com/scharissis/polako/pull/438
* feat: work refuses a -label the repo doesn't have by @scharissis in https://github.com/scharissis/polako/pull/445 (closes #414)
* feat: polako update, the plugin then a go-installed binary by @scharissis in https://github.com/scharissis/polako/pull/446 (closes #440)
* feat: work and status say when a newer release is published by @scharissis in https://github.com/scharissis/polako/pull/447 (closes #441)
* feat: releases attach a checksums.txt for the five binaries by @scharissis in https://github.com/scharissis/polako/pull/448 (closes #442)
* feat: polako update replaces a release binary, checksum-verified by @scharissis in https://github.com/scharissis/polako/pull/449 (closes #443)
* docs: install page leads with install, then polako update by @scharissis in https://github.com/scharissis/polako/pull/450 (closes #444)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.23.0...v0.24.0

## [0.23.0]

### What's Changed
* fix: park a remediation that finishes without pushing by @scharissis in https://github.com/scharissis/polako/pull/382 (closes #381)
* docs: retire docs/plans/model-and-effort.md by @scharissis in https://github.com/scharissis/polako/pull/391 (closes #380)
* docs: assess tiered orchestration and draft the size-routing plan by @scharissis in https://github.com/scharissis/polako/pull/392
* docs: plan visual evidence in PRs by @scharissis in https://github.com/scharissis/polako/pull/398
* fix: run CI daily so an overdue release surfaces on main, not the next PR by @scharissis in https://github.com/scharissis/polako/pull/397 (closes #387)
* fix: point a remediation park's resume hint at the run that gave up by @scharissis in https://github.com/scharissis/polako/pull/406 (closes #388)
* fix: split "backlog cleared" from "nothing left to work, parked" by @scharissis in https://github.com/scharissis/polako/pull/407 (closes #389)
* docs: re-run a parked issue on a stronger tier with a label by @scharissis in https://github.com/scharissis/polako/pull/408 (closes #396)
* docs: draft the setup-verb plan by @scharissis in https://github.com/scharissis/polako/pull/409
* feat: .polako-evidence doesn't count as left work by @scharissis in https://github.com/scharissis/polako/pull/410 (closes #400)
* refactor: move the model and effort flags out of parseFlags by @scharissis in https://github.com/scharissis/polako/pull/419 (closes #394)
* fix: stop the shift when origin can't be fetched by @scharissis in https://github.com/scharissis/polako/pull/421
* feat: clearer plan and health reports — what was filed, what it costs, where to curate by @scharissis in https://github.com/scharissis/polako/pull/422
* feat: -model-by-size, the model twin of -effort-by-size by @scharissis in https://github.com/scharissis/polako/pull/423 (closes #395)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.22.0...v0.23.0

## [0.22.0]

### What's Changed
* docs: write the model and effort precedence down, unblock the ledger by @scharissis in https://github.com/scharissis/polako/pull/377 (closes #365)
* feat: effort by size, from the Estimate line by @scharissis in https://github.com/scharissis/polako/pull/374 (closes #366)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.21.1...v0.22.0

## [0.21.1]

### What's Changed
* feat: an epic's model and effort labels reach its children by @scharissis in https://github.com/scharissis/polako/pull/373 (closes #364)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.21.0...v0.21.1

## [0.21.0]

### What's Changed
* fix: -max-issues kills the Nth create in flight, so N files N-1 by @scharissis in https://github.com/scharissis/polako/pull/350 (closes #340)
* docs: plan-backlog's gh ceiling no longer rests on a false claim by @scharissis in https://github.com/scharissis/polako/pull/351 (closes #341)
* refactor: move record loading and window resolution out of stats.go by @scharissis in https://github.com/scharissis/polako/pull/352 (closes #343)
* refactor: split the stats renderer and format helpers out of stats.go by @scharissis in https://github.com/scharissis/polako/pull/353 (closes #344)
* refactor: split dispatchClaude into setup, watchdogs, scan and verdict by @scharissis in https://github.com/scharissis/polako/pull/354 (closes #345)
* fix: give a permission park concrete, path-safe remediation steps by @scharissis in https://github.com/scharissis/polako/pull/355
* refactor: planRecord and healthRecord share one embedded base by @scharissis in https://github.com/scharissis/polako/pull/356 (closes #347)
* docs: plan how a run's model and effort are chosen, and what the default is by @scharissis in https://github.com/scharissis/polako/pull/357
* refactor: plan and health share one intake options struct and config builder by @scharissis in https://github.com/scharissis/polako/pull/359 (closes #348)
* refactor: plan and health share one preflight and one exit path by @scharissis in https://github.com/scharissis/polako/pull/367 (closes #349)
* fix: tidy's skip message names the worktree path, PR and fix command by @scharissis in https://github.com/scharissis/polako/pull/368 (closes #358)
* feat: -effort on work, plan and health, recorded by @scharissis in https://github.com/scharissis/polako/pull/369 (closes #361)
* feat: a policy seam, and the remediation model and effort flags by @scharissis in https://github.com/scharissis/polako/pull/370 (closes #362)
* feat: model: and effort: labels on an issue by @scharissis in https://github.com/scharissis/polako/pull/371 (closes #363)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.20.0...v0.21.0

## [0.20.0]

### What's Changed
* docs: add the polako loop infographic to the README by @scharissis in https://github.com/scharissis/polako/pull/317
* docs: record why the frozen CI build cache stays frozen by @scharissis in https://github.com/scharissis/polako/pull/315
* feat: the review gate can be cheaper than "medium" on a small diff by @scharissis in https://github.com/scharissis/polako/pull/319 (closes #255)
* docs: add VISION.md and the plan-conventions plan by @scharissis in https://github.com/scharissis/polako/pull/320
* feat: default -max-issue-time to 45m instead of unbounded by @scharissis in https://github.com/scharissis/polako/pull/328 (closes #256)
* feat: stats -by reason by @scharissis in https://github.com/scharissis/polako/pull/329 (closes #257)
* test: share one git fixture across upstream() callers by @scharissis in https://github.com/scharissis/polako/pull/330 (closes #316)
* feat: skill-change runs let the eval suite run itself by @scharissis in https://github.com/scharissis/polako/pull/331 (closes #311)
* docs: fold every plan document into one docs/plans/ directory by @scharissis in https://github.com/scharissis/polako/pull/332 (closes #322)
* feat: parse the plan footer out of an issue body by @scharissis in https://github.com/scharissis/polako/pull/333 (closes #323)
* feat: status gains a plans section derived from issue footers by @scharissis in https://github.com/scharissis/polako/pull/334 (closes #324)
* feat: a closed epic files a retire issue for its plan document by @scharissis in https://github.com/scharissis/polako/pull/335 (closes #325)
* docs: the plan-document convention travels with plan-backlog by @scharissis in https://github.com/scharissis/polako/pull/336 (closes #326)
* docs: triage the surviving plan documents by @scharissis in https://github.com/scharissis/polako/pull/337 (closes #327)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.19.1...v0.20.0

## [0.19.1]

### What's Changed
* feat: a title convention for plan-backlog and review-health by @scharissis in https://github.com/scharissis/polako/pull/308 (closes #292)
* fix: cap the batch milestone title on characters, not words by @scharissis in https://github.com/scharissis/polako/pull/309 (closes #293)
* docs: settle #227's open questions — resumed-run cost is per process by @scharissis in https://github.com/scharissis/polako/pull/310 (closes #258)
* docs: the first eval run was two findings short of green, not one by @scharissis in https://github.com/scharissis/polako/pull/312


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.19.0...v0.19.1

## [0.19.0]

### What's Changed
* test: a line budget for the docs, so terser stays terser by @scharissis in https://github.com/scharissis/polako/pull/297 (closes #282)
* docs: cut the README from 445 to 312 lines by @scharissis in https://github.com/scharissis/polako/pull/298 (closes #283)
* docs: reference.md argues where it should state — tighten the flag table and the verb sections by @scharissis in https://github.com/scharissis/polako/pull/300 (closes #284)
* docs: give behaviour.md sections, cover plan and health by @scharissis in https://github.com/scharissis/polako/pull/301 (closes #285)
* docs: cover plan and health in security.md by @scharissis in https://github.com/scharissis/polako/pull/302 (closes #286)
* docs: run-data.md is 702 lines — keep the sample reports, cut the argument by @scharissis in https://github.com/scharissis/polako/pull/303 (closes #287)
* docs: the same plain-English pass over install.md, hardening.md and releasing.md by @scharissis in https://github.com/scharissis/polako/pull/304 (closes #288)
* docs: add GitHub About text block, fix drifted tagline copies by @scharissis in https://github.com/scharissis/polako/pull/305 (closes #289)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.18.0...v0.19.0

## [0.18.0]

### What's Changed
* feat: refuse to start when the installed skill is behind the binary by @scharissis in https://github.com/scharissis/polako/pull/276 (closes #254)
* feat: a fourth ending — close an issue that needs no code change by @scharissis in https://github.com/scharissis/polako/pull/277 (closes #210)
* fix: name Read as the way to test PLAN.md existence in implement-issue by @scharissis in https://github.com/scharissis/polako/pull/278 (closes #275)
* docs: write the plain-English house-style rule down in CLAUDE.md by @scharissis in https://github.com/scharissis/polako/pull/279 (closes #271)
* feat: implement-issue writes a PR body and question a human can read in a minute by @scharissis in https://github.com/scharissis/polako/pull/280 (closes #272)
* feat: house style and body-length budgets for plan-backlog and review-health by @scharissis in https://github.com/scharissis/polako/pull/290 (closes #273)
* docs: rewrite CLAUDE.md invariants and conventions in house style by @scharissis in https://github.com/scharissis/polako/pull/294 (closes #274)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.17.0...v0.18.0

## [0.17.0]

### What's Changed
* feat: scripts/health.sh — measure the shape of the codebase before gating it by @scharissis in https://github.com/scharissis/polako/pull/253 (closes #148)
* test: size budgets that fail CI, with an allowlist that only shrinks by @scharissis in https://github.com/scharissis/polako/pull/259 (closes #149)
* refactor: split main.go along the seams the test files already name by @scharissis in https://github.com/scharissis/polako/pull/260 (closes #150)
* refactor: extract processIssue's phases into named helpers by @scharissis in https://github.com/scharissis/polako/pull/261 (closes #151)
* docs: comments have an expiry — the convention, and a pass over the densest regions by @scharissis in https://github.com/scharissis/polako/pull/262 (closes #152)
* feat: review-health — a skill that audits any repo and files proposed issues by @scharissis in https://github.com/scharissis/polako/pull/263 (closes #153)
* feat: accretion check at the implement-issue review gate by @scharissis in https://github.com/scharissis/polako/pull/264 (closes #154)
* feat: the drain reclaims as it goes — the sweep at shift start and after each merge by @scharissis in https://github.com/scharissis/polako/pull/265 (closes #162)
* feat: worktrees live in the checkout, at .worktrees/issue-N by @scharissis in https://github.com/scharissis/polako/pull/266 (closes #163)
* feat: polako health — the periodic remediation pass, on any repo it works by @scharissis in https://github.com/scharissis/polako/pull/267 (closes #164)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.16.0...v0.17.0

## [0.16.0]

### What's Changed
* fix: worktree cleanup resolves the path instead of guessing it by @scharissis in https://github.com/scharissis/polako/pull/243 (closes #159)
* docs: investigate suspected token overspending, draft the tickets by @scharissis in https://github.com/scharissis/polako/pull/246 (closes #239)
* feat: wait out the usage gate instead of stopping the shift by @scharissis in https://github.com/scharissis/polako/pull/247 (closes #245)
* fix: name the skill and args in a Skill tool-detail line by @scharissis in https://github.com/scharissis/polako/pull/248 (closes #213)
* feat: stage narration — a run says which phase it is in by @scharissis in https://github.com/scharissis/polako/pull/249 (closes #214)
* feat: the heartbeat — a quiet "still working" line so a long phase is not silence by @scharissis in https://github.com/scharissis/polako/pull/250 (closes #215)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.15.0...v0.16.0

## [0.15.0]

### What's Changed
* fix: the review gate names the worktree, not just the branch by @scharissis in https://github.com/scharissis/polako/pull/231 (closes #219)
* fix: narrate one session-started/finished per run, not per dequeued prompt by @scharissis in https://github.com/scharissis/polako/pull/232 (closes #224)
* chore: SHA-pin the actions, add Dependabot, and turn on the free GitHub security checks by @scharissis in https://github.com/scharissis/polako/pull/233
* fix: scale the review gate's level to the diff size by @scharissis in https://github.com/scharissis/polako/pull/234 (closes #225)
* fix: sum the per-turn fields across a run's result events by @scharissis in https://github.com/scharissis/polako/pull/235 (closes #227)
* fix: name the resumable session when a limit wait is interrupted by @scharissis in https://github.com/scharissis/polako/pull/236 (closes #218)
* feat: polako plan skeleton — dispatch, flags, preflight, probes, -dry-run by @scharissis in https://github.com/scharissis/polako/pull/237 (closes #102)
* feat: polako plan runs the skill, with the label pass and the issue cap by @scharissis in https://github.com/scharissis/polako/pull/238 (closes #103)
* feat: the plan record and the proposed notify event by @scharissis in https://github.com/scharissis/polako/pull/240 (closes #104)
* feat: the pricing line — history prices the plan report by @scharissis in https://github.com/scharissis/polako/pull/241 (closes #105)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.14.0...v0.15.0

## [0.14.0]

### What's Changed
* fix: latch permissionRefused on a refused tool_result, not just prose by @scharissis in https://github.com/scharissis/polako/pull/223 (closes #209)
* feat: give the review gate a resume point by @scharissis in https://github.com/scharissis/polako/pull/226 (closes #216)
* fix: give the one-turn wait a polling floor by @scharissis in https://github.com/scharissis/polako/pull/228 (closes #217)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.13.0...v0.14.0

## [0.13.0]

### What's Changed
* fix: plan-backlog declares the dependency order it works out by @scharissis in https://github.com/scharissis/polako/pull/206 (closes #178)
* fix: implement-issue stops on an open blocker before creating anything by @scharissis in https://github.com/scharissis/polako/pull/207 (closes #180)
* feat: the usage probe — the plan's own limits, read free and fail-soft by @scharissis in https://github.com/scharissis/polako/pull/208 (closes #138)
* feat: the usage gate — stop a shift before it eats the week by @scharissis in https://github.com/scharissis/polako/pull/211 (closes #139)
* feat: stats windows, and what an issue costs the plan by @scharissis in https://github.com/scharissis/polako/pull/220 (closes #140)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.12.3...v0.13.0

## [0.12.3]

### What's Changed
* fix: eval stand-in gh no longer crashes on 'issue view' without issue.json by @scharissis in https://github.com/scharissis/polako/pull/201 (closes #130)
* fix: check.sh gofmt-checks every nested worktree, and CI cannot see it by @scharissis in https://github.com/scharissis/polako/pull/202 (closes #160)
* feat: polako tidy — reclaim the worktrees and branches of finished issues by @scharissis in https://github.com/scharissis/polako/pull/203 (closes #161)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.12.2...v0.12.3

## [0.12.2]

### What's Changed
* fix: the exit summary names the epics this shift finished by @scharissis in https://github.com/scharissis/polako/pull/188 (closes #169)
* fix: a finished epic gets one comment on its own thread, once by @scharissis in https://github.com/scharissis/polako/pull/189 (closes #170)
* fix: notify fires when an epic's last child closes by @scharissis in https://github.com/scharissis/polako/pull/191 (closes #171)
* chore: resumed_from is the resume target, not a session chain by @scharissis in https://github.com/scharissis/polako/pull/192 (closes #172)
* test: fail when a shipping fix sits unreleased for a day by @scharissis in https://github.com/scharissis/polako/pull/193 (closes #181)
* chore(docs): updated demo by @scharissis in https://github.com/scharissis/polako/pull/194
* fix: name the tool-grant remedy when a mid-run permission ask parks an issue by @scharissis in https://github.com/scharissis/polako/pull/195 (closes #182)
* fix: name the installed plugin id in the version-skew remedy by @scharissis in https://github.com/scharissis/polako/pull/196 (closes #190)
* feat: polako closes a finished epic itself, and says so on the thread by @scharissis in https://github.com/scharissis/polako/pull/198 (closes #197)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.12.1...v0.12.2

## [0.12.1]

### What's Changed
* feat: release notes become GitHub's linked notes, annotated with closed issues by @scharissis in https://github.com/scharissis/polako/pull/184 (closes #137, #166)
* fix: queue blockedBy so an unmerged prerequisite is never invisible by @scharissis in https://github.com/scharissis/polako/pull/185 (closes #179)


**Full Changelog**: https://github.com/scharissis/polako/compare/v0.12.0...v0.12.1

## [0.12.0]

### Added

- PR bodies show the change, not just describe it

### Fixed

- code review -- add finished to the JSON rollup, correct a stale doc comment
- read the sub-issue rollup's completed count in status
- code review -- everProgressed missed the clean-exit resume arm
- progressed() required an assistant event, not evidence of work
- code review — word-boundary matching, drop dead field, dedupe park tail
- a park no longer throws away the run's own account of why it stopped
- second review pass — anchor the gate's git log, fix wording gaps
- code review — gh pr create needs --head, and other cwd assumptions
- Phase 1 never says cd, and the escape hatch reaches it
- code review — resolve Evidence's mermaid contradiction, loosen the grader, sync the PR template
- name the branch-from-origin shortcut as not a substitute for the ff-only refresh
- code review — scope the gh-surface claim to today, lock it with a test
- plan-backlog closes its gh surface, so a run can't improvise gh label list

### Changed

- cover a resume crash-loop that never does real work
- document the permission_refused park category
- cover the permission-refusal park path and the retired sentence

## [0.11.0]

### Added

- stats -json — a typed summary both renderers read
- status -json — the snapshot as one machine-readable document
- a settings block instead of a startup essay
- timestamps everywhere, worn quietly — a dim time-only TTY gutter
- run the suite by hand, without the gated plugin eval command
- declare severity at every narration call site the old table matched
- typed severity in the narration styler
- one presentation layer — a report renderer status, stats and work share

### Fixed

- code review — pointer ReviewsMedian, shared span/token-split math, dead field, HTML cards from summary
- code review — dedupe nonNilSlice, cover the undetailed-PR cap in JSON, actionable encode error
- code review — honest preflightPairs doc comment, gating regression test
- code review — stampKind enum, shared dim(), honest -log-off doc
- code review — narrate() sink parity, section rationale, index coupling
- code review — narration colour, attention markers, naming collision
- gitignore the skill's PLAN.md and PR_BODY.md scratch files

### Changed

- correct the eval invocation against the CLI's own help
- bound the fake-CLI warm-up exec
- warm the fake CLI so a timed test does not race its first exec
- name the macOS trust store and the auth hosts the allowlist needs
- pin the environment a dispatched claude child inherits
- a hardening guide for putting an egress firewall around a shift

## [0.10.1]

**Operator impact:** `-remote` never worked and now says so. No `claude` CLI
registers headless runs with Remote Control — the current one accepts
`--remote-control` under `-p`, runs a normal session and never starts the
remote bridge — so no run has ever appeared in a session list, whatever
startup claimed. polako now passes no such flag at all, and the shift-start
line says registration is unavailable instead of promising it. Nothing about a
shift leaves the machine by this path, and nothing ever did; `-post-summary`
is once again the only outward path, and it stays off by default. If you set
`-remote=false` to keep runs local, that is now the default behaviour and the
flag only silences one startup line.

### Fixed

- `-remote` no longer puts `--remote-control` or a session name on any
  `claude` invocation. The flag stays accepted, documented and on by default,
  so a later release has one place to pass it again once a supporting CLI
  ships — an upgrade you would choose, not a change that arrives on its own.
- The shift-start line states that headless runs cannot be registered and stay
  unwatched, in place of the claim that each one is watchable from
  claude.ai/code.

### Removed

- The rejection-and-redispatch machinery behind the flag, which the CLI's
  actual behaviour made unreachable: a refusal that never comes cannot be
  detected, and the fallback line it guarded never fired.

## [0.10.0]

**Operator impact:** the terminal goes quiet and a new local file appears. A
run now shows on the terminal as milestones only — session started, finished
with its cost, PR opened and merged, parks, the summary — while the full
`[claude]` event stream, the claude process's stderr and every milestone go
to one log file per shift under `~/.polako/logs`, on by default. That file is
the second write-only local artifact beside the run data, and the one that
holds transcript text; it never leaves the machine and nothing reads it back.
Anything that greps the live stderr stream for `[claude] →` lines should read
the shift log instead. Piped stderr keeps its timestamps; a TTY drops them
and gains colour.

### Added

- One log file per shift under `~/.polako/logs` (`-log <dir>` moves it,
  `-log off` disables it), holding everything the shift narrates: milestones,
  the full claude event stream, and the claude process's stderr as
  `[claude stderr]` lines — previously passed through raw and unattributed.
- `-verbose`: mirror the full event stream to the terminal as well, for
  watching a shift work rather than glancing at it.
- Colour on a capable TTY, one colour per whole line, honouring `NO_COLOR`
  and `TERM=dumb`; Windows stays plain. Pipes and redirects see the same
  plain, timestamped lines as before.
- A crashed run's last stderr lines are surfaced beside the error milestone,
  since for a crash they are often the only cause on record.

## [0.9.0]

**Operator impact:** two changes to what an unattended run does. `polako work`
now refuses to start on a public repository unless the queue is gated with
`-label` or the new `-ungated` flag consents to the open backlog — a drain
that ran there yesterday stops today, on purpose. And a run that exits cleanly
but leaves uncommitted work or an unpushed branch behind is now resumed to
finish the job, where it used to be parked for a human to unpick.

### Added

- `-ungated`: work a public repository without a `-label` gate. Without one or
  the other, `polako work` refuses to start there, because anyone who can open
  an issue can feed an unattended agent's queue — the Security section's
  standing advice, enforced on the one repository shape where the risk is
  structural rather than a judgement call. A `-dry-run` may still look.
- A clean exit that left work on disk is resumed to finish the job instead of
  parked unread, and such a resume is recorded in the run data under its own
  reason, so `stats` can tell it apart from a crash recovery.
- A park now says what the run left on disk — branch, commits, uncommitted
  files — instead of only that it produced nothing.
- `polako stats -html` writes the report as one self-contained HTML file that
  fetches nothing when opened.
- The release workflows open their PRs as you when a `RELEASE_TOKEN` secret is
  set, so those PRs run CI without the bot-PR approval click.

### Fixed

- The skill's own plan file no longer counts as work a run left behind, so a
  run that planned and then found nothing to do exits clean rather than
  looking interrupted.
- The operator's local worktree path stays off the issue thread when a run
  reports where it stopped.
- The skill is told it gets one turn, so it waits out slow work in that turn
  instead of deferring it to a next one that never comes.
- The CI smoke run clones the way `claude` itself does, and says more when it
  cannot.

### Changed

- The repository is public. Installing needs no access grant and no
  `GOPRIVATE` any more; the README's Install and Access sections say so, and
  the `-ungated` gate above is the flip side of the same coin.

## [0.8.0]

### Added

- automate the release pipeline between the two human gates
- register each run with Remote Control, on by default
- name the session in the progress log and beside a park
- list individual runs in stats with -runs

### Fixed

- catch the refusal that never exits, and bound the stderr wait

### Changed

- name Remote Control as the second thing that leaves the machine
- fix the anchor, the column claim and the park sample in the -runs section
- document -runs and the claude --resume recipe

## [0.7.0]

### Added

- `polako status`: one snapshot of where the backlog stands, derived
  from GitHub. The queue in the order `polako work` would take it, what is waiting on
  an answer and how long its thread has been quiet, what is parked, and every
  open PR on an `issue-N` branch with its mergeable, checks and review state —
  closing with a `needs you:` line naming only the things a person has to move.
  It takes `-repo`, `-dir`, `-label`, `-branch-prefix` and `-strict-order`, and
  honours the same environment defaults, so it can be scoped exactly as the
  shift it describes is — and it names on its header line whatever narrowed or
  reordered the snapshot, since a flag left in a profile is otherwise invisible.
  `-repo owner/name` means it needs no checkout at all: any machine with `gh`
  authenticated for the repository gets the same answer.

  It reports state, not liveness — it never asks whether a shift is running and
  says the same thing either way, which is what makes it useful about a shift
  running on another machine. Every call it makes is a read, using the same `gh`
  subcommands polako re-derives its state with; a test asserts the list of
  calls rather than merely checking that nothing changed. It opens no run-data
  file, so telemetry stays write-only outside `stats`, and it prints no issue,
  PR or comment text.

  **Operator impact:** none on what a shift does. The subcommand is new, purely
  additive, and mutates nothing.

- Run data says which shift produced it. Every process generates a random
  8-character id at startup, stamps it into every record it writes as `shift`,
  and prints it once beside the "recording run data in …" line with the exact
  `stats` invocation that reports on it. `polako stats` gains `-shift
  <id>` — with `last` meaning whichever shift wrote the newest record in scope,
  so it composes with `-repo` and `-since` — and `-by shift` alongside the
  existing groupings. That makes "what did the shift I left running overnight
  do?" and "what has the one running right now spent?" exact questions, which
  a `-since` window cannot answer once two shifts overlap or run back to back.
  The field is additive: older files still load, and their records group and
  filter as `(none)`. Nothing reads the id back — telemetry stays write-only.

- The skill half has coverage. `repo_test.go` now asserts the promises the
  supervisor actually depends on — that PLAN.md is written before
  implementation, that the `awaiting-answer` label command is spelled the one
  way `issueLabelTools` grants it, that the branch name matches the
  `-branch-prefix` default, and that the PR body keeps its four sections and its
  closing line. Those run free on every CI platform. Alongside them, `evals/`
  holds four `claude plugin eval` cases that drive real plan-to-PR runs against
  a scratch repo and a stand-in `gh`, and grade what they leave behind. The
  eval suite is opt-in and deliberately outside `check.sh` and CI — it is the
  one place this repo accepts a non-hermetic test — and it has not yet had a
  green run; `evals/README.md` says what to expect first time.

- `-dry-run`: resolve the next issue, print the exact `claude` invocation it
  would get, and exit. The queue is resolved the way a real shift resolves it —
  `-skip`, `needs-human`, and the preference for an issue waiting on an answer
  when nothing else is ready — and an issue whose branch already carries a PR is
  reported as the PR it would wait on rather than a run it would not make.
  Nothing is run and nothing is written: every GitHub call is a read, no label
  is declared, and run-data recording is forced off so a `POLAKO_METRICS`
  in the environment cannot leave a record of a run that never happened. The
  invocation goes to stdout and the narration to stderr, so it can be piped
  somewhere and pasted. It is an action rather than a preference, so — like
  `-version`, and unlike every other flag — it takes no default from the
  environment: a `POLAKO_DRY_RUN` left in a profile would turn every
  later shift into a successful exit that worked nothing.

- **Operator impact:** `-notify <command>` runs a command of your choosing
  whenever polako needs a human — an issue parked, an issue blocked on an
  answer, the backlog cleared, or the shift stopping early on a fatal error or a
  spent `-max-session-cost`. Off unless asked for. It exists for the states that
  are otherwise silent: polako handles a parked or blocked issue by working
  the queue behind it, so the only trace is a label on a thread nobody is
  watching until morning. Context arrives in `POLAKO_NOTIFY_EVENT`,
  `_ISSUE`, `_REPO` and `_REASON` — numbers, identifiers and this program's own
  words, never issue or PR text. The command is run directly rather than through
  a shell (put a pipeline in a script), a failing or hanging hook is logged and
  never ends a shift, and a `-notify` naming a program that is not on `PATH` is
  refused at startup rather than at the first notification hours later.

- **Operator impact:** three caps on what a shift may spend, all off by default
  so nothing changes for a shift that sets none. `-max-cost` parks an issue
  once this shift's runs on it have cost that many dollars; `-max-issue-time`
  parks it once those runs have taken that much *run time*, killing the run in
  flight when the limit lands mid-run; `-max-session-cost` ends the shift
  cleanly, between issues, once its runs have cost that much. `-max-issue-time`
  is what `-stall` cannot stand in for: that watchdog kills a run that has gone
  silent, and an agent looping productively but uselessly for three hours emits
  events the whole way through. The two per-issue caps read the tally of every
  run dispatched for the issue — the first attempt, its resumes, the re-run
  that folds an answer in, and any conflict, CI or review remediation against
  its PR. They gate work about to be dispatched and never work already done, so
  a run that overspends but opens a PR is left to be merged rather than parked.
  Caps in force are named at startup, since the environment can set any flag.
  One honest limitation: a run that crashed, stalled or was interrupted never
  reported a cost, so a cap is a ceiling on what was observed.

### Changed

- **Operator impact — the tool is now `polako`, and the CLI takes a verb.**
  The module path, binary, plugin, release-tag prefix, environment namespace
  (`POLAKO_<FLAG>`, `POLAKO_NOTIFY_*`) and run-data directory
  (`~/.polako/metrics` — move existing records with one `mv`) all take the
  new name, and the old spellings are gone rather than aliased: this tool
  currently has no users but its author, so nothing keeps a compatibility
  surface alive. A bare `polako` prints the verb table instead of starting
  an unattended agent loop — starting one now takes the word `work` — and
  `status` and `stats` are verbs of the same binary, with `polako drain`
  answered by a usage error that names the verb that replaced it. The
  `drained` notify event is now `cleared`, records carry `polako_version`
  where they carried `drain_version`, and the `issue-N` branch naming
  contract is deliberately unchanged: branches are named for issues, not
  for the tool.

- The README now documents `claude --plugin-dir` — with a `-claude` wrapper
  script, since there is no pass-through for extra `claude` arguments — as the
  way to run both halves from a working tree. It used to say a local
  marketplace developed against `main`, which cannot work: the marketplace
  entry is a `github` source pinned to a `ref`, so adding the clone still
  installs the tagged release and the tree is never read.

- **Operator impact:** a wait on `awaiting-answer` now ends when a *person*
  comments, not when the comment count goes up. Whether an issue is blocked was
  already the label's job; when the wait ends was still any new comment, so CI, a
  linked-PR notice or a stale-bot nudge each cost a full Claude run to discover
  that the thread was as blocked as before. GitHub Apps are now read and skipped,
  and the log says so — `still awaiting a reply (2 new comment(s), none of them
  from a person)` — rather than repeating "still awaiting a reply" while GitHub
  plainly shows new comments. Comments from the account polako authenticates
  as are deliberately *not* skipped: on most setups that is the operator's own
  account, so skipping them would swallow the answer and wait forever, and
  nothing polako writes can end a wait in any case. Deciding this needs an
  author type, which `gh issue view --json comments` does not carry — its author
  payload is a login and nothing else — so the thread is now read through `gh
  api`. No new permission: the same read access polako already needed.

- The exit summary now prices the shift and each issue in it, and says when
  runs that reported no cost make the total an undercount. Dollars appear only
  when this shift spent some, so a shift that only waited on a PR an earlier
  process opened prints the line it always printed.

- **Operator impact:** an issue labelled `awaiting-answer` no longer holds up
  the queue behind it. Polako puts it down and works the next issue, the way
  it already advances past a parked one, and picks it back up when the reply
  lands and nothing else is left — or straight away once the label is removed by
  hand. Only one issue is ever in flight, so two runs still cannot collide. What
  this does weaken is the base a put-down issue resumes from: it keeps the
  worktree its first run created, so merges that landed while it waited are not
  under it. A textual clash with one of those is rebased automatically as a
  `CONFLICTING` PR; a semantic one is not. `-strict-order` restores the old
  behaviour in full. Two smaller consequences: `-once` now exits on a question
  as it does on a merge or a park, and a shift that ends with issues still
  waiting names them in its summary. A restarted shift cannot know whether a
  reply arrived while it was down, so it spends one run per already-flagged
  issue finding out; the skill re-reads the thread and stops again without
  re-asking when it has not.
- **Operator impact:** a run that stops to ask a question now labels the issue
  `awaiting-answer`, and the supervisor waits on that label instead of on the
  issue's comment count rising across the run. A comment from CI, a bot, a
  linked-PR notice or a passer-by is no longer read as a question, so polako
  no longer waits indefinitely for a reply nobody knew was expected — and the
  blocked state is visible on GitHub rather than only in the terminal. The label
  is declared at startup if the repository does not have it, so nothing needs
  setting up first; a run may add and remove labels only on the issue it was
  dispatched for. The label is read before the run as well as after, so a run
  that dies on its way to folding your answer in is resumed rather than waited
  on a second time for a reply you already gave; parking an issue clears the
  label too, since what it waits on then is a decision, not a reply.

### Added

- **Operator impact:** requesting changes on an open PR now dispatches a
  remediation run, the way a merge conflict and a red build already did. The
  supervisor reads the PR's reviews each poll; on a request for changes it sends
  a run that reads the review bodies and the comments left on individual lines of
  the diff, makes the changes, gets the suite passing and pushes — then goes back
  to waiting, because the re-review is yours. It may not dismiss or resolve the
  review, and still may not merge. Before this, asking for changes was invisible:
  polako logged "still open" every poll until somebody re-ran the skill by
  hand. Whether a review has been answered is derived from GitHub rather than
  remembered, so a restarted shift agrees with the one that dispatched the run: a
  review is outstanding until the branch carries a commit newer than it. That
  makes a rebase read as an answer — including one the conflict remediation
  performs — so a conflicting PR with a review open on it comes back for a fresh
  look rather than being reworked against a diff that no longer exists. The
  reviews themselves are the authority rather than GitHub's summary
  `reviewDecision`, which is empty on any repository whose branch protection does
  not require a review, so this works on the repositories most people have. One
  run per review, bounded by `-retries`; a run that finishes without moving the
  branch parks the issue rather than looping. These runs record `review` as their
  reason, so `polako stats` tells them apart from the other two. The
  allowlist gains one entry, minted per run and pinned to the one PR being fixed
  — `Bash(gh api repos/OWNER/REPO/pulls/N/comments:*)` — because gh has no `pr`
  subcommand that prints line comments; `gh api` is not granted wholesale.
- **Operator impact:** a red CI check on an open PR is now repaired the way a
  merge conflict already was. The supervisor reads the PR's check rollup each
  poll, and on a failure dispatches a run that reads the failing job logs, fixes
  the cause, re-runs the suite locally and pushes. It waits while any check is
  still running, and treats only conclusions a code change can fix as failures:
  `NEUTRAL` and `SKIPPED` are green, and a check stopped on a person
  (`CANCELLED`, or a deployment gate at `ACTION_REQUIRED`/`WAITING`) is reported
  as `needs a human` — not dispatched at, and not counted as still running,
  which would hide a real failure beside it. One run per observed failure,
  bounded by `-retries`; a run that
  finishes without moving the branch parks the issue rather than looping. Before
  this, a failing check was invisible: polako logged "still open" every poll,
  forever. These runs record `checks` as their reason, so `polako stats`
  tells them apart from conflict remediations. The allowlist gains three
  read-only entries the diagnosis needs — `gh pr checks`, `gh run list` and
  `gh run view`; `gh run` is still not granted wholesale, since that carries
  `rerun`, `cancel` and `delete`.
- `-strict-order`, which keeps the queue in strict ascending order: an issue
  awaiting an answer blocks every issue behind it until you reply.
- `scripts/smoke.sh` (and `smoke.ps1`), run between tagging and publishing:
  checks the tags, the published release and its five binaries, the changelog
  section against the release body, `go install ...@vX.Y.Z`, and the plugin
  installing with the `ref` moved — everything CI cannot reach because it needs
  the network, `gh` and a real `claude`. It installs into a throwaway
  `CLAUDE_CONFIG_DIR`, so it never moves the machine running it onto the
  release under test.
- The release scripts' STEP 3 message names that command, and the README covers
  both halves of a release smoke test — the script, and the one real issue that
  has to be driven through the skill by hand.

### Fixed

- A stream event too large to read is reported as one, and the run is killed
  rather than waited on. The reader has a 32 MB ceiling — an event can carry a
  whole file — and a line over it ended the read silently. The CLI then blocked
  writing into a pipe nothing was draining, so the supervisor waited on a
  process that would never exit, and the run died as a `-stall` kill up to
  fifteen minutes later. **Operator impact:** that failure now surfaces in
  seconds, saying what it was; it is still treated as a crash, so the run is
  resumed on the usual `-retries` budget rather than parking the issue.
- The recorded `plugin_version` is the copy of the skill that actually drove the
  run. It was whichever entry `claude plugin list --json` happened to name
  first, and that list holds more than one when a `--plugin-dir` copy is loaded
  alongside an install of the same plugin — how a tip skill gets tested against
  a tip binary. The session copy is what runs, so every record carried the
  installed version instead, and the version-skew warning compared a pair that
  was not in play. A session-scoped copy now wins, disabled copies are not
  candidates at all, and a list that still cannot be resolved records nothing
  rather than a number nothing downstream could tell was wrong.
- The skill's review gate brings the local default branch up to date before it
  reviews. It resolves the branch's base from that local ref, and polako never
  pulls — it merges on GitHub — so the ref falls one commit behind per merged
  PR. Reviewing against a stale one silently pulled an earlier merged PR into
  the diff, where `--fix` rewrote that already-merged code inside the branch
  under review. The supervisor now does the same thing itself, before it picks
  up an issue and after a merge it saw — a teammate's push and a shift restarted
  days later open the same gap, not only polako's own merges. **Operator
  impact:** polako now fast-forwards `-dir`'s default branch. It is `--ff-only`
  and nothing else: a default branch carrying a commit of its own, work in the
  way, or a checkout sitting on another branch is reported in the log and left
  exactly as it is, never rebased or reset.
- **Operator impact:** four interruptions the supervisor did not recover from.
  `SIGTERM` and `SIGHUP` now end the run the way `SIGINT` always did, so a
  machine shutting down or a service manager stopping the unit takes the running
  `claude` down with the supervisor — previously it was orphaned, keeping
  `acceptEdits` and the whole `--allowedTools` set, free to push a branch and
  open a PR that a restarted shift would then race with a second run on the same
  issue. A crashed session that turns out to be unresumable — its transcript
  truncated by a hard kill, or aged out of the CLI's retention — is given up on
  and the next attempt starts fresh, instead of failing on it identically until
  the issue parks as "claude crashed and 3 resume attempts failed". `-retries`
  now counts consecutive *fruitless* crashes: a run cut off after real work
  resets it rather than spending it, so a laptop that sleeps four times across
  one long issue no longer parks a healthy one, with a crude ceiling on total
  resumes per issue still guaranteeing the loop ends. And the read-only GitHub
  lookups that decide what to work next are retried a few times before their
  failure is believed, the way the waiting paths always did — waking from sleep
  is exactly when a `gh` call fails for a few seconds. A `gh` that genuinely
  cannot answer is still fatal, and writes are still made once.
- A resumed run re-derives where things stand instead of taking the last step
  for done. It was told to "continue exactly where it stopped", but a resume
  only ever happens because something cut the previous attempt off mid-action —
  the CLI's own words are "the response above may be incomplete". An edit could
  have applied without the check meant to follow it, a commit could be
  half-staged, a `gh pr create` could have succeeded with only its reply lost.
  The resumed session is now asked to check `git status`, whether the branch and
  PR already exist, and the issue thread, before it acts on anything. The thread
  because a kill between posting a question and raising `awaiting-answer` leaves
  a question the supervisor cannot see — it reads that run as having produced
  nothing and parks a healthy issue over it.
- The skill's Phase 1 no longer recreates a branch that already exists. It had
  no case for `issue-N` being there already — left locally by a killed run, or
  on the remote by one that pushed and died before `gh pr create` — so the
  branch got rebuilt from the default branch and the commits on it went with
  it. The lookup now comes before the workspace cases rather than after them, so
  every one of them takes an existing `issue-N` as-is. **Operator impact:** the
  interrupted run that got furthest is the one whose work survives; the
  `issue-N` naming contract and `-branch-prefix` are unchanged.

## [0.6.1]

### Fixed

- The skill's review gate names the branch it is reviewing. It invoked
  `/code-review high --fix` with no target, and the review forks a fresh agent
  that starts in the session's working directory — which the skill's own `cd`
  into the worktree does not move. A run driven from the main checkout reviewed
  whatever was there, so on a clean default branch it reviewed the change
  someone had already merged and wrote its fixes into that checkout, while the
  branch heading for a PR went unreviewed.

## [0.6.0]

### Added

- Any flag can take its default from the environment: `BACKLOG_DRAIN_<FLAG>`,
  e.g. `BACKLOG_DRAIN_POST_SUMMARY=1` or `BACKLOG_DRAIN_MODEL=claude-opus-5`.
  Arguments still win, `-h` prints the defaults actually in force, and one
  `BACKLOG_DRAIN_METRICS` points both the drain and `stats` at one directory.
- Startup says when `-post-summary` is on, so a preference set once in a shell
  profile never becomes a mystery about where PR comments are coming from.

### Changed

- `-version` is deliberately not settable from the environment.
  `BACKLOG_DRAIN_VERSION` is what a Dockerfile or CI job pins an install with,
  and honouring it would turn every drain on that machine into a version print.
- A `BACKLOG_DRAIN_*` value a flag cannot parse stops the run and names both the
  variable and the flag, rather than being ignored.

**Operator impact:** if a `BACKLOG_DRAIN_*` variable is already set in an
environment that runs this binary, it now changes that flag's default. Check
`backlog-drain -h`, which prints the value each flag will actually use.

## [0.5.0]

### Added

- Terminal issue records carry what GitHub knows about the PR: additions,
  deletions, changed files, a count of reviews, and when it opened and merged.
  One `gh pr view` as each issue ends, and none at all under `-metrics off`.
- `-post-summary` (default off) comments one line of run numbers on each merged
  PR — runs, question rounds, tokens, dollars, wall time. Numbers only, on the
  PR they describe. Independent of `-metrics`, so `-metrics off -post-summary`
  is team visibility with no local files at all.
- `backlog-drain stats` reports a `change per issue` line from that enrichment,
  and takes GitHub's own timestamps for PR-open-to-merge, which are right even
  when the run that opened the PR falls outside the window.

**Operator impact:** `-post-summary` is the first thing this tool can send off
the machine, and it stays off unless you ask for it. The invariant in CLAUDE.md
now says so explicitly: records never leave your disk; that one flag posts the
same numbers to your own merged PR, where exactly the people who can already
see the PR can read them.

## [0.4.0]

### Added

- `-version` prints which release this binary is, so a mismatch between the
  binary and the installed skill can be diagnosed from the shell.
- The supervisor reads the installed plugin's version at startup and warns when
  it differs from its own. The two halves share one version number by design.
- Run records gained a `plugin_version` field, so recorded runs can be
  attributed to a (binary, skill, CLI) triple rather than two thirds of one.
- This changelog. The release workflow publishes the matching section as the
  GitHub release body.

### Changed

- **The marketplace entry pins to a release tag** instead of tracking the
  default branch. A version number now identifies exactly one commit, and
  moving that `ref` is the act of publishing.
- Release binaries are stamped with their tag at build time. Before this they
  reported a bare commit SHA, because `go build` leaves the module version at
  `(devel)`.
- `scripts/release.sh` and `release.ps1` check that `claude plugin tag` exists
  before they start, and require a changelog section for the version.

### Fixed

- **Refused credentials stop the drain instead of being retried.** A resume
  cannot mint a new token, so a 401 used to burn `-retries` attempts reaching
  the identical failure and then report it as a crash. The run now ends the
  drain naming the fix. Run records carry an `auth` status, so these rows no
  longer inflate the crash rate.
- The finished line reports `ERROR` rather than `ERROR: success` — `is_error`
  is the authority for a run's status, not the subtype.
- README no longer claims installs track the default branch. They do not: the
  `version` field in `plugin.json` is the update signal and the cache key, so
  commits that land without a bump never reach an installed user.

**Operator impact:** two things.

Upgrade both halves together — a binary and a skill from different releases are
not a supported combination, since the supervisor finds a PR by the branch name
the skill chooses, and the new startup warning says so when it happens.

A drain that hits refused credentials now stops rather than working through its
retries. It stops sooner and says what to do; state lives in GitHub, so starting
it again once the token works resumes exactly where it left off.

## [0.3.0]

### Added

- `backlog-drain stats` reports on recorded run data.

### Fixed

- A windowed stats report no longer counts pricing work that resolved to zero.

## [0.2.0]

### Added

- Run-data capture: a line of numbers per Claude invocation and per issue,
  appended under `~/.backlog-drain`. Write-only — the drain loop never reads it.

### Fixed

- A missing `-skill` is detected from the init event's command inventory, so a
  run that would never resolve to a skill fails early instead of looking
  successful.

## [0.1.0]

Initial release: the `implement-issue` skill and the `backlog-drain`
supervisor.
