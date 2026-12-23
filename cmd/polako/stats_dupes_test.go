package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A -metrics folder can hold files gathered from several machines, and nothing
// stops the same history landing there twice — once whole, once as an older
// copy that is a prefix of it. Every run in the copy must count once: the report
// matches the single file's, and the header says what it dropped.
func TestStatsCountsARecordOnceAcrossFiles(t *testing.T) {
	t.Parallel()
	whole := strings.TrimPrefix(fixtureMain, "\n")
	lines := strings.SplitAfter(whole, "\n")
	const shared = 5 // three runs and two issue records
	prefix := strings.Join(lines[:shared], "")

	single := t.TempDir()
	doubled := t.TempDir()
	for dir, files := range map[string]map[string]string{
		single:  {"me.jsonl": whole},
		doubled: {"me.jsonl": whole, "me-old-copy.jsonl": prefix},
	} {
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				t.Fatalf("writing fixture %s: %v", name, err)
			}
		}
	}

	var want, got statsDoc
	if err := json.Unmarshal([]byte(stats(t, "-metrics", single, "-json")), &want); err != nil {
		t.Fatalf("decoding single-file -json: %v", err)
	}
	if err := json.Unmarshal([]byte(stats(t, "-metrics", doubled, "-json")), &got); err != nil {
		t.Fatalf("decoding doubled -json: %v", err)
	}
	if !reflect.DeepEqual(got.Runs, want.Runs) {
		t.Errorf("runs counted the copy:\n got %+v\nwant %+v", got.Runs, want.Runs)
	}
	if !reflect.DeepEqual(got.Cost, want.Cost) {
		t.Errorf("cost or tokens counted the copy:\n got %+v\nwant %+v", got.Cost, want.Cost)
	}
	if !reflect.DeepEqual(got.Issues, want.Issues) {
		t.Errorf("issues changed:\n got %+v\nwant %+v", got.Issues, want.Issues)
	}
	if want.Source.Duplicates != 0 {
		t.Errorf("one file has no duplicates, got %d", want.Source.Duplicates)
	}
	if got.Source.Duplicates != shared {
		t.Errorf("source.duplicates = %d, want %d", got.Source.Duplicates, shared)
	}

	out := stats(t, "-metrics", doubled)
	if !hasLine(out, "Read 2 files, 9 records (1 unreadable line skipped, 5 duplicate lines skipped)") {
		t.Errorf("header should name the duplicates beside the torn line:\n%s", out)
	}
}

// Copies are whole files, so a repeat inside one file is not a copy. Two real
// runs can write the same bytes: ts keeps whole seconds, older records carry
// no shift id, and an instant start failure has no session, cost or turns.
func TestStatsKeepsIdenticalLinesWithinOneFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	crash := `{"v":1,"kind":"run","ts":"2026-08-20T09:00:00Z","ended":"2026-08-20T09:00:00Z","repo":"r/r","issue":7,"reason":"implement","attempt":1,"status":"crash","outcome":"nothing"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "r--r.jsonl"), []byte(crash+crash), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	out := stats(t, "-metrics", dir)
	if !hasLine(out, "Read 1 file, 2 records") || strings.Contains(out, "duplicate") {
		t.Errorf("both runs in one file should count:\n%s", out)
	}
}
