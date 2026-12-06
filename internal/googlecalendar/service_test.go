package googlecalendar

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/adaptive-scale/listodo/internal/model"
	"github.com/adaptive-scale/listodo/internal/store"
	"golang.org/x/oauth2"
)

func TestCalendarAuthorizationAndSyncLifecycle(t *testing.T) {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	challenge := ""
	remote := map[string]event{}
	mutations, refreshes, revocations := 0, 0, 0
	failListing := false
	var filter string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.FormValue("client_secret") != "test-secret" {
			t.Error("missing client credential")
		}
		if r.FormValue("grant_type") == "refresh_token" {
			refreshes++
			if r.FormValue("refresh_token") != "offline-token" {
				t.Error("wrong refresh token")
			}
			fmt.Fprint(w, `{"access_token":"fresh-token","expires_in":3600,"token_type":"Bearer"}`)
			return
		}
		hash := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(hash[:]) != challenge || r.FormValue("code") != "approved" || r.FormValue("redirect_uri") != "http://127.0.0.1:1234/google-calendar/callback" {
			t.Error("incorrect PKCE exchange")
		}
		fmt.Fprint(w, `{"access_token":"initial-token","refresh_token":"offline-token","expires_in":1,"token_type":"Bearer"}`)
	})
	mux.HandleFunc("POST /revoke", func(w http.ResponseWriter, r *http.Request) {
		revocations++
		if r.FormValue("token") != "offline-token" {
			t.Error("wrong token revoked")
		}
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fresh-token" {
			t.Error("wrong access token")
		}
		switch r.Method {
		case "GET":
			if failListing {
				w.WriteHeader(503)
				return
			}
			q := r.URL.Query()
			workspace := strings.TrimPrefix(q.Get("privateExtendedProperty"), "listodoWorkspace=")
			if workspace == "" || workspace == q.Get("privateExtendedProperty") {
				t.Error("unscoped calendar read")
			}
			filter = workspace
			if q.Get("pageToken") == "" {
				// Even an unexpected untagged result must be preserved.
				fmt.Fprint(w, `{"nextPageToken":"second","items":[{"id":"personal","summary":"Dentist"}]}`)
				return
			}
			items := []event{}
			for _, e := range remote {
				items = append(items, e)
			}
			json.NewEncoder(w).Encode(map[string]any{"items": items})
		case "POST":
			var e event
			if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
				t.Error(err)
			}
			mutations++
			e.ID = fmt.Sprint(mutations)
			remote[e.ID] = e
		default:
			t.Error("unexpected method", r.Method)
		}
	})
	mux.HandleFunc("/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, ok := remote[id]; !ok {
			t.Error("modified an unrelated event", id)
			return
		}
		mutations++
		switch r.Method {
		case "PATCH":
			e := remote[id]
			json.NewDecoder(r.Body).Decode(&e)
			remote[id] = e
		case "DELETE":
			delete(remote, id)
		default:
			t.Error("unexpected mutation", r.Method)
		}
	})
	fake := httptest.NewServer(mux)
	defer fake.Close()
	service := func() *Service {
		s := New(db)
		s.http, s.eventsURL, s.revokeURL = fake.Client(), fake.URL+"/events", fake.URL+"/revoke"
		s.endpoint.TokenURL = fake.URL + "/token"
		return s
	}
	s := service()
	connect := func(client *Client) {
		t.Helper()
		if err := s.Begin("http://127.0.0.1:1234/google-calendar/callback", client); err != nil {
			t.Fatal(err)
		}
		status, err := s.Status()
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(status.AuthorizeURL)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		challenge = q.Get("code_challenge")
		if q.Get("scope") != scope || q.Get("code_challenge_method") != "S256" || challenge == "" || q.Get("access_type") != "offline" || q.Get("state") == "" || strings.Contains(status.AuthorizeURL, "test-secret") {
			t.Fatal("incorrect consent request")
		}
		if err := s.Finish(ctx, "wrong-state", "approved", ""); err == nil {
			t.Fatal("unbound callback accepted")
		}
		if err := s.Finish(ctx, q.Get("state"), "approved", ""); err != nil {
			t.Fatal(err)
		}
		if err := s.Finish(ctx, q.Get("state"), "approved", ""); err == nil {
			t.Fatal("callback replayed")
		}
	}
	saved, err := db.SaveTask(model.Task{Title: "Launch", DueDate: "2028-02-29", Notes: "Private notes", Directory: "/private", Status: "todo"})
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []model.Task{{Title: "Unscheduled", Status: "todo"}, {Title: "Finished", Status: "done", DueDate: "2026-01-01"}} {
		if _, err := db.SaveTask(other); err != nil {
			t.Fatal(err)
		}
	}
	s.sync(ctx)
	if filter != "" {
		t.Fatal("synced without consent")
	}
	connect(&Client{"example.apps.googleusercontent.com", "test-secret"})
	s.sync(ctx)
	v, err := s.Status()
	if err != nil || !v.Connected || v.Count != 1 || v.Error != "" || v.LastSync == "" || mutations != 1 || refreshes != 1 {
		t.Fatalf("initial sync: %+v, %v", v, err)
	}
	e := remote["1"]
	if e.Summary != "Launch" || e.Start.Date != "2028-02-29" || e.End.Date != "2028-03-01" || e.Visibility != "private" || e.Transparency != "transparent" || e.Properties.Private["listodoTask"] != saved.ID {
		t.Fatal("incorrect all-day event", e)
	}
	workspace := filter
	s = service()
	s.sync(ctx)
	if mutations != 1 || refreshes != 1 {
		t.Fatal("restart duplicated event or lost refreshed token")
	}
	saved.Title, saved.DueDate = "Release", "2028-12-31"
	if _, err := db.SaveTask(saved); err != nil {
		t.Fatal(err)
	}
	failListing = true
	s.sync(ctx)
	v, _ = s.Status()
	if mutations != 1 || v.Error == "" {
		t.Fatal("listing failure did not preserve events")
	}
	failListing = false
	s.sync(ctx)
	if remote["1"].Summary != "Release" || remote["1"].End.Date != "2029-01-01" {
		t.Fatal("event was not rescheduled in place")
	}
	saved.Status = "done"
	if _, err := db.SaveTask(saved); err != nil {
		t.Fatal(err)
	}
	s.sync(ctx)
	if len(remote) != 0 {
		t.Fatal("completed task remained")
	}
	saved.Status = "working"
	if _, err := db.SaveTask(saved); err != nil {
		t.Fatal(err)
	}
	s.sync(ctx)
	if len(remote) != 1 {
		t.Fatal("reopened task missing")
	}
	if err := s.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	raw, _ := db.GoogleCalendarConnection()
	if strings.Contains(raw, "offline-token") || strings.Contains(raw, "fresh-token") || revocations != 1 {
		t.Fatal("disconnect retained grant")
	}
	if err := db.DeleteTask(saved.ID); err != nil {
		t.Fatal(err)
	}
	s.sync(ctx)
	if len(remote) != 1 {
		t.Fatal("disconnected sync wrote to Google")
	}
	connect(nil)
	s.sync(ctx)
	if filter != workspace || len(remote) != 0 {
		t.Fatal("reconnection did not clean up deleted task")
	}
}

