package main

import (
	"context"
	"slices"
	"testing"
)

// The parser keeps the repo's own Dependabot PRs, in number order, each with
// the same check verdict the issue-branch table would give it.
func TestParseDependabotPRs(t *testing.T) {
	t.Parallel()
	raw := []byte(`[
		{"number":12,"title":"Bump the actions group with 2 updates","headRefName":"dependabot/github_actions/actions-abc",
		 "headRefOid":"aaa","isCrossRepository":false,"url":"u12",
		 "statusCheckRollup":[{"name":"test","status":"COMPLETED","conclusion":"FAILURE"},
		                      {"context":"ci\u001b]8;;http://x\u0007/lint","state":"FAILURE"},
		                      {"name":"vet","status":"COMPLETED","conclusion":"SUCCESS"}]},
		{"number":9,"title":"Bump x from 1.0 to 1.1","headRefName":"dependabot/go_modules/x-1.1",
		 "headRefOid":"bbb","isCrossRepository":false,"url":"u9",
		 "statusCheckRollup":[{"name":"test","status":"COMPLETED","conclusion":"SUCCESS"}]},
		{"number":10,"title":"Bump y\u001b[31m from 2 to 3","headRefName":"dependabot/npm/y-3",
		 "headRefOid":"ccc","isCrossRepository":false,"url":"u10",
		 "statusCheckRollup":[{"name":"test","status":"IN_PROGRESS","conclusion":""}]},
		{"number":11,"title":"Bump z","headRefName":"dependabot/npm/z","headRefOid":"ddd",
		 "isCrossRepository":true,"url":"u11","statusCheckRollup":[]}
	]`)
	prs, err := parseDependabotPRs(raw)
	if err != nil {
		t.Fatalf("parseDependabotPRs: %v", err)
	}
	var numbers []int
	for _, p := range prs {
		numbers = append(numbers, p.number)
	}
	if want := []int{9, 10, 12}; !slices.Equal(numbers, want) {
		t.Fatalf("numbers = %v, want %v (sorted, cross-repo #11 dropped)", numbers, want)
	}
	cells := map[int]string{}
	for _, p := range prs {
		cells[p.number] = p.checksCell()
	}
	for n, want := range map[int]string{9: "passing", 10: "pending", 12: "failing (test, ci/lint)"} {
		if cells[n] != want {
			t.Errorf("#%d checks = %q, want %q", n, cells[n], want)
		}
	}
	if want := "Bump y from 2 to 3"; prs[1].title != want {
		t.Errorf("title = %q, want %q: a control sequence must not reach the terminal", prs[1].title, want)
	}
	if prs[0].branch != "dependabot/go_modules/x-1.1" || prs[0].head != "bbb" || prs[0].url != "u9" {
		t.Errorf("#9 = %+v, want its branch, head and url", prs[0])
	}
}

func TestParseDependabotPRsRejectsGarbage(t *testing.T) {
	t.Parallel()
	if _, err := parseDependabotPRs([]byte("not json")); err == nil {
		t.Fatal("parseDependabotPRs accepted a payload that is not JSON")
	}
}

// listDependabotPRs asks gh for the app's PRs alone: one by the viewer on a
// non-issue branch stays out.
func TestListDependabotPRsAsksForTheAppsPRs(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		PRs: map[string]*fakePR{
			"dependabot/github_actions/x": {Number: 20, State: "OPEN", Author: dependabotAuthor,
				Title: "Bump x from 1 to 2", Checks: []string{"SUCCESS"}},
			"dependabot/closed": {Number: 19, State: "MERGED", Author: dependabotAuthor},
			"hotfix":            {Number: 21, State: "OPEN"},
		},
	})
	prs, err := listDependabotPRs(context.Background(), cfg)
	if err != nil {
		t.Fatalf("listDependabotPRs: %v", err)
	}
	if len(prs) != 1 || prs[0].number != 20 || prs[0].checks != checksPassing || prs[0].title != "Bump x from 1 to 2" {
		t.Fatalf("prs = %+v, want only open #20, passing", prs)
	}
}
