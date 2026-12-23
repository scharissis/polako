package quality

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/scharissis/polako/internal/prose"
)

// Text is how much there is to read in one group of files.
type Text struct {
	Files int `json:"files"`
	Words int `json:"words"`
	Long  int `json:"long_sentences"` // over prose.MaxSentenceWords
}

// Load is how much a person had to read as of one commit.
type Load struct {
	Period string `json:"period"`
	Commit string `json:"commit"`
	Agent  Text   `json:"agent"`
	Docs   Text   `json:"docs"`
	Skills Text   `json:"skills"`
	Code   int    `json:"code_lines"`
}

// Reading is the load over time: each month as its last commit left it, and
// the ref itself.
type Reading struct {
	Months []Load `json:"months"`
	Last   Load   `json:"last"`
}

// MeasureReading counts the words, long sentences and code lines a repo held
// at the end of each month, from the first commit on or after since, and at
// ref. It is apart from Measure because `polako health` calls that one and has
// no use for this.
func MeasureReading(repo, ref string, since time.Time) (Reading, error) {
	repo, commits, line, err := open(repo, ref)
	if err != nil {
		return Reading{}, err
	}
	monthEnd := map[string]string{}
	for _, sha := range line {
		if c, ok := commits[sha]; ok && !c.when.Before(since) {
			monthEnd[c.when.Format("2006-01")] = sha
		}
	}
	tip := line[len(line)-1]
	trees := map[string][]blob{}
	var all []blob
	// The ref is usually its own month's last commit too.
	shas := slices.AppendSeq([]string{tip}, maps.Values(monthEnd))
	slices.Sort(shas)
	for _, sha := range slices.Compact(shas) {
		if trees[sha], err = readTree(repo, sha); err != nil {
			return Reading{}, err
		}
		all = append(all, trees[sha]...)
	}
	counts, err := countBlobs(repo, all)
	if err != nil {
		return Reading{}, err
	}
	out := Reading{Months: []Load{}, Last: load("last", tip, trees[tip], counts)}
	sha := ""
	for _, month := range monthsBetween(slices.Sorted(maps.Keys(monthEnd))) {
		// A month nobody committed in ends as the one before it did.
		if end, ok := monthEnd[month]; ok {
			sha = end
		}
		out.Months = append(out.Months, load(month, sha, trees[sha], counts))
	}
	return out, nil
}

// monthsBetween fills the gaps in a sorted list of months.
func monthsBetween(months []string) []string {
	if len(months) == 0 {
		return nil
	}
	var out []string
	last := months[len(months)-1]
	// Every month here came out of Format, so it parses.
	m, _ := time.Parse("2006-01", months[0])
	for ; m.Format("2006-01") < last; m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("2006-01"))
	}
	return append(out, last)
}

type group int

const (
	groupNone group = iota
	groupAgent
	groupDocs
	groupSkills
	groupCode
)

// groupOf says what a path counts as. The first three match what the budget
// tests in cmd/polako read, so docs/designs/ and a skill planted in a fixture
// stay out. Both agent files count: a repo with the two usually has one
// importing or linking the other.
func groupOf(p string) group {
	dir, base := path.Split(p)
	switch {
	case p == "CLAUDE.md" || p == "AGENTS.md":
		return groupAgent
	case p == "README.md" || dir == "docs/" && path.Ext(base) == ".md":
		return groupDocs
	case base == "SKILL.md":
		if parent := path.Dir(path.Dir(p)); parent == "skills" || parent == ".claude/skills" {
			return groupSkills
		}
		return groupNone
	case counted(p):
		return groupCode
	}
	return groupNone
}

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
		return nil, fmt.Errorf("git cat-file: %v: %s", readErr, strings.TrimSpace(stderr.String()))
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

func load(period, commit string, blobs []blob, counts map[string]blobCount) Load {
	l := Load{Period: period, Commit: commit}
	for _, b := range blobs {
		c := counts[b.sha]
		var t *Text
		switch b.group {
		case groupAgent:
			t = &l.Agent
		case groupDocs:
			t = &l.Docs
		case groupSkills:
			t = &l.Skills
		default:
			l.Code += c.lines
			continue
		}
		t.Files++
		t.Words += c.words
		t.Long += c.long
	}
	return l
}
