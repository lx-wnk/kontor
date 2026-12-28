package taskwork

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
)

const (
	// LandingKey is the task metadata key a Landing is stored under.
	LandingKey = "landing"

	KindMerged    = "merged"
	KindDiscarded = "discarded"
)

// Landing records how a task's work was merged or discarded.
type Landing struct {
	Kind        string    `json:"kind"`
	Branch      string    `json:"branch"`
	Target      string    `json:"target"`
	BaseSHA     string    `json:"baseSha"`
	HeadSHA     string    `json:"headSha"`
	MergeSHA    string    `json:"mergeSha"`
	RecoveryRef string    `json:"recoveryRef"`
	At          time.Time `json:"at"`
}

// Outcome is the part of a Landing the client sees; hand-kept parity with
// TaskOutcome in src/features/pipeline/taskWork.ts.
type Outcome struct {
	Kind        string    `json:"kind"`
	Branch      string    `json:"branch"`
	Target      string    `json:"target"`
	At          time.Time `json:"at"`
	RecoveryRef *string   `json:"recoveryRef"`
	// RestoreCommand brings discarded work back; nil when there is nothing to restore.
	RestoreCommand *string `json:"restoreCommand"`
}

// Outcome returns l as the client sees it. dir is any folder of the repository.
func (l *Landing) Outcome(ctx context.Context, dir string) *Outcome {
	if l == nil {
		return nil
	}
	o := &Outcome{Kind: l.Kind, Branch: l.Branch, Target: l.Target, At: l.At}
	if l.RecoveryRef != "" {
		o.RecoveryRef = &l.RecoveryRef
	}
	if command := l.restoreCommand(ctx, dir); command != "" {
		o.RestoreCommand = &command
	}
	return o
}

// restoreCommand is what the user runs to get discarded work back. A branch
// Kontor did not create survived the discard, so its name is taken.
func (l *Landing) restoreCommand(ctx context.Context, dir string) string {
	if l.Kind != KindDiscarded || l.RecoveryRef == "" {
		return ""
	}
	name := l.Branch
	if sha, err := commitSHA(ctx, dir, "refs/heads/"+name); err == nil && sha != "" {
		name += "-restored"
	}
	return "git branch " + ShellWord(name) + " " + l.RecoveryRef
}

var plainWordRE = regexp.MustCompile(`^[A-Za-z0-9._/@+-]+$`)

// ShellWord quotes s, where needed, for a command the user is told to paste.
func ShellWord(s string) string {
	if plainWordRE.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var (
	shaRE         = regexp.MustCompile(`^[0-9a-f]{40,64}$`)
	recoveryRefRE = regexp.MustCompile(`^refs/kontor/discarded/[A-Za-z0-9][A-Za-z0-9_-]*$`)
)

// LandingOf reads the landing recorded on t, or nil. Task metadata is writable
// by clients and these values reach git and a command the user is told to run,
// so a record with an unexpected value counts as none.
func LandingOf(t *ent.Task) *Landing {
	stored, ok := t.Metadata[LandingKey]
	if !ok || stored == nil {
		return nil
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return nil
	}
	var l Landing
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil
	}
	noTarget := l.Target == "" && l.Kind == KindDiscarded
	optionalSHA := func(s string) bool { return s == "" || shaRE.MatchString(s) }
	if (l.Kind != KindMerged && l.Kind != KindDiscarded) ||
		!isBranchName(l.Branch) || (!isBranchName(l.Target) && !noTarget) ||
		!shaRE.MatchString(l.HeadSHA) || !optionalSHA(l.BaseSHA) || !optionalSHA(l.MergeSHA) ||
		(l.RecoveryRef != "" && !recoveryRefRE.MatchString(l.RecoveryRef)) {
		return nil
	}
	return &l
}

func isBranchName(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") &&
		!strings.ContainsFunc(s, func(r rune) bool { return r == ' ' || !unicode.IsPrint(r) })
}
