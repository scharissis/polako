# Inputs to try

Each line is an input shape that broke this repo once, and the PR or issue
that fixed it. A feature that meets the same kind of data should have a test
that feeds it.

Two skills read this page, as data: the review gate's spec check, and
design-plan when it writes a doc's `## Inputs to try`. A fix run adds a line here in the same PR as
its red test, unless a line already covers the shape. Keep each one to a
line, and name the shape, not the bug.

- A plan footer that names a brief, not a file, or a doc outside
  `docs/designs/` that is still on disk, or an old `plans/<x>.md` path. #885
- A second `work` shift on the same queue in the same checkout. #917
- A restart while a PR is open, after a lower-numbered issue became ready.
  #1099
- A closed issue that only mentions a doc's path, or a path inside a fenced
  code block. #943
- An issue whose marker or footer belongs to another doc, sharing words with
  this doc's item. #982
- A file renamed since a design was measured, then edited past git's rename
  match, or renamed twice. #990
- A new design that reuses a done design's file name. #888
- A label whose name differs only in case. #1020
- The same run record in more than one file. #876
- A parked issue whose PR later merged. #722
- More than 1,000 PRs, or more labels than one page of results. #724, #672
- A backlog big enough to push a row past one line. #1040
- A `gh` older than the one the code was written against. #797
- A usage-limit message in words the code hadn't seen. #948
- A newer CLI whose resumed session reports the session's running total, not
  the process's own. #960
- A check that ended `CANCELLED` or `FAILURE` with no machine and no steps,
  alone or beside a real failure. #1082
- A fork's PR on an `issue-N` branch, alone or beside polako's own. #1101
- That fork's PR checked out locally with `gh pr checkout`. #1101
- A shift stopped with an issue in flight, on an open PR or mid-run. #1095
- Ctrl+C while a question waits for an answer. #1139
- A plugin updated, or its old folder deleted, between two runs of one shift.
  #1096
- A full checkout, or a cut-off clone, holding another repo's commit fetched
  with `--depth 1`. #1154
