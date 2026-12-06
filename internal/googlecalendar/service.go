package googlecalendar

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/adaptive-scale/listodo/internal/model"
	"golang.org/x/oauth2"
)

const scope = "https://www.googleapis.com/auth/calendar.events.owned"

type storage interface {
	GoogleCalendarConnection() (string, error)
	SaveGoogleCalendarConnection(previous, next string) error
	Tasks() ([]model.Task, error)
}

type Client struct {
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
}

type connection struct {
	Client    Client
	Workspace string
	Token     *oauth2.Token
}

type authorization struct {
	state, verifier, link string
	expires               time.Time
	config                oauth2.Config
	exchanging            bool
	previous              string
	connection            connection
}

type Status struct {
	Configured   bool   `json:"configured"`
	Connected    bool   `json:"connected"`
	AuthorizeURL string `json:"authorizeUrl,omitempty"`
	Syncing      bool   `json:"syncing"`
	LastSync     string `json:"lastSync,omitempty"`
	Count        int    `json:"count"`
	Error        string `json:"error,omitempty"`
}

type Service struct {
	store                storage
	http                 *http.Client
	endpoint             oauth2.Endpoint
	eventsURL, revokeURL string
	wake                 chan struct{}

	mu                sync.Mutex
	pending           *authorization
	cancelSync        context.CancelFunc
	queued            bool
	lastSync, message string
	count             int
}

func New(db storage) *Service {
	return &Service{
		store: db, http: &http.Client{Timeout: 20 * time.Second},
		endpoint:  oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams},
		eventsURL: "https://www.googleapis.com/calendar/v3/calendars/primary/events",
		revokeURL: "https://oauth2.googleapis.com/revoke", wake: make(chan struct{}, 1),
	}
}

func (s *Service) read() (connection, string, error) {
	raw, err := s.store.GoogleCalendarConnection()
	var c connection
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &c)
	}
	return c, raw, err
}

func (s *Service) save(previous string, c connection) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.store.SaveGoogleCalendarConnection(previous, string(b))
}

func (s *Service) config(client Client) oauth2.Config {
	return oauth2.Config{ClientID: client.ID, ClientSecret: client.Secret, Endpoint: s.endpoint, Scopes: []string{scope}}
}

func (s *Service) expirePending() {
	if s.pending != nil && time.Now().After(s.pending.expires) {
		s.pending = nil
		s.message = "Google sign-in expired. Connect again to continue."
	}
}

func (s *Service) Status() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expirePending()
	c, _, err := s.read()
	v := Status{Configured: c.Client.ID != "", Connected: c.Token != nil, Syncing: s.cancelSync != nil || s.queued, LastSync: s.lastSync, Count: s.count, Error: s.message}
	if s.pending != nil {
		v.AuthorizeURL = s.pending.link
	}
	return v, err
}

func (s *Service) Begin(redirect string, uploaded *Client) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, raw, err := s.read()
	if err != nil {
		return err
	}
	if c.Token != nil {
		return errors.New("Disconnect the current Google Calendar first")
	}
	if uploaded != nil {
		c.Client = *uploaded
	}
	if !strings.HasSuffix(c.Client.ID, ".apps.googleusercontent.com") || c.Client.Secret == "" {
		return errors.New("Choose Google OAuth client JSON for a Desktop app")
	}
	if c.Workspace == "" {
		c.Workspace = model.ID()
	}
	cfg := s.config(c.Client)
	cfg.RedirectURL = redirect
	p := &authorization{state: model.ID(), verifier: oauth2.GenerateVerifier(), expires: time.Now().Add(10 * time.Minute), config: cfg, connection: c, previous: raw}
	p.link = cfg.AuthCodeURL(p.state, oauth2.S256ChallengeOption(p.verifier), oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent select_account"))
	s.pending, s.message = p, ""
	return nil
}

