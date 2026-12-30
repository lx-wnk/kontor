// Package projectcheck holds what a project's own commands gave, as a stage run
// stores it: its checks (server/internal/pipeline/project_check.go) and starting
// its app for a picture (try_out.go there).
package projectcheck

import "time"

// Status of a check. Error means that it never ran, so it says nothing about the work.
const (
	StatusRunning = "running"
	StatusPassed  = "passed"
	StatusFailed  = "failed"
	StatusError   = "error"
)

// Result is what Kontor saw when it ran a project's check command itself;
// hand-kept parity with ProjectCheck in src/types.ts.
type Result struct {
	Status    string     `json:"status"`
	Command   string     `json:"command"`          // with known secrets masked
	Detail    string     `json:"detail,omitempty"` // why it did not pass
	Output    string     `json:"output,omitempty"` // the end of what it printed, cleaned
	Path      string     `json:"path,omitempty"`   // the page of the app that was opened
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt"`
}
