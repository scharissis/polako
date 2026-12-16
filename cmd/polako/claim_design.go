package main

// design's half of claiming (claim.go): the named issue is refused when
// someone else holds it, with the command that takes it over.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// designClaimRefusal is design's check of the issue it was named: one someone
// else holds is refused, naming the command that takes it over. nil with
// claims off, or when the issue is free or already this account's.
func designClaimRefusal(ctx context.Context, cfg config, issue int) error {
	if !cfg.claims || cfg.claimsViewer == "" {
		return nil
	}
	c, err := readClaim(ctx, cfg, issue)
	if err != nil {
		return fmt.Errorf("could not read who holds #%d: %w", issue, err)
	}
	t, ok := c.taken()
	if !ok {
		return nil
	}
	return fmt.Errorf("issue #%d is claimed: %s. %s", issue, takenRefs([]takenInfo{t}), takeOverHint(t, cfg.claimsViewer))
}

// takeOverHint is the command that hands a taken issue to this account's
// polako. Assigned by hand to you alone, adding the label is enough.
func takeOverHint(t takenInfo, viewer string) string {
	n := strconv.Itoa(t.number)
	if t.byHand && len(t.assignees) == 1 && strings.EqualFold(t.assignees[0], viewer) {
		return fmt.Sprintf("You're working it by hand — `gh issue edit %s --add-label %s` hands it to your polako", n, claimsLabel)
	}
	// Every other assignee, as status's hand-over line does: one assigned
	// before you would otherwise still hold the claim after it.
	var remove []string
	for _, a := range t.assignees {
		if !strings.EqualFold(a, viewer) {
			remove = append(remove, a)
		}
	}
	cmd := fmt.Sprintf("gh issue edit %s --remove-assignee %s --add-assignee @me", n, strings.Join(remove, ","))
	if t.byHand {
		cmd += " --add-label " + claimsLabel
	}
	return "To take it over, ask them first, then `" + cmd + "`"
}
