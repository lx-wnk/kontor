// Package intake turns new mails and Jira tickets into tasks in the backlog. A
// rule names the source, a filter and the project; the user makes it, never an
// agent. What a mail or ticket says is written by others, so it only ever
// becomes text of a task: nothing in it is read as a command, a field or a
// setting, and no task made here starts by itself.
package intake

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/mailapproval"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

// Where a rule's tasks come from.
const (
	KindMail = "mail"
	KindJira = "jira"
)

const (
	// rulesKey is no registry entry, so no settings surface lists or writes it.
	rulesKey      = "intake.rules"
	checkInterval = 5 * time.Minute
	checkTimeout  = 3 * time.Minute
	// maxWaiting stops a flood of mails from filling the backlog: a rule waits
	// while that many of its tasks were not looked at yet.
	maxWaiting = 25
	maxField   = 200
)

var (
	ErrInvalidRule  = errors.New("invalid rule")
	ErrRuleNotFound = errors.New("rule not found")
	errRuleChanged  = errors.New("intake: the rule changed during the check")
)

// Rule says which new mails or tickets become tasks. It is comparable on
// purpose: a check writes its state only while the rule is still the same.
type Rule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Kind    string `json:"kind"`
	// SourceID is the resource of the mailbox or Jira connection.
	SourceID  string `json:"sourceId"`
	ProjectID string `json:"projectId"`
	// UserID owns the tasks.
	UserID string `json:"userId"`

	// Account may stay empty when the mailbox has only one.
	Account string `json:"account"`
	Folder  string `json:"folder"`
	// From and Subject are parts to look for; empty matches every mail.
	From    string `json:"from"`
	Subject string `json:"subject"`

	// Everyone also takes tickets that are not assigned to the account.
	Everyone    bool   `json:"everyone"`
	JiraProject string `json:"jiraProject"`
}

// State is what a rule remembers between two checks.
type State struct {
	// Ready is false until the first check noted what was there before the rule.
	Ready     bool      `json:"ready"`
	CheckedAt time.Time `json:"checkedAt"`
	Error     string    `json:"error"`
	// Waiting says that the rule stopped at maxWaiting tasks.
	Waiting bool `json:"waiting"`
	// Tasks are the last ones the rule made.
	Tasks []string `json:"tasks"`

	Mail mailapproval.InboxStatus `json:"mail"`

	// Since is when the last complete check for tickets began.
	Since time.Time `json:"since"`
	Known []string  `json:"known"`
}

type storedRule struct {
	Rule  Rule  `json:"rule"`
	State State `json:"state"`
}

// RuleView is a rule with what its last check found.
type RuleView struct {
	Rule
	CheckedAt *time.Time `json:"checkedAt"`
	Error     string     `json:"error"`
	Waiting   bool       `json:"waiting"`
}

// Source is a mailbox or Jira connection a rule can watch.
type Source struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	// AllowedProjects is empty when every project may use it.
	AllowedProjects []string `json:"allowedProjects"`
}

// NewTask is all a mail or ticket turns into. There is no field for a stage or
// an autonomy, so whoever creates it has to choose them.
type NewTask struct {
	Slug, Title, Description, Cwd, ProjectID, SpawnerID, UserID string
	Ticket                                                      repo.TaskTicket
}

// Inbox is an open mail folder; *mailapproval.InboxFolder in production.
type Inbox interface {
	Status(ctx context.Context) (mailapproval.InboxStatus, error)
	Latest(ctx context.Context, count int) ([]mailapproval.InboxMail, error)
	Text(ctx context.Context, uid int64, maxChars int) (string, error)
	Close()
}

// Deps holds everything the service needs.
type Deps struct {
	Settings  repo.AppSettingRepo
	Tasks     repo.TaskRepo
	Projects  repo.ProjectRepo
	Folders   repo.ProjectFolderRepo
	Apps      repo.MCPApplicationRepo
	Jira      tracker.JiraConnections
	HTTP      *http.Client
	OpenInbox func(ctx context.Context, resourceID, account, folder string) (Inbox, error)
	// Create makes the task in the backlog and returns its ID.
	Create func(ctx context.Context, t NewTask) (string, error)
}

// Service stores the rules and checks them.
type Service struct {
	d    Deps
	mu   sync.Mutex // guards the stored rules
	wake chan struct{}
	now  func() time.Time
}

func New(d Deps) *Service {
	return &Service{d: d, wake: make(chan struct{}, 1), now: time.Now}
}

// Run checks every rule until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		s.checkAll(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

func (s *Service) checkAll(ctx context.Context) {
	rules, err := s.load(ctx)
	if err != nil {
		slog.Error("intake: rules not read", "err", err)
		return
	}
	for _, r := range rules {
		if !r.Rule.Enabled || ctx.Err() != nil {
			continue
		}
		if err := s.check(ctx, r); err != nil && !errors.Is(err, errRuleChanged) {
			slog.Error("intake: check not recorded", "rule", r.Rule.ID, "err", err)
		}
	}
}

// userError is a failure whose text the rule shows. Everything else is logged
// only, because it can carry what a server or a sender wrote.
type userError string

func (e userError) Error() string { return string(e) }

func (s *Service) check(ctx context.Context, r storedRule) error {
	runCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	c := &checker{s: s, rule: r.Rule, state: r.State}
	c.state.Waiting = false
	var err error
	if r.Rule.Kind == KindMail {
		err = c.mail(runCtx)
	} else {
		err = c.jira(runCtx)
	}
	if ctx.Err() != nil || errors.Is(err, errRuleChanged) {
		return err
	}
	c.state.CheckedAt, c.state.Error = s.now().UTC(), ""
	if err != nil {
		slog.Warn("intake: check failed", "rule", r.Rule.ID, "err", err)
		c.state.Error = "The check failed. The log has the reason."
		var shown userError
		if errors.As(err, &shown) {
			c.state.Error = string(shown)
		}
	}
	return c.save(ctx)
}

