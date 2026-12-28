package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"
)

// remoteControlEntry is the transcript entry Claude Code writes when a session is
// open to Remote Control. No documented interface: only its type and the claude.ai
// session ID somewhere in it are relied on.
const remoteControlEntry = "bridge-session"

var remoteSessionIDRE = regexp.MustCompile(`\b(?:session|cse)_([A-Za-z0-9]{8,128})`)

// RemoteControlFolders finds the folder on this computer that a Remote Control
// session listed by claude.ai runs in. It remembers what it read: transcripts
// only grow, so each call reads what is new.
type RemoteControlFolders struct {
	mu    sync.Mutex
	files map[string]*remoteControlFile
}

type remoteControlFile struct {
	read               int64
	cwd                string
	ids                []string
	customTitle, title string
}

// RemoteControlMatch looks up folders by claude.ai session ID and, for a session no
// transcript names, by its title.
type RemoteControlMatch struct {
	byID, byTitle map[string]string
}

// Folder returns the folder of a session, or "". Two folders with sessions of the
// same title make that title say nothing.
func (m RemoteControlMatch) Folder(sessionID, title string) string {
	if id := remoteSessionIDRE.FindStringSubmatch(sessionID); id != nil && m.byID[id[1]] != "" {
		return m.byID[id[1]]
	}
	return m.byTitle[strings.TrimSpace(title)]
}

// Match reads the transcripts written since the given time, newest first. When ctx
// ends early the match holds what was read so far, and the next call goes on there.
func (r *RemoteControlFolders) Match(ctx context.Context, since time.Time) RemoteControlMatch {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.files == nil {
		r.files = map[string]*remoteControlFile{}
	}
	m := RemoteControlMatch{byID: map[string]string{}, byTitle: map[string]string{}}
	for _, f := range SessionFiles() {
		if f.ModTime.Before(since) {
			break
		}
		e := r.files[f.Path]
		if e == nil || f.Size < e.read {
			e = &remoteControlFile{}
			r.files[f.Path] = e
		}
		if ctx.Err() == nil && f.Size > e.read {
			e.read, _ = eachLine(ctx, f.Path, e.read, e.line)
		}
		if e.cwd == "" {
			continue
		}
		for _, id := range e.ids {
			if m.byID[id] == "" { // newest first
				m.byID[id] = e.cwd
			}
		}
		title := e.customTitle
		if title == "" {
			title = e.title
		}
		if title == "" {
			continue
		}
		if known, ok := m.byTitle[title]; ok && known != e.cwd {
			m.byTitle[title] = ""
		} else {
			m.byTitle[title] = e.cwd
		}
	}
	return m
}

func (f *remoteControlFile) line(line []byte) bool {
	if f.cwd != "" && !bytes.Contains(line, []byte(remoteControlEntry)) && !bytes.Contains(line, []byte(`Title"`)) {
		return true
	}
	var e struct {
		Type        string `json:"type"`
		CWD         string `json:"cwd"`
		CustomTitle string `json:"customTitle"`
		AiTitle     string `json:"aiTitle"`
	}
	if json.Unmarshal(line, &e) != nil {
		return true
	}
	if f.cwd == "" {
		f.cwd = e.CWD
	}
	if e.CustomTitle != "" {
		f.customTitle = strings.TrimSpace(e.CustomTitle)
	}
	if e.AiTitle != "" {
		f.title = strings.TrimSpace(e.AiTitle)
	}
	if e.Type == remoteControlEntry {
		for _, id := range remoteSessionIDRE.FindAllSubmatch(line, -1) {
			f.ids = append(f.ids, string(id[1]))
		}
	}
	return true
}
