// Package prmerge holds the types of the columns behind the merge of a pull
// request. It imports only the standard library, so that the ent schema can use it.
package prmerge

import (
	"slices"
	"time"
)

// Methods are the ways GitHub merges (project.pr_merge); "" there means that
// Kontor merges nothing.
var Methods = []string{"squash", "merge", "rebase"}

// ValidMethod reports whether method may be stored for a project.
func ValidMethod(method string) bool { return method == "" || slices.Contains(Methods, method) }

// Approval is the user's yes to merging one state of a pull request
// (task.merge_approval). Hand-kept parity with MergeApproval in src/types.ts.
type Approval struct {
	URL     string    `json:"url"`
	HeadSHA string    `json:"headSha"`
	Base    string    `json:"base"`
	At      time.Time `json:"at"`
	// Note is what the merge waits for, or, once Stopped, why it will not happen
	// without another approval.
	Note    string `json:"note,omitempty"`
	Stopped bool   `json:"stopped,omitempty"`
}