func (s *Service) Finish(ctx context.Context, state, code, denial string) error {
	s.mu.Lock()
	s.expirePending()
	p := s.pending
	if p == nil || state != p.state || p.exchanging {
		s.mu.Unlock()
		return errors.New("This sign-in link is no longer valid. Return to Listodo and connect again")
	}
	if denial != "" || code == "" {
		s.pending = nil
		s.message = "Google Calendar was not connected."
		s.mu.Unlock()
		return errors.New("Google Calendar was not connected. You can return to Listodo")
	}
	p.exchanging = true
	s.mu.Unlock()
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.http)
	token, exchangeErr := p.config.Exchange(ctx, code, oauth2.VerifierOption(p.verifier))

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != p {
		return errors.New("This Google sign-in was cancelled")
	}
	s.pending = nil
	var err error
	switch {
	case exchangeErr != nil:
		err = errors.New("Google sign-in failed. Check your desktop client credentials and try again")
	case token.RefreshToken == "":
		err = errors.New("Google did not grant offline access. Connect again and approve calendar access")
	default:
		if granted, ok := token.Extra("scope").(string); ok && !strings.Contains(" "+granted+" ", " "+scope+" ") {
			err = errors.New("Google Calendar permission was not granted. Connect again to approve it")
		} else {
			p.connection.Token = token
			err = s.save(p.previous, p.connection)
		}
	}
	if err != nil {
		s.message = err.Error()
		return err
	}
	s.enqueue()
	return nil
}

// enqueue is called with mu held. One worker handles startup, periodic, and manual syncs.
func (s *Service) enqueue() {
	s.queued = true
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) SyncNow() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, _, err := s.read()
	if err != nil {
		return err
	}
	if c.Token == nil {
		return errors.New("Connect Google Calendar first")
	}
	if s.cancelSync == nil {
		s.enqueue()
	}
	return nil
}

func (s *Service) Disconnect(ctx context.Context) error {
	s.mu.Lock()
	c, previous, err := s.read()
	token := c.Token
	if err == nil && token != nil {
		c.Token = nil
		err = s.save(previous, c)
	}
	if err == nil {
		s.pending = nil
		if s.cancelSync != nil {
			s.cancelSync()
		}
		s.lastSync, s.message, s.count, s.queued = "", "", 0, false
	}
	s.mu.Unlock()
	if err != nil || token == nil {
		return err
	}

	body := url.Values{"token": {token.RefreshToken}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.revokeURL, strings.NewReader(body))
	if err == nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, requestErr := s.http.Do(req)
		if requestErr == nil {
			defer res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
	}
	return errors.New("Disconnected on this device. To revoke the Google grant, remove Listodo from your Google Account connections")
}

func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	s.sync(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C:
		}
		if ctx.Err() == nil {
			s.sync(ctx)
		}
	}
}

func (s *Service) sync(parent context.Context) {
	s.mu.Lock()
	s.queued = false
	c, raw, err := s.read()
	if err != nil || c.Token == nil {
		if err != nil {
			s.message = err.Error()
		}
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancelSync = cancel
	s.mu.Unlock()

	count, err := s.publish(ctx, raw, c)
	s.mu.Lock()
	if ctx.Err() == nil {
		if err == nil {
			s.count, s.lastSync, s.message = count, time.Now().Format(time.RFC3339), ""
		} else {
			s.message = err.Error()
		}
	}
	cancel()
	s.cancelSync = nil
	s.mu.Unlock()
}

func (s *Service) publish(ctx context.Context, raw string, c connection) (int, error) {
	cfg := s.config(c.Client)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.http)
	source := cfg.TokenSource(ctx, c.Token)
	token, err := source.Token()
	if err != nil {
		var failure *oauth2.RetrieveError
		if errors.As(err, &failure) && failure.ErrorCode == "invalid_grant" {
			return 0, errors.New("Google authorization expired. Disconnect and sign in again")
		}
		return 0, errors.New("Could not refresh Google Calendar access. Listodo will retry")
	}
	if token.AccessToken != c.Token.AccessToken || token.RefreshToken != c.Token.RefreshToken || !token.Expiry.Equal(c.Token.Expiry) {
		c.Token = token
		if err := s.save(raw, c); err != nil {
			return 0, err
		}
	}
	tasks, err := s.store.Tasks()
	if err != nil {
		return 0, err
	}
	client := oauth2.NewClient(ctx, oauth2.StaticTokenSource(token))
	return (calendarAPI{client: client, eventsURL: s.eventsURL}).reconcile(ctx, c.Workspace, tasks)
}
