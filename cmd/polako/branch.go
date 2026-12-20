package main

// Both ends of the issue-N branch naming contract (CLAUDE.md): the skill names
// the branch, the supervisor finds a PR by its head branch. Every site that
// builds or reads the name goes through these two, so -branch-prefix keeps
// working everywhere at once.

import (
	"strconv"
	"strings"
)

// issueBranch is the branch an issue's work lives on: -branch-prefix plus the
// issue number, "issue-42" by default.
func issueBranch(prefix string, n int) string {
	return prefix + strconv.Itoa(n)
}

// issueForBranch reads the issue number back out of a branch name. It is the
// other end of the naming contract the skill holds up: the supervisor finds a
// PR by its head branch, and this finds the issue by the same rule, so
// -branch-prefix keeps working here too.
//
// An empty prefix would match every branch in the repository and read the whole
// name as a number, so it matches nothing instead.
func issueForBranch(branch, prefix string) (int, bool) {
	if prefix == "" {
		return 0, false
	}
	rest, ok := strings.CutPrefix(branch, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}
