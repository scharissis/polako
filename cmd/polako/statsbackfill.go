package main

// Sending this machine's older records to the stats repo, from `stats` alone
// (docs/designs/done/shared-polako-stats-in-a-private-github.md): what was written
// before the repo existed, or by a shift killed before its last upload. What
// is missing is worked out from the download each time, so nothing remembers
// having sent it. Best-effort: a failure costs one warning.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// statsBackfillTimeout covers every file together, so a machine with many
// repos never holds the terminal for longer. What didn't fit goes next time.
// Longer than the download's: the report is already printed, and base64 makes
// a long history a third bigger on the slower half of the link.
const statsBackfillTimeout = time.Minute

// backfillFile is the records one local file has and the stats repo lacks.
type backfillFile struct {
	path    string // in the stats repo
	content []byte
	records int
}

// backfillStats uploads the records dir has and the stats repo lacks, and
// returns how many it sent. repo is the download the report was built from.
//
// Its warnings name a typed -metrics, not -stats-repo off: someone who can
// only read a team's repo would lose the team's report to that.
func backfillStats(ctx context.Context, cfg config, dir string, repo *statsRepoRead) int {
	local, err := localSources(dir)
	if err != nil {
		return 0
	}
	files, ownRepo := missingRecords(local, repo)
	if len(files) == 0 {
		return 0
	}
	if ownRepo {
		// resolveStatsRepo's rule for a shift, which stats can't apply there:
		// it works on no repo, and only the records say which ones polako did.
		cfg.narrate(sevWarning, "Stats repo %s is a repo polako has worked on, so stats won't commit run data to it — name another private repo, or pass -metrics %s to only read it",
			repo.name, dir)
		return 0
	}
	timeout := cmp.Or(cfg.statsRepoTimeout, statsBackfillTimeout)
	putCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sent := 0
	for _, f := range files {
		put := func() error {
			_, err := putStatsFile(putCtx, cfg, f.path, "polako: older run data", f.content, "")
			return err
		}
		err := put()
		if statusIs(err, 409) {
			// Another upload moved the branch at the same moment.
			err = put()
		}
		switch {
		case err == nil:
			sent += f.records
		case statusIs(err, 422):
			// The name is the content's hash, so the file there is this one: a
			// PUT whose reply was lost, or a stats running beside this one.
		default:
			if ctx.Err() == nil {
				cfg.narrate(sevWarning, "Older run data not uploaded to %s (%s) — the next stats tries again; to only read that repo, pass -metrics %s",
					repo.name, statsUploadFailure(err, timeout), dir)
			}
			return sent
		}
	}
	return sent
}

// missingRecords is one file per local file holding a record the stats repo
// lacks. ownRepo is whether a local record is about the stats repo itself.
//
// Lines are matched as loadRecords matches them: one another file holds is a
// copy, while a repeat inside one file is two real runs and both go.
func missingRecords(local []recordSource, repo *statsRepoRead) (files []backfillFile, ownRepo bool) {
	held := map[[sha256.Size]byte]bool{}
	for _, src := range repo.sources {
		for _, line := range sourceLines(src) {
			held[sha256.Sum256(line)] = true
		}
	}
	for _, src := range local {
		var content bytes.Buffer
		var sums [][sha256.Size]byte
		for _, line := range sourceLines(src) {
			var head struct {
				Kind string `json:"kind"`
				Repo string `json:"repo"`
			}
			// A torn line isn't a record, and the shift writing it may not be
			// done. Nor is some other tool's JSON left in the folder: only
			// records may leave the machine, and every one has these two.
			if json.Unmarshal(line, &head) != nil || head.Kind == "" || head.Repo == "" {
				continue
			}
			ownRepo = ownRepo || strings.EqualFold(head.Repo, repo.name)
			sum := sha256.Sum256(line)
			if held[sum] {
				continue
			}
			sums = append(sums, sum)
			content.Write(line)
			content.WriteByte('\n')
		}
		if len(sums) == 0 {
			continue
		}
		for _, sum := range sums {
			held[sum] = true
		}
		name := sha256.Sum256(content.Bytes())
		files = append(files, backfillFile{
			path:    fmt.Sprintf("%s/backfill/%x.jsonl", repoSlug(strings.TrimSuffix(src.name, ".jsonl")), name[:6]),
			content: content.Bytes(),
			records: len(sums),
		})
	}
	// Smallest first: one too big to send in time would otherwise use up every
	// run's minute before the rest got a turn. It can't be split, because the
	// reader drops a repeat it finds in a second file.
	slices.SortStableFunc(files, func(a, b backfillFile) int { return cmp.Compare(len(a.content), len(b.content)) })
	return files, ownRepo
}

// sourceLines is a source's lines, trimmed as loadRecords trims them. A file
// that can't be read has none: the report already names it.
func sourceLines(src recordSource) [][]byte {
	f, err := src.open()
	if err != nil {
		return nil
	}
	defer f.Close()
	body, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	var lines [][]byte
	for line := range bytes.Lines(body) {
		lines = append(lines, bytes.TrimSpace(line))
	}
	return lines
}