// List returns every rule.
func (s *Service) List(ctx context.Context) ([]RuleView, error) {
	rules, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RuleView, 0, len(rules))
	for _, r := range rules {
		v := RuleView{Rule: r.Rule, Error: r.State.Error, Waiting: r.State.Waiting}
		if !r.State.CheckedAt.IsZero() {
			v.CheckedAt = &r.State.CheckedAt
		}
		out = append(out, v)
	}
	return out, nil
}

// Sources returns the mailboxes and Jira connections a rule can watch.
func (s *Service) Sources(ctx context.Context) ([]Source, error) {
	apps, err := s.d.Apps.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("intake.Sources: %w", err)
	}
	conns, err := s.d.Jira.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("intake.Sources: %w", err)
	}
	out := []Source{}
	for _, app := range apps {
		if mailapproval.IsMailbox(app) {
			out = append(out, Source{Kind: KindMail, ID: app.ResourceID, Name: app.ServerName, AllowedProjects: mcpapps.LimitsOf(app).Projects})
		}
	}
	for _, c := range conns {
		if c.Token != "" {
			out = append(out, Source{Kind: KindJira, ID: c.ID, Name: c.Name, AllowedProjects: c.AllowedProjects})
		}
	}
	for i := range out {
		if out[i].AllowedProjects == nil {
			out[i].AllowedProjects = []string{}
		}
	}
	return out, nil
}

// Save creates the rule, or replaces the one with its ID. Either way it starts
// over: only what arrives from now on becomes a task.
func (s *Service) Save(ctx context.Context, r Rule) (Rule, error) {
	if err := s.validate(ctx, &r); err != nil {
		return Rule{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.load(ctx)
	if err != nil {
		return Rule{}, err
	}
	if r.ID == "" {
		r.ID = uuid.NewString()
		rules = append(rules, storedRule{Rule: r})
	} else {
		i := indexOf(rules, r.ID)
		if i < 0 {
			return Rule{}, ErrRuleNotFound
		}
		r.UserID = rules[i].Rule.UserID
		// The tasks stay, so that saving again does not lift maxWaiting.
		rules[i] = storedRule{Rule: r, State: State{Tasks: rules[i].State.Tasks}}
	}
	if err := s.store(ctx, rules); err != nil {
		return Rule{}, err
	}
	// Checked at once, so that "from now on" does not begin minutes later.
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return r, nil
}

// Delete removes the rule. Its tasks stay.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.load(ctx)
	if err != nil {
		return err
	}
	i := indexOf(rules, id)
	if i < 0 {
		return ErrRuleNotFound
	}
	return s.store(ctx, slices.Delete(rules, i, i+1))
}

func (s *Service) validate(ctx context.Context, r *Rule) error {
	for _, f := range []*string{&r.Account, &r.Folder, &r.From, &r.Subject, &r.JiraProject} {
		*f = strings.TrimSpace(*f)
		if utf8.RuneCountInString(*f) > maxField {
			return fmt.Errorf("%w: a field is longer than %d characters", ErrInvalidRule, maxField)
		}
	}
	switch r.Kind {
	case KindMail:
		r.Folder = cmp.Or(r.Folder, "INBOX")
		r.Everyone, r.JiraProject = false, ""
	case KindJira:
		r.Account, r.Folder, r.From, r.Subject = "", "", "", ""
		r.JiraProject = strings.ToUpper(r.JiraProject)
		if r.JiraProject != "" && !tracker.IsJiraProjectKey(r.JiraProject) {
			return fmt.Errorf("%w: the Jira project is its key, such as ABC", ErrInvalidRule)
		}
	default:
		return fmt.Errorf("%w: unknown kind", ErrInvalidRule)
	}
	if _, err := s.d.Projects.GetByID(ctx, r.ProjectID); err != nil {
		if ent.IsNotFound(err) {
			return fmt.Errorf("%w: choose a project", ErrInvalidRule)
		}
		return fmt.Errorf("intake.validate: %w", err)
	}
	sources, err := s.Sources(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(sources, func(src Source) bool { return src.Kind == r.Kind && src.ID == r.SourceID })
	if i < 0 {
		return fmt.Errorf("%w: choose a mailbox or Jira connection", ErrInvalidRule)
	}
	if allowed := sources[i].AllowedProjects; len(allowed) > 0 && !slices.Contains(allowed, r.ProjectID) {
		return fmt.Errorf("%w: %s is not allowed for this project", ErrInvalidRule, sources[i].Name)
	}
	return nil
}

func indexOf(rules []storedRule, id string) int {
	return slices.IndexFunc(rules, func(r storedRule) bool { return r.Rule.ID == id })
}

func (s *Service) load(ctx context.Context) ([]storedRule, error) {
	raw, ok, err := s.d.Settings.Get(ctx, rulesKey)
	if err != nil || !ok {
		return nil, err
	}
	var rules []storedRule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return nil, fmt.Errorf("intake: read rules: %w", err)
	}
	return rules, nil
}

func (s *Service) store(ctx context.Context, rules []storedRule) error {
	raw, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("intake: store rules: %w", err)
	}
	if _, err := s.d.Settings.Upsert(ctx, rulesKey, string(raw)); err != nil {
		return fmt.Errorf("intake: store rules: %w", err)
	}
	return nil
}
