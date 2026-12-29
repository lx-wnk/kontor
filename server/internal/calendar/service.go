package calendar

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-ical"
	"github.com/google/uuid"

	"github.com/lx-wnk/kontor/server/internal/httputil"
)

const (
	// KeyFeeds holds the iCal links as JSON. It is a secret: whoever has such a link can read the calendar.
	KeyFeeds = "calendar.feeds"
	// KeyMac switches the calendars of this Mac on.
	KeyMac = "calendar.mac"
	// KeyMacHidden lists the calendars of this Mac that are not shown.
	KeyMacHidden = "calendar.macHidden"

	feedTimeout = 15 * time.Second
	feedMaxAge  = 10 * time.Minute
	maxFeedSize = 20 << 20
	maxFeeds    = 20
)

// InputError is a mistake in what the user entered, worded for them.
type InputError struct{ msg string }

func (e InputError) Error() string { return e.msg }

// Settings is what the service needs of settings.Service.
type Settings interface {
	Bool(key string) bool
	StringSlice(key string) []string
	Secret(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
}

type feed struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type loaded struct {
	cal *ical.Calendar
	at  time.Time
}

// Service reads both kinds of source.
type Service struct {
	settings Settings
	client   *http.Client

	saving sync.Mutex // one change of the list of links at a time
	mu     sync.Mutex // guards cache
	cache  map[string]loaded
}

// New builds a Service that fetches links from public addresses only.
func New(settings Settings) *Service {
	return &Service{settings: settings, cache: map[string]loaded{}, client: &http.Client{
		Timeout:   feedTimeout,
		Transport: httputil.TransportTo(httputil.PublicAddress),
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) >= 5 {
				return errors.New("the link redirects to an address Kontor does not follow")
			}
			return nil
		},
	}}
}

// Sources is what the settings show. A link is never sent back, only its host.
type Sources struct {
	Mac   MacSource    `json:"mac"`
	Feeds []FeedSource `json:"feeds"`
}

// MacSource is the state of the calendars of this Mac.
type MacSource struct {
	// Available is false unless the macOS app hosts the server.
	Available bool          `json:"available"`
	Access    Access        `json:"access,omitempty"`
	On        bool          `json:"on"`
	Calendars []MacCalendar `json:"calendars"`
	Error     string        `json:"error,omitempty"`
}

// MacCalendar is a calendar of this Mac and whether the user hid it.
type MacCalendar struct {
	NativeCalendar
	Hidden bool `json:"hidden"`
}

// FeedSource is an iCal link without its secret part.
type FeedSource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
}

// Sources reports what is connected.
func (s *Service) Sources(ctx context.Context) (Sources, error) {
	out := Sources{Mac: MacSource{Calendars: []MacCalendar{}}, Feeds: []FeedSource{}}
	feeds, err := s.feeds(ctx)
	if err != nil {
		return out, err
	}
	for _, f := range feeds {
		host := ""
		if u, err := url.Parse(f.URL); err == nil {
			host = u.Hostname()
		}
		out.Feeds = append(out.Feeds, FeedSource{ID: f.ID, Name: f.Name, Host: host})
	}
	n := native.Load()
	if n == nil {
		return out, nil
	}
	out.Mac.Available, out.Mac.Access, out.Mac.On = true, n.Access(), s.settings.Bool(KeyMac)
	if !out.Mac.On || out.Mac.Access != AccessGranted {
		return out, nil
	}
	calendars, err := n.Calendars()
	if err != nil {
		out.Mac.Error = err.Error()
		return out, nil
	}
	hidden := s.settings.StringSlice(KeyMacHidden)
	for _, c := range calendars {
		out.Mac.Calendars = append(out.Mac.Calendars, MacCalendar{NativeCalendar: c, Hidden: slices.Contains(hidden, c.ID)})
	}
	return out, nil
}

