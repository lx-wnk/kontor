package parser

import (
	"time"

	"github.com/lx-wnk/kontor/server/internal/proc"
)

// ownRecordSlack covers the whole-second start time of a process.
const ownRecordSlack = 5 * time.Second

// OwnSession returns what the running process pid itself says about its session:
// its record, else only the session ID its command line names. ok is false when
// it says nothing. Unlike ResolveSessionForProcess it never guesses, so it is
// what an action on the process has to ask.
func OwnSession(pid int, configDir string) (session PidSession, ok bool) {
	if rec, found := ReadPidSession(pid, candidateConfigDirs(configDir)); found {
		// A killed process leaves its record behind, and its pid gets used again.
		started, err := proc.StartTime(pid)
		if err == nil && !time.UnixMilli(rec.StartedAt).Before(started.Add(-ownRecordSlack)) {
			return *rec, true
		}
	}
	id := SessionIDFromArgs(proc.Args(pid))
	return PidSession{PID: pid, SessionID: id}, id != ""
}
