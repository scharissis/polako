package main

// `status`'s view of design requests: the row and the needs-you clauses.

import "fmt"

// designLine is the `design` row: how many, which, and the label that keeps
// them out of the queue.
func designLine(design []designInfo) string {
	nums := make([]int, len(design))
	for i, d := range design {
		nums[i] = d.number
	}
	return fmt.Sprintf("%s — %s, labelled %s", plural(len(nums), "issue"), issueRefs(nums), designLabel)
}

// designClauses is one needs-you clause per design request. A drain never
// starts one, so a fresh request is the operator's to start; one a design run
// stopped to ask about needs only the answer, since a work shift resumes it
// (design_resume.go).
func designClauses(design []designInfo) []string {
	parts := make([]string, 0, len(design))
	for _, d := range design {
		if d.awaiting {
			parts = append(parts, designResumeHint(d.number))
		} else {
			parts = append(parts, fmt.Sprintf("run polako design -issue %d to write its design doc", d.number))
		}
	}
	return parts
}

// parkedDesignClause is the needs-you clause for a parked design request.
// Clearing needs-human alone moves nothing — `work` leaves design issues
// out — so every form ends with designRunCommand, the same verb unpark's
// next-shift line names (parkNextShift). It never joins the batched "drop
// needs-human to requeue" clause, since there is no queue to go back to.
func parkedDesignClause(it parkListItem) string {
	then := fmt.Sprintf("polako unpark %d, then %s", it.issue, designRunCommand(it.issue))
	if len(it.entries) > 0 {
		return fmt.Sprintf("%s, then %s", it.grantClause(), then)
	}
	clause, ok := parkNeedsYouClause[it.category]
	if !ok {
		clause = "is a parked design request"
	}
	return fmt.Sprintf("#%d %s — %s", it.issue, clause, then)
}