// ConnectMac asks macOS for access and switches the source on once the user allowed it.
// A caller that leaves does not cancel the question.
func (s *Service) ConnectMac(ctx context.Context) error {
	n := native.Load()
	if n == nil {
		return InputError{"The calendars of this Mac can only be read by the Kontor app for macOS."}
	}
	answer := make(chan error, 1)
	go func() {
		if n.Request() != AccessGranted {
			answer <- InputError{ErrDenied.Error() + "."}
			return
		}
		answer <- s.settings.Set(context.WithoutCancel(ctx), KeyMac, strconv.FormatBool(true))
	}()
	select {
	case err := <-answer:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Agenda is what lies in a window of time.
type Agenda struct {
	// Connected is false while there is no source at all.
	Connected bool    `json:"connected"`
	Events    []Event `json:"events"`
	// Problems says which source is missing or out of date, and why.
	Problems []string `json:"problems"`
}

// Agenda reads every source. One that fails becomes a problem and does not hide the others.
func (s *Service) Agenda(ctx context.Context, from, to time.Time, loc *time.Location) (Agenda, error) {
	out := Agenda{Events: []Event{}, Problems: []string{}}
	feeds, err := s.feeds(ctx)
	if err != nil {
		return out, err
	}
	if n := native.Load(); n != nil && s.settings.Bool(KeyMac) {
		out.Connected = true
		events, err := macEvents(n, s.settings.StringSlice(KeyMacHidden), from, to, loc)
		if err != nil {
			out.Problems = append(out.Problems, err.Error()+".")
		}
		out.Events = append(out.Events, events...)
	}
	out.Connected = out.Connected || len(feeds) > 0

	errs := make([]error, len(feeds))
	calendars := make([]*ical.Calendar, len(feeds))
	var wg sync.WaitGroup
	for i, f := range feeds {
		wg.Go(func() { calendars[i], errs[i] = s.load(ctx, f) })
	}
	wg.Wait()
	for i, f := range feeds {
		if errs[i] != nil {
			out.Problems = append(out.Problems, fmt.Sprintf("%s: %s.", f.Name, errs[i]))
		}
		if calendars[i] != nil {
			out.Events = append(out.Events, icalEvents(calendars[i], f.ID, f.Name, from, to, loc)...)
		}
	}
	slices.SortStableFunc(out.Events, func(a, b Event) int {
		return cmp.Or(a.Start.Compare(b.Start), a.End.Compare(b.End), cmp.Compare(a.Title, b.Title))
	})
	return out, nil
}

func macEvents(n *Native, hidden []string, from, to time.Time, loc *time.Location) ([]Event, error) {
	if n.Access() != AccessGranted {
		return nil, ErrDenied
	}
	all, err := n.Events(from, to)
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, e := range all {
		ev := e.event(loc)
		if !slices.Contains(hidden, e.CalendarID) && overlaps(ev.Start, ev.End, from, to) {
			out = append(out, ev)
		}
	}
	return out, nil
}

// AddFeed saves a link once it was read successfully.
func (s *Service) AddFeed(ctx context.Context, name, raw string) error {
	link, err := feedURL(raw)
	if err != nil {
		return err
	}
	cal, err := s.fetch(ctx, link)
	if err != nil {
		return InputError{fmt.Sprintf("The calendar could not be read: %s.", err)}
	}
	f := feed{ID: uuid.NewString(), Name: strings.TrimSpace(name), URL: link}
	if f.Name == "" {
		f.Name = text(cal.Component, "X-WR-CALNAME")
	}
	if f.Name == "" {
		f.Name = "Calendar"
	}
	err = s.change(ctx, func(feeds []feed) ([]feed, error) {
		if len(feeds) >= maxFeeds {
			return nil, InputError{fmt.Sprintf("Kontor reads at most %d calendar links.", maxFeeds)}
		}
		if slices.ContainsFunc(feeds, func(o feed) bool { return o.URL == link }) {
			return nil, InputError{"This calendar link is already saved."}
		}
		return append(feeds, f), nil
	})
	if err == nil {
		s.remember(f, cal)
	}
	return err
}

// RemoveFeed forgets a link.
func (s *Service) RemoveFeed(ctx context.Context, id string) error {
	return s.change(ctx, func(feeds []feed) ([]feed, error) {
		return slices.DeleteFunc(feeds, func(f feed) bool { return f.ID == id }), nil
	})
}

func (s *Service) change(ctx context.Context, edit func([]feed) ([]feed, error)) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	feeds, err := s.feeds(ctx)
	if err != nil {
		return err
	}
	if feeds, err = edit(feeds); err != nil {
		return err
	}
	value := ""
	if len(feeds) > 0 {
		raw, err := json.Marshal(feeds)
		if err != nil {
			return err
		}
		value = string(raw)
	}
	return s.settings.Set(ctx, KeyFeeds, value)
}

func (s *Service) feeds(ctx context.Context) ([]feed, error) {
	raw, err := s.settings.Secret(ctx, KeyFeeds)
	if err != nil || raw == "" {
		return nil, err
	}
	var feeds []feed
	if err := json.Unmarshal([]byte(raw), &feeds); err != nil {
		return nil, errors.New("the saved calendar links cannot be read") // the value stays out of the message
	}
	return feeds, nil
}

// feedURL accepts https and the webcal links calendar apps hand out.
func feedURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return "", InputError{"Enter the full calendar link. It starts with https:// or webcal://."}
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "webcal", "webcals":
		u.Scheme = "https"
		return u.String(), nil
	}
	return "", InputError{"The calendar link must start with https:// or webcal://."}
}

// load returns a copy at most feedMaxAge old. When fetching fails it returns the last one with the error.
func (s *Service) load(ctx context.Context, f feed) (*ical.Calendar, error) {
	s.mu.Lock()
	last := s.cache[f.ID]
	s.mu.Unlock()
	if last.cal != nil && time.Since(last.at) < feedMaxAge {
		return last.cal, nil
	}
	cal, err := s.fetch(ctx, f.URL)
	if err != nil {
		return last.cal, err
	}
	s.remember(f, cal)
	return cal, nil
}

func (s *Service) remember(f feed, cal *ical.Calendar) {
	s.mu.Lock()
	s.cache[f.ID] = loaded{cal, time.Now()}
	s.mu.Unlock()
}

// fetch keeps the link out of its errors: it is a credential.
func (s *Service) fetch(ctx context.Context, link string) (*ical.Calendar, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, errors.New("the link is not valid")
	}
	req.Header.Set("User-Agent", "Kontor")
	req.Header.Set("Accept", "text/calendar, */*;q=0.1")
	resp, err := s.client.Do(req)
	if err != nil {
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err
		}
		if errors.Is(err, httputil.ErrNotPublic) {
			return nil, httputil.ErrNotPublic
		}
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	if !httputil.Is2xx(resp.StatusCode) {
		return nil, fmt.Errorf("the server answered HTTP %d", resp.StatusCode)
	}
	body := &io.LimitedReader{R: resp.Body, N: maxFeedSize + 1}
	cal, err := ical.NewDecoder(body).Decode()
	switch {
	case body.N <= 0:
		return nil, fmt.Errorf("the calendar is larger than %d MB", maxFeedSize>>20)
	case err != nil:
		return nil, errors.New("the link does not lead to an iCal calendar")
	}
	return cal, nil
}
