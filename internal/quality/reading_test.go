package quality

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sentence(words int) string {
	return strings.TrimSpace(strings.Repeat("word ", words)) + "."
}

// readingHistory is a repo with only code in January, and an agent file, docs
// and a skill by the end of February.
func readingHistory(t *testing.T) *scratch {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := &scratch{t: t, dir: t.TempDir()}
	s.git(0, "init", "-q", "-b", "main")
	s.write("app.go", "a")
	s.commit(0, "init")
	s.write("app.go", "a", "b", "c")
	s.write("app_test.go", "t1", "t2")
	s.commit(20, "feat: more code (#1)")

	s.write("CLAUDE.md", sentence(36))
	s.commit(35, "docs: agent file (#2)")
	s.write("CLAUDE.md", sentence(36), "", sentence(35), "", sentence(40))
	s.write("README.md", "one two — three")
	// Two short cells, no long sentence; the last line has no newline to end it.
	s.write("docs/a page.md", "| x | y |", "| - | - |", "| "+sentence(20)+" | "+sentence(20)+" |")
	s.write("docs/designs/plan.md", sentence(50))
	s.write("skills/go/SKILL.md", sentence(37))
	s.write("evals/case/skills/planted/SKILL.md", sentence(50))
	s.write("scripts/run.sh", "x", "y")
	s.write("scripts/logo.png", "\x00\n\n\n")
	s.commit(40, "feat: the rest (#3)")
	return s
}

func TestMeasureReading(t *testing.T) {
	s := readingHistory(t)
	r, err := MeasureReading(s.dir, "HEAD", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	jan := Load{Period: "2026-01", Commit: s.git(0, "rev-parse", "HEAD~2"), Code: 3}
	feb := Load{Period: "2026-02", Commit: s.git(0, "rev-parse", "HEAD"),
		Agent:  Text{Files: 1, Words: 111, Long: 2},
		Docs:   Text{Files: 2, Words: 4 + 5 + 5 + 43},
		Skills: Text{Files: 1, Words: 37, Long: 1},
		Code:   5}
	last := feb
	last.Period = "last"
	if want := (Reading{Months: []Load{jan, feb}, Last: last}); !reflect.DeepEqual(r, want) {
		t.Errorf("reading:\n got %+v\nwant %+v", r, want)
	}

	// An older ref ends the history there.
	r, err = MeasureReading(s.dir, "HEAD~1", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Months) != 2 || r.Last.Agent != (Text{Files: 1, Words: 36, Long: 1}) || r.Last.Docs.Files != 0 {
		t.Errorf("at HEAD~1: %+v", r)
	}
}

func TestMeasureReadingSince(t *testing.T) {
	s := readingHistory(t)
	for _, tc := range []struct {
		since time.Time
		want  []string
	}{
		{day0.Add(35 * day), []string{"2026-02"}}, // exactly at a commit's own time
		{day0.Add(40*day + time.Second), nil},     // past the last commit
	} {
		r, err := MeasureReading(s.dir, "HEAD", tc.since)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range r.Months {
			got = append(got, m.Period)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("since %s: months %q, want %q", tc.since, got, tc.want)
		}
		if r.Last.Agent.Words != 111 {
			t.Errorf("since %s: last = %+v, want the whole load whatever -since says", tc.since, r.Last)
		}
	}
}

// Nobody commits from March to December; the quiet months still get a row.
func TestMeasureReadingFillsQuietMonths(t *testing.T) {
	s := readingHistory(t)
	s.write("app.go", "a")
	s.commit(370, "feat: back (#4)")
	r, err := MeasureReading(s.dir, "HEAD", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Months) != 13 {
		t.Fatalf("%d months, want 13: %+v", len(r.Months), r.Months)
	}
	feb, dec, jan := r.Months[1], r.Months[11], r.Months[12]
	feb.Period = "2026-12"
	if dec != feb {
		t.Errorf("quiet December = %+v, want February's load %+v", dec, feb)
	}
	if jan.Period != "2027-01" || jan.Code != 3 {
		t.Errorf("last month = %+v, want 2027-01 with 3 code lines", jan)
	}
}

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

func TestMeasureReadingCountsAgentsMD(t *testing.T) {
	s := readingHistory(t)
	s.git(41, "mv", "CLAUDE.md", "AGENTS.md")
	s.write("CLAUDE.md", "@AGENTS.md")
	s.commit(41, "docs: use AGENTS.md")
	r, err := MeasureReading(s.dir, "HEAD", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if want := (Text{Files: 2, Words: 112, Long: 2}); r.Last.Agent != want {
		t.Errorf("agent = %+v, want %+v", r.Last.Agent, want)
	}
}

func TestMeasureReadingNothingToCount(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := &scratch{t: t, dir: t.TempDir()}
	s.git(0, "init", "-q", "-b", "main")
	s.write("notes.txt", "hello")
	s.commit(0, "init")
	r, err := MeasureReading(s.dir, "HEAD", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Months) != 1 || r.Last != (Load{Period: "last", Commit: s.git(0, "rev-parse", "HEAD")}) {
		t.Errorf("got %+v, want one empty month", r)
	}
}

func TestMeasureReadingShallowRefuses(t *testing.T) {
	s := readingHistory(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	s.git(0, "clone", "-q", "--depth", "1", "file://"+filepath.ToSlash(s.dir), shallow)
	_, err := MeasureReading(shallow, "HEAD", time.Time{})
	var se *ShallowError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, want a ShallowError", err)
	}
}

func TestGroupOf(t *testing.T) {
	for p, want := range map[string]group{
		"CLAUDE.md":                        groupAgent,
		"AGENTS.md":                        groupAgent,
		"sub/CLAUDE.md":                    groupNone,
		"README.md":                        groupDocs,
		"sub/README.md":                    groupNone,
		"docs/reference.md":                groupDocs,
		"docs/designs/x.md":                groupNone,
		"docs/assets/x.svg":                groupNone,
		"skills/go/SKILL.md":               groupSkills,
		".claude/skills/go/SKILL.md":       groupSkills,
		"evals/c/plant/skills/go/SKILL.md": groupNone,
		"SKILL.md":                         groupNone,
		"cmd/x/main.go":                    groupCode,
		"cmd/x/main_test.go":               groupNone,
		"scripts/check.sh":                 groupCode,
		".github/workflows/ci.yml":         groupCode,
	} {
		if got := groupOf(p); got != want {
			t.Errorf("groupOf(%q) = %v, want %v", p, got, want)
		}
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