func TestExpiredCancelledAndDeniedAuthorization(t *testing.T) {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db)
	begin := func() string {
		t.Helper()
		if err := s.Begin("http://127.0.0.1/callback", &Client{"example.apps.googleusercontent.com", "secret"}); err != nil {
			t.Fatal(err)
		}
		return s.pending.state
	}
	state := begin()
	s.pending.expires = time.Now().Add(-time.Second)
	if err := s.Finish(context.Background(), state, "code", ""); err == nil {
		t.Fatal("expired state accepted")
	}
	state = begin()
	if err := s.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(context.Background(), state, "code", ""); err == nil {
		t.Fatal("cancelled flow accepted")
	}
	state = begin()
	if err := s.Finish(context.Background(), state, "", "access_denied"); err == nil {
		t.Fatal("denied grant accepted")
	}
	v, err := s.Status()
	if err != nil || v.Error == "" || v.Connected || v.AuthorizeURL != "" {
		t.Fatal("incorrect denied status", v, err)
	}
}

func TestStaleTokenRefreshCannotRestoreDisconnectedConnection(t *testing.T) {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db)
	c := connection{Client: Client{"example.apps.googleusercontent.com", "secret"}, Workspace: "workspace", Token: &oauth2.Token{RefreshToken: "token"}}
	if err := s.save("", c); err != nil {
		t.Fatal(err)
	}
	_, raw, _ := s.read()
	disconnected := c
	disconnected.Token = nil
	if err := s.save(raw, disconnected); err != nil {
		t.Fatal(err)
	}
	if err := s.save(raw, c); err == nil {
		t.Fatal("stale connection restored")
	}
}
