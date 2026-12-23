package quality

import (
	"bufio"
	"strings"
	"testing"
	"time"
)

// AGENTS.md is often a link to CLAUDE.md, and the link's own content is a
// path, not text. Written through the index, since Windows may not link.
func TestMeasureReadingSkipsSymlinks(t *testing.T) {
	s := readingHistory(t)
	s.write("target", "CLAUDE.md")
	link := s.git(41, "hash-object", "-w", "target")
	s.git(41, "update-index", "--add", "--cacheinfo", "120000,"+link+",AGENTS.md")
	s.git(41, "commit", "-q", "-m", "docs: link")
	r, err := MeasureReading(s.dir, "HEAD", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if want := (Text{Files: 1, Words: 111, Long: 2}); r.Last.Agent != want {
		t.Errorf("agent = %+v, want %+v", r.Last.Agent, want)
	}
}

func TestCountBlobLines(t *testing.T) {
	for body, want := range map[string]int{"": 0, "a": 1, "a\n": 1, "a\nb": 2, "\n\n": 2, "\x00\n": 0} {
		if got := countBlob([]byte(body), false).lines; got != want {
			t.Errorf("countBlob(%q).lines = %d, want %d", body, got, want)
		}
	}
}

func TestReadBatchBadAnswer(t *testing.T) {
	for in, want := range map[string]string{
		"":                    "EOF",
		"abc missing\n":       "run `git fsck`",
		"abc blob x\n":        "unexpected answer",
		"abc blob 9\nshort\n": "unexpected EOF",
	} {
		err := readBatch(bufio.NewReader(strings.NewReader(in)), 1, func(string, []byte) {
			t.Errorf("%q: counted a file that isn't there", in)
		})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want it to hold %q", in, err, want)
		}
	}
}
