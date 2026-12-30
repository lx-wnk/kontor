// Package tickets holds the types of the ticket columns. It imports nothing, so
// that the ent schema can use it.
package tickets

// What Kontor writes into the tickets of a project's tasks (project.ticket_updates).
const (
	UpdatesOff      = ""
	UpdatesComments = "comments"
	UpdatesFull     = "full" // comments, and the status
)

// ValidUpdates reports whether mode is one of the three.
func ValidUpdates(mode string) bool {
	return mode == UpdatesOff || mode == UpdatesComments || mode == UpdatesFull
}

// Report is what Kontor has written into a task's ticket (task.ticket_report). A
// task gets one when Kontor works on it while its project has updates on, so older
// work is never reported later. Hand-kept parity with TicketReport in src/types.ts.
type Report struct {
	Started     bool   `json:"started,omitempty"`     // the ticket is in progress
	PullRequest string `json:"pullRequest,omitempty"` // the pull request that was commented
	Merged      string `json:"merged,omitempty"`      // the merge that was commented: its pull request or commit
	Rejected    string `json:"rejected,omitempty"`    // a pull request that was closed without a merge
	Closed      bool   `json:"closed,omitempty"`      // the ticket was finished after the merge
	Waiting     bool   `json:"waiting,omitempty"`     // it is not yet, because other tasks work on it
	Error       string `json:"error,omitempty"`       // why the last attempt failed
}
