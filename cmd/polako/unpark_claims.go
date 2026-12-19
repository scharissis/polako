package main

// unpark's half of claims (docs/designs/done/shared-backlog.md, ticket 7): with
// claims on, a park comment from the issue's claim holder is trusted the way
// this account's own is, and a parked issue someone else holds says so.

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// theirs reports whether someone else's claim holds it, known or not: this
// account's shift won't work it.
func (it parkListItem) theirs() bool {
	return it.claimedBy != "" || len(it.claimUnread) > 0
}

// grantClause is the needs-you line's "grant X" for its entries — asked of
// the holder when the claim is someone else's.
func (it parkListItem) grantClause() string {
	entries := strings.Join(it.entries, ", ")
	if it.claimedBy != "" {
		return fmt.Sprintf("ask %s to grant %s", it.claimedBy, entries)
	}
	return fmt.Sprintf("grant %s or fix the skill", entries)
}

// readParkHolder is readParkListItem's labels read widened for claims: the
// design label, and who holds the issue's claim. A teammate's park comment is
// trusted only from the holder, and only Triage or above can make someone
// that, so a stranger's forged footer still counts for nothing. Best-effort:
// a read that fails leaves no holder, which trusts nobody new. unread is the
// assignees of a claimed issue whose holder couldn't be told.
func readParkHolder(ctx context.Context, cfg config, issue int, viewer string) (design bool, holder string, unread []string) {
	out, err := retryRead(ctx, cfg, fmt.Sprintf("checking #%d's labels", issue), func() ([]byte, error) {
		return gh(ctx, cfg, "issue", "view", strconv.Itoa(issue), "--json", "labels,assignees")
	})
	if err != nil {
		return false, "", nil
	}
	var is ghIssue
	if err := json.Unmarshal(out, &is); err != nil {
		return false, "", nil
	}
	is.Number = issue
	design = is.hasLabel(designLabel)
	if !is.hasLabel(claimsLabel) {
		// Assigned without the label is someone working it by hand: no claim.
		return design, "", nil
	}
	v := claimView{on: true, viewer: viewer}
	current := make([]string, len(is.Assignees))
	for i, a := range is.Assignees {
		current[i] = a.Login
	}
	if len(current) >= 2 {
		if h, err := claimHolder(ctx, cfg, issue, current); err == nil {
			v.holders = map[int]string{issue: h}
		}
	}
	holder = v.holder(is)
	if holder == "" && len(current) > 0 {
		// The queue treats an unknown holder as taken (claimView.taken), so
		// this row mustn't read as ours.
		unread = current
	}
	return design, holder, unread
}
