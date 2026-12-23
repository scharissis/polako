package quality

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"github.com/scharissis/polako/internal/prose"
)

// blob is one file that counts, at one commit.
type blob struct {
	sha   string
	group group
}

// readTree lists the files that count at a commit. Only regular files: a
// symlinked AGENTS.md is the same text as the CLAUDE.md it points at.
func readTree(repo, commit string) ([]blob, error) {
	out, err := git(repo, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	var blobs []blob
	for _, rec := range strings.Split(out, "\x00") {
		meta, name, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta) // mode, type, sha
		if !ok || len(f) != 3 || !strings.HasPrefix(f[0], "100") {
			continue
		}
		if g := groupOf(name); g != groupNone {
			blobs = append(blobs, blob{sha: f[2], group: g})
		}
	}
	return blobs, nil
}

type blobCount struct{ words, long, lines int }

// countBlobs counts each distinct file once, however many months it sat
// unchanged, and reads them all through one git process.
func countBlobs(repo string, blobs []blob) (map[string]blobCount, error) {
	isText := map[string]bool{}
	var ask strings.Builder
	for _, b := range blobs {
		if _, seen := isText[b.sha]; !seen {
			ask.WriteString(b.sha + "\n")
		}
		isText[b.sha] = isText[b.sha] || b.group != groupCode
	}
	counts := make(map[string]blobCount, len(isText))
	if len(isText) == 0 {
		return counts, nil
	}
	cmd := exec.Command("git", "-C", repo, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(ask.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("git cat-file: %w", err)
	}
	readErr := readBatch(bufio.NewReader(stdout), len(isText), func(sha string, body []byte) {
		counts[sha] = countBlob(body, isText[sha])
	})
	if readErr != nil {
		_ = cmd.Process.Kill() // it may still be writing to a pipe nobody reads
	}
	if err := cmd.Wait(); err != nil && readErr == nil {
		readErr = err
	}
	if readErr != nil {
		return nil, fmt.Errorf("git cat-file: %s", strings.TrimSpace(readErr.Error()+"\n"+stderr.String()))
	}
	return counts, nil
}

// readBatch reads n answers of `git cat-file --batch`: "<sha> <type> <size>",
// the content, and a newline.
func readBatch(r *bufio.Reader, n int, each func(sha string, body []byte)) error {
	for range n {
		head, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		f := strings.Fields(head)
		if len(f) == 2 && f[1] == "missing" {
			return fmt.Errorf("this clone lacks the content of file %s; run `git fsck` to see what else is gone, or clone the repo again", f[0])
		}
		if len(f) != 3 {
			return fmt.Errorf("unexpected answer %q", strings.TrimSpace(head))
		}
		size, err := strconv.Atoi(f[2])
		if err != nil {
			return fmt.Errorf("unexpected answer %q", strings.TrimSpace(head))
		}
		body := make([]byte, size+1)
		if _, err := io.ReadFull(r, body); err != nil {
			return err
		}
		each(f[0], body[:size])
	}
	return nil
}

func countBlob(body []byte, isText bool) blobCount {
	var c blobCount
	// A picture or a binary under scripts/ has no lines anyone reads.
	if bytes.IndexByte(body, 0) >= 0 {
		return c
	}
	c.lines = bytes.Count(body, []byte("\n"))
	if len(body) > 0 && body[len(body)-1] != '\n' {
		c.lines++
	}
	if isText {
		text := string(body)
		c.words = len(strings.Fields(text))
		c.long = len(prose.LongSentences(prose.ParsePage(text)))
	}
	return c
}
