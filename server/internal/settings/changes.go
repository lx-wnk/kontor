package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Who made a change.
const (
	BySession = "session"
	ByUser    = "you"
)

// What a change means for the value in force now.
const (
	StateActive   = "active"   // the setting still has the value the change set
	StateUndone   = "undone"   // the setting is back at the value from before
	StateReplaced = "replaced" // something else changed it since
)

const (
	// changesKey is no registry entry, so no settings surface lists or writes it.
	changesKey = "settings.changes"
	maxChanges = 50
)

// ErrChangeNotFound reports an unknown change, or that there is nothing to undo.
var ErrChangeNotFound = errors.New("settings: no such change")

// Change is one recorded change of an adjustable setting.
type Change struct {
	ID     string    `json:"id"`
	Key    string    `json:"key"`
	Before string    `json:"before"`
	After  string    `json:"after"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	// Undoes is the change this one took back.
	Undoes string `json:"undoes,omitempty"`
	// State is computed on every read, never stored.
	State string `json:"state,omitempty"`
}

// Changes changes adjustable settings for the Kontor session and remembers the
// value from before, so each change can be undone. Undoing is itself a recorded
// change: also what the user edited by hand in between can be brought back.
type Changes struct {
	svc      *Service
	onChange func(Change)
	// OwnTile reports whether widget is an own tile; nil means there are none.
	OwnTile func(ctx context.Context, widget string) (bool, error)
	mu      sync.Mutex
}

// NewChanges builds a Changes on svc. onChange runs after every recorded change.
func NewChanges(svc *Service, onChange func(Change)) *Changes {
	return &Changes{svc: svc, onChange: onChange}
}

// Current returns the value of key in force now.
func (c *Changes) Current(key string) string { return c.svc.String(key) }

// List returns the recorded changes, newest first.
func (c *Changes) List(ctx context.Context) ([]Change, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.load(ctx)
}

// Set changes key for the Kontor session. It returns nil when key already has that value.
func (c *Changes) Set(ctx context.Context, key, value string) (*Change, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	def, ok := Lookup(key)
	if !ok || def.Adjustable == "" {
		return nil, &ValidationError{Err: fmt.Errorf("%q cannot be changed from the session; the user changes it in Settings", key)}
	}
	if key == LayoutKey {
		if err := checkPlaceable(value, func(widget string) (bool, error) {
			if c.OwnTile == nil {
				return false, nil
			}
			return c.OwnTile(ctx, widget)
		}); err != nil {
			return nil, &ValidationError{Err: err}
		}
	}
	return c.apply(ctx, Change{Key: key, After: value, By: BySession})
}

// Undo puts back the value from before the change id. An empty id means the
// session's newest change that is still in force.
func (c *Changes) Undo(ctx context.Context, id, by string) (*Change, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, err := c.load(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(ch Change) bool {
		if id == "" {
			return ch.By == BySession && ch.Undoes == "" && ch.State == StateActive
		}
		return ch.ID == id
	})
	if i < 0 {
		return nil, ErrChangeNotFound
	}
	return c.apply(ctx, Change{Key: list[i].Key, After: list[i].Before, By: by, Undoes: list[i].ID})
}

func (c *Changes) apply(ctx context.Context, ch Change) (*Change, error) {
	def, ok := Lookup(ch.Key)
	if !ok {
		return nil, &ValidationError{Err: fmt.Errorf("unknown key %q", ch.Key)}
	}
	if err := def.Validate(ch.After); err != nil {
		return nil, &ValidationError{Err: err}
	}
	ch.Before = c.svc.String(ch.Key)
	if ch.Before == ch.After {
		return nil, nil
	}
	list, err := c.load(ctx)
	if err != nil {
		return nil, err
	}
	ch.ID, ch.At = uuid.NewString(), time.Now().UTC()
	// Recorded first: a change without a way back is worse than a record of one that failed.
	if err := c.save(ctx, append([]Change{ch}, list...)); err != nil {
		return nil, err
	}
	if err := c.svc.Set(ctx, ch.Key, ch.After); err != nil {
		return nil, errors.Join(err, c.save(context.WithoutCancel(ctx), list))
	}
	ch.State = StateActive
	if c.onChange != nil {
		c.onChange(ch)
	}
	return &ch, nil
}

func (c *Changes) load(ctx context.Context) ([]Change, error) {
	raw, ok, err := c.svc.repo.Get(ctx, changesKey)
	if err != nil {
		return nil, fmt.Errorf("settings: read changes: %w", err)
	}
	list := []Change{}
	if !ok {
		return list, nil
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("settings: read changes: %w", err)
	}
	for i := range list {
		switch c.svc.String(list[i].Key) {
		case list[i].After:
			list[i].State = StateActive
		case list[i].Before:
			list[i].State = StateUndone
		default:
			list[i].State = StateReplaced
		}
	}
	return list, nil
}

func (c *Changes) save(ctx context.Context, list []Change) error {
	list = slices.Clone(list[:min(len(list), maxChanges)])
	for i := range list {
		list[i].State = ""
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return fmt.Errorf("settings: write changes: %w", err)
	}
	if err := c.svc.repo.Set(ctx, changesKey, string(raw)); err != nil {
		return fmt.Errorf("settings: write changes: %w", err)
	}
	return nil
}

// Adjustables returns the settings the Kontor session may change, by key.
func Adjustables() []Definition {
	var out []Definition
	for _, d := range definitions {
		if d.Adjustable != "" {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b Definition) int { return strings.Compare(a.Key, b.Key) })
	return out
}
