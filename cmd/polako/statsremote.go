package main

// Reading the stats repo back, for `stats` alone
// (docs/designs/done/shared-polako-stats-in-a-private-github.md). One tarball
// download, held in memory: each .jsonl file in it is one more source for
// loadRecords, whose cross-file dedupe drops what this machine already holds.
// Best-effort: a download that fails costs one warning, and the report covers
// the local records.

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// statsDownloadTimeout is longer than the lookup's: this is every machine's
// whole history.
const statsDownloadTimeout = 30 * time.Second

const statsRepoEmptyQuery = `query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) { isEmpty } }`

// errStatsArchive is a download that arrived but can't be unpacked.
var errStatsArchive = errors.New("the stats repo's archive can't be unpacked")

// readStatsRepo is the stats repo's record files. read is false when there is
// no stats repo or the download failed, which it warns about. A repo with no
// commit is read, and has no files.
func readStatsRepo(ctx context.Context, cfg config) (sources []recordSource, read bool) {
	if cfg.statsRepo == "" {
		return nil, false
	}
	timeout := cmp.Or(cfg.statsRepoTimeout, statsDownloadTimeout)
	getCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	archive, err := gh(getCtx, cfg, "api", "repos/"+cfg.statsRepo+"/tarball")
	if err == nil {
		sources, err = tarballSources(archive)
	}
	switch {
	case err == nil:
		return sources, true
	case ctx.Err() != nil:
		return nil, false
	case statsRepoIsEmpty(getCtx, cfg):
		return nil, true
	}
	cfg.narrate(sevWarning, "Couldn't read the stats repo %s (%s) — this report covers local records only; -stats-repo off silences this",
		cfg.statsRepo, statsDownloadFailure(err, timeout))
	return nil, false
}

// statsRepoIsEmpty asks GitHub outright whether the repo has no commit, rather
// than reading it off whatever status its missing tarball answers with: a 404
// there can also be a token that can't read the files.
func statsRepoIsEmpty(ctx context.Context, cfg config) bool {
	owner, name, _ := strings.Cut(cfg.statsRepo, "/")
	out, err := gh(ctx, cfg, "api", "graphql", "-f", "query="+statsRepoEmptyQuery,
		"-f", "owner="+owner, "-f", "name="+name, "--jq", ".data.repository.isEmpty")
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// tarballSources unpacks a repo tarball's .jsonl files. A cut-off archive is
// an error, not the files before the cut: half a history reads like a whole
// one.
func tarballSources(archive []byte) ([]recordSource, error) {
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errStatsArchive, err)
	}
	var sources []recordSource
	for tr := tar.NewReader(zr); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return sources, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errStatsArchive, err)
		}
		if h.Typeflag != tar.TypeReg || !strings.HasSuffix(h.Name, ".jsonl") {
			continue
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errStatsArchive, err)
		}
		sources = append(sources, recordSource{name: h.Name, open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}})
	}
}

// statsDownloadFailure says why a download failed, in polako's own words.
func statsDownloadFailure(err error, timeout time.Duration) string {
	switch {
	case errors.Is(err, errStatsArchive):
		return "the download was cut short or isn't an archive, run stats again"
	case statusIs(err, 404), statusIs(err, 403) && ghRefused(err):
		return "GitHub won't let this account read its files, check `gh auth status` and that the token can read the repo's contents"
	case statusIs(err, 403), statusIs(err, 429):
		return "GitHub's rate limit is used up, wait for it to reset"
	}
	return statsRepoFailure(err, timeout)
}
