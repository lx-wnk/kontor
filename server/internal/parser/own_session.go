package parser

import (
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/proc"
)

// ownRecordSlack covers the whole-second start time of a process.
const ownRecordSlack = 5 * time.Second

// ownRecord returns the record that process pid, started at started, wrote about
// itself, or nil. It is the only place that decides whether a record is trusted.
func ownRecord(pid int, configDir string, started time.Time) *PidSession {
	rec, ok := ReadPidSession(pid, candidateConfigDirs(configDir))
	// A killed process leaves its record behind, and its pid gets used again.
	// The start in ticks tells for sure. The start time does not: on Linux it is
	// counted from the present clock and moves with every correction of it.
	if ok && (sameTicks(rec, pid) || !time.UnixMilli(rec.StartedAt).Before(started.Add(-ownRecordSlack))) {
		return rec
	}
	return nil
}

func sameTicks(rec *PidSession, pid int) bool {
	ticks := proc.StartTicks(pid)
	return ticks != "" && strings.Trim(string(rec.ProcStart), `"`) == ticks
}

// RecordedSession returns what the scanned process recorded about its session,
// or nil. It takes the start from the scan, so it costs no process call.
func RecordedSession(req SessionRequest) *PidSession {
	return ownRecord(req.PID, req.ClaudeConfigDir, time.Now().Add(-time.Duration(req.UptimeSeconds)*time.Second))
}

// OwnSession returns what the running process pid itself says about its session:
// its record, or without any record only the session ID its command line names,
// which a forked session shares with its original. ok is false when it says nothing. Unlike ResolveSessionForProcess it never guesses, so it is
// what an action on the process has to ask.
func OwnSession(pid int, configDir string) (session PidSession, ok bool) {
	if _, recorded := ReadPidSession(pid, candidateConfigDirs(configDir)); recorded {
		if started, err := proc.StartTime(pid); err == nil {
			if rec := ownRecord(pid, configDir, started); rec != nil {
				return *rec, true
			}
		}
		return PidSession{}, false
	}
	id := SessionIDFromArgs(proc.Args(pid))
	return PidSession{PID: pid, SessionID: id}, id != ""
}
