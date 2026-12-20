package main

import "testing"

// The two ends of the issue-N contract have to agree, for the default prefix
// and for any -branch-prefix an operator picks.
func TestIssueBranchRoundTrip(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{"issue-", "polako/issue-"} {
		for _, n := range []int{1, 42, 996} {
			branch := issueBranch(prefix, n)
			got, ok := issueForBranch(branch, prefix)
			if !ok || got != n {
				t.Errorf("issueForBranch(issueBranch(%q, %d)) = %d, %v; want %d, true (branch %q)", prefix, n, got, ok, n, branch)
			}
		}
	}
	if got := issueBranch("issue-", 7); got != "issue-7" {
		t.Errorf("issueBranch(%q, 7) = %q; want %q", "issue-", got, "issue-7")
	}
}
