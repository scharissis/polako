package main

// Sending a shift's records to the private stats repo resolveStatsRepo found
// (docs/designs/done/shared-polako-stats-in-a-private-github.md). One shift owns
// one file there and sends the whole of it each time, from memory: nothing
// reads the local records back, and no cap reads this copy. Best-effort
// throughout: an upload that fails never stops a shift.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// statsUpload is what one process remembers about its file in the stats repo.
type statsUpload struct {
	started time.Time    // picks the file's month, so a shift over midnight on the 31st is still one file
	lines   bytes.Buffer // every record so far, one per line
	sha     string       // the file's blob as GitHub last reported it; empty until a PUT lands
	tried   bool         // a PUT was sent, so a file already there may be this shift's own
	stopped bool         // the name is taken by someone else's file: no more PUTs
	warned  bool         // one warning per process, as recorder.warned
}

// recording reports whether a record written now goes anywhere, so whether
// what only a record needs is worth asking for. -metrics off and -stats-repo
// off are separate switches.
func (c config) recording() bool {
	return c.rec.enabled() || (c.rec != nil && c.statsRepo != "")
}

// flush sends every record so far to the stats repo, if there is one. It
// takes statsRepoLookupTimeout at most, retry included, and warns once.
func (r *recorder) flush(ctx context.Context, cfg config) {
	if r == nil || cfg.statsRepo == "" || cfg.dryRun || r.upload.stopped || r.upload.lines.Len() == 0 {
		return
	}
	up := &r.upload
	timeout := cmp.Or(cfg.statsRepoTimeout, statsRepoLookupTimeout)
	putCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	path := statsFilePath(cfg, up.started)
	err := up.send(putCtx, cfg, path)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		// Ctrl+C. The flush at exit sends it.
	case errors.Is(err, errStatsNameTaken):
		up.stopped = true
		cfg.narrate(sevWarning, "Stats repo %s already has %s, and it isn't this shift's, so this shift's run data won't be uploaded — the next shift gets a new name",
			cfg.statsRepo, path)
	case !up.warned:
		up.warned = true
		cfg.narrate(sevWarning, "Run data not uploaded to %s (%s) — the shift continues; -stats-repo off silences this",
			cfg.statsRepo, statsUploadFailure(err, timeout))
	}
}

// statsFilePath is where this shift's records go in the stats repo.
func statsFilePath(cfg config, started time.Time) string {
	return fmt.Sprintf("%s/%s/%s.jsonl", repoSlug(cfg.repo), started.UTC().Format("2006-01"), cfg.shiftID)
}

// errStatsNameTaken is a first create GitHub refused because the file is
// there already: two shifts drew the same id.
var errStatsNameTaken = errors.New("the stats repo already has a file by this name")

// send PUTs the file, and once more after a refusal a fresh sha can fix. A
// 409 is a stale sha, or another machine's upload moving the branch at the
// same moment. A 422 is a file that exists when no sha was sent: on the first
// try, somebody else's; later, this shift's own, from a PUT that landed but
// whose reply was lost.
func (up *statsUpload) send(ctx context.Context, cfg config, path string) error {
	first := !up.tried
	up.tried = true
	err := up.put(ctx, cfg, path)
	if statusIs(err, 422) && up.sha == "" && first {
		return errStatsNameTaken
	}
	if !statusIs(err, 409) && !(statusIs(err, 422) && up.sha == "") {
		return err
	}
	sha, err := statsFileSHA(ctx, cfg, path)
	if err != nil {
		return err
	}
	up.sha = sha
	return up.put(ctx, cfg, path)
}

// put is one PUT of the whole file.
func (up *statsUpload) put(ctx context.Context, cfg config, path string) error {
	sha, err := putStatsFile(ctx, cfg, path, "polako: run data, shift "+cfg.shiftID, up.lines.Bytes(), up.sha)
	if err != nil {
		return err
	}
	up.sha = sha
	return nil
}

// putStatsFile commits one file to the stats repo and returns its new blob.
// sha is the blob it replaces, empty to create. The body goes in on stdin: a
// long shift's is past what Linux takes as one argument.
func putStatsFile(ctx context.Context, cfg config, path, message string, content []byte, sha string) (string, error) {
	body, err := json.Marshal(struct {
		Message string `json:"message"`
		Content []byte `json:"content"` // base64, which is how encoding/json writes bytes
		SHA     string `json:"sha,omitempty"`
	}{message, content, sha})
	if err != nil {
		return "", err
	}
	out, err := ghStdin(ctx, cfg, string(body), "api", "-X", "PUT", statsContentsURL(cfg, path),
		"--input", "-", "--jq", ".content.sha")
	return strings.TrimSpace(string(out)), err
}

// statsFileSHA is the file's current blob, or empty when there is no such
// file: a create that lost a race for the branch has none to name.
func statsFileSHA(ctx context.Context, cfg config, path string) (string, error) {
	out, err := gh(ctx, cfg, "api", statsContentsURL(cfg, path), "--jq", ".sha")
	if statusIs(err, 404) {
		return "", nil
	}
	return strings.TrimSpace(string(out)), err
}

func statsContentsURL(cfg config, path string) string {
	return "repos/" + cfg.statsRepo + "/contents/" + path
}

// statusIs reports whether gh failed on this HTTP status, which it prints as
// `gh: <message> (HTTP 409)`.
func statusIs(err error, status int) bool {
	return err != nil && strings.Contains(err.Error(), fmt.Sprintf("(HTTP %d)", status))
}

// statsUploadFailure says why an upload failed, in polako's own words. GitHub
// answers 404, not 403, to a token that can't see the repo.
func statsUploadFailure(err error, timeout time.Duration) string {
	switch {
	case statusIs(err, 404), statusIs(err, 403) && ghRefused(err):
		return "GitHub won't let this account write there, check it can push to the repo"
	case statusIs(err, 403), statusIs(err, 429):
		return "GitHub's rate limit is used up, wait for it to reset"
	case statusIs(err, 409):
		return "GitHub refused the write twice, check the repo has no branch rule that blocks a push"
	}
	return statsRepoFailure(err, timeout)
}
