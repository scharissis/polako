package main

// The run-data writer: where records go and how they get appended. The record
// shapes, and the rules about what they may hold, are in metrics.go.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// recorder appends records to one file per repository. The zero value, and a
// nil *recorder, are both valid and write nothing — so a config built without
// one (every test that does not care) is safe to hand to any caller.
type recorder struct {
	dir    string // empty disables every local write
	warned bool   // one warning per process: unattended logs are a cost too
	upload statsUpload
}

// newRecorder resolves the -metrics flag: a directory, or "off". The default
// location is one documented path on every platform, deliberately outside any
// checkout — the skill commits things there, and cost data must not become
// committable by accident.
func newRecorder(spec string) *recorder {
	return &recorder{
		dir:    resolveDataDir(spec, "metrics", "metrics", "to record run data in"),
		upload: statsUpload{started: time.Now()},
	}
}

// resolveDataDir resolves one "directory or off" flag — -metrics, -log — in
// one place, so the two cannot drift apart on the off-spelling, the home-dir
// fallback or the shape of the warning. An empty result means off; noun says
// what is being lost when there is no home directory to fall back to.
func resolveDataDir(spec, sub, flagName, noun string) string {
	dir := strings.TrimSpace(spec)
	if strings.EqualFold(dir, metricsOff) {
		return ""
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			sinks.logf("No home directory %s (%v) — continuing without it; "+
				"pass -%s <dir> to choose a location, or -%s off to stop asking", noun, err, flagName, flagName)
			return ""
		}
		dir = filepath.Join(home, ".polako", sub)
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return dir
}

// defaultMetricsDir is where records live unless -metrics says otherwise, and
// where `stats` looks for them. One documented path on every platform beats
// per-OS idiom for a tool whose README promises "here is everything we write".
func defaultMetricsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".polako", "metrics"), nil
}

func (r *recorder) enabled() bool { return r != nil && r.dir != "" }

// metricsDir is the directory the plan report's pricing line reads records
// back from — the same one writes go to. Empty when writes are disabled
// (-metrics off, or no home directory to fall back to), which the pricing
// line takes as "nothing to read, and no file opened to find out".
func (r *recorder) metricsDir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// recordRun returns the record it wrote, so a caller can tally the same
// numbers it recorded. The record is built whether or not anything is written:
// -post-summary works with -metrics off, which is the escape hatch for an
// operator who wants no local files at all.
func (r *recorder) recordRun(cfg config, rc runContext, rep runReport) runRecord {
	rec := newRunRecord(cfg, rc, rep)
	r.append(cfg, rec)
	return rec
}

// recordPlan writes the one record a `polako plan` run leaves: a line of
// numbers about the run and what the label pass did around it. Best-effort
// like the rest — a nil or -metrics-off recorder writes nothing.
func (r *recorder) recordPlan(cfg config, rep runReport, pf planFacts) {
	r.append(cfg, newPlanRecord(cfg, rep, pf))
}

// recordHealth writes the one record a `polako health` run leaves. recordPlan's twin.
func (r *recorder) recordHealth(cfg config, rep runReport, hf healthFacts) {
	r.append(cfg, newHealthRecord(cfg, rep, hf))
}

// recordIssue writes the terminal record. why is the park reason, and this is
// the one place the rule about it is kept: it is written for a hand-back and
// nowhere else, and a hand-back that named nothing records parkUnknown — so a
// missing field can only ever mean a record older than the field, and never a
// park nobody categorised.
func (r *recorder) recordIssue(cfg config, issue, pr int, outcome, why string, facts prFacts, usage issueUsageSamples, size string) {
	if outcome != issueNeedsHuman {
		why = ""
	} else if why == "" {
		why = parkUnknown
	}
	rec := issueRecord{
		V:          recordVersion,
		Kind:       recordKind(cfg, "issue"),
		TS:         stamp(time.Now()),
		Shift:      cfg.shiftID,
		Repo:       cfg.repo,
		Issue:      issue,
		PR:         pr,
		Outcome:    outcome,
		Tag:        cfg.tag,
		ParkReason: why,
		Size:       size,

		Additions:    facts.Additions,
		Deletions:    facts.Deletions,
		ChangedFiles: facts.ChangedFiles,
		Reviews:      facts.Reviews,
		PROpened:     facts.Opened,
		PRMerged:     facts.Merged,

		prWritten: facts.wrote,
	}
	if facts.wrote.counted() {
		rec.PluginVersion = cfg.ranPluginVersion()
	}
	if usage.hasPickup {
		rec.WeekUsageAtPickup = usage.atPickup
	}
	if usage.hasTerminal {
		rec.WeekUsageAtTerminal = usage.atTerminal
	}
	r.append(cfg, rec)
}

// append writes one record as one line, and keeps it for flush when there is
// a stats repo. Every failure path warns at most once and returns: losing a
// metric must never fail a run, and a directory that vanished mid-drain is
// recreated on the next write rather than complained about on every one.
func (r *recorder) append(cfg config, rec any) {
	if !cfg.recording() {
		return
	}
	u := cfg.sink()
	line, err := json.Marshal(rec)
	if err != nil {
		r.warn(u, err)
		return
	}
	line = append(line, '\n')
	if cfg.statsRepo != "" {
		r.upload.lines.Write(line)
	}
	if !r.enabled() {
		return
	}
	// 0o700/0o600: on a shared machine this is which private repositories the
	// operator drains and what each one cost. The README promises it stays
	// private, and a default umask would not.
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		r.warn(u, err)
		return
	}
	// O_APPEND, no locking: one short line per write lands atomically at these
	// sizes on both platforms, so concurrent supervisors interleave whole
	// lines rather than tearing one.
	f, err := os.OpenFile(filepath.Join(r.dir, recordFile(cfg.repo)),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		r.warn(u, err)
		return
	}
	if _, err := f.Write(line); err != nil {
		f.Close()
		r.warn(u, err)
		return
	}
	if err := f.Close(); err != nil {
		r.warn(u, err)
	}
}

func (r *recorder) warn(u *ui, err error) {
	if r.warned {
		return
	}
	r.warned = true
	u.narrate(sevWarning, "Run data not recorded (%v) — the shift continues; -metrics off silences this", err)
}

// recordFile partitions records one file per repository, so deleting one
// project's data is `rm` on one file and aggregating across projects is a glob.
// The name is only partitioning: the repo field inside each record is
// authoritative, and nothing ever parses a filename back.
func recordFile(repo string) string {
	return repoSlug(repo) + ".jsonl"
}

// repoSlug flattens owner/repo into one filesystem-safe name, shared with the
// shift log so the two artifacts for one repository sort together.
func repoSlug(repo string) string {
	slug := strings.ReplaceAll(strings.TrimSpace(repo), "/", "--")
	slug = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}, slug)
	if slug == "" {
		slug = "unknown"
	}
	return slug
}
