// Package googlecalendar publishes scheduled Listodo tasks to a user's Google Calendar.
package googlecalendar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/adaptive-scale/listodo/internal/model"
)

type eventDate struct {
	Date string `json:"date"`
}

type eventProperties struct {
	Private map[string]string `json:"private"`
}

type event struct {
	ID           string          `json:"id,omitempty"`
	Summary      string          `json:"summary"`
	Start        eventDate       `json:"start"`
	End          eventDate       `json:"end"`
	Properties   eventProperties `json:"extendedProperties"`
	Transparency string          `json:"transparency,omitempty"`
	Visibility   string          `json:"visibility,omitempty"`
}

type calendarAPI struct {
	client    *http.Client
	eventsURL string
}

func (a calendarAPI) request(ctx context.Context, method, target string, body, result any) error {
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, target, &payload)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return errors.New("Could not reach Google Calendar. Listodo will retry")
	}
	defer res.Body.Close()
	if method == http.MethodDelete && (res.StatusCode == 404 || res.StatusCode == 410) {
		return nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		switch res.StatusCode {
		case 401:
			return errors.New("Google Calendar authorization expired. Disconnect and sign in again")
		case 403:
			return errors.New("Google declined the request. Check that the Calendar API is enabled and calendar access was granted")
		case 429:
			return errors.New("Google Calendar is rate limiting requests. Listodo will retry")
		}
		return fmt.Errorf("Google Calendar returned HTTP %d. Listodo will retry", res.StatusCode)
	}
	if result == nil {
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	return json.NewDecoder(res.Body).Decode(result)
}

// Read every page before making changes. The workspace tag also lets a reconnect
// find existing events in the chosen account without retaining account identifiers.
func (a calendarAPI) reconcile(ctx context.Context, workspace string, tasks []model.Task) (int, error) {
	query := url.Values{
		"privateExtendedProperty": {"listodoWorkspace=" + workspace},
		"maxResults":              {"2500"},
		"fields":                  {"nextPageToken,items(id,summary,start/date,end/date,extendedProperties/private)"},
	}
	existing := make(map[string][]event)
	for {
		var page struct {
			Items []event `json:"items"`
			Next  string  `json:"nextPageToken"`
		}
		if err := a.request(ctx, http.MethodGet, a.eventsURL+"?"+query.Encode(), nil, &page); err != nil {
			return 0, err
		}
		for _, item := range page.Items {
			id := item.Properties.Private["listodoTask"]
			if id != "" && item.ID != "" && item.Properties.Private["listodoWorkspace"] == workspace {
				existing[id] = append(existing[id], item)
			}
		}
		if page.Next == "" {
			break
		}
		query.Set("pageToken", page.Next)
	}
	count := 0
	for _, t := range tasks {
		if t.Status == "done" || t.DueDate == "" {
			continue
		}
		date, err := time.Parse(time.DateOnly, t.DueDate)
		if err != nil {
			return 0, fmt.Errorf("Invalid due date for task %q", t.Title)
		}
		want := event{
			Summary: t.Title, Start: eventDate{t.DueDate}, End: eventDate{date.AddDate(0, 0, 1).Format(time.DateOnly)},
			Properties: eventProperties{map[string]string{"listodoWorkspace": workspace, "listodoTask": t.ID}},
		}
		if matches := existing[t.ID]; len(matches) != 0 {
			current := matches[0]
			existing[t.ID] = matches[1:]
			if current.Summary != want.Summary || current.Start != want.Start || current.End != want.End {
				err = a.request(ctx, http.MethodPatch, a.eventsURL+"/"+url.PathEscape(current.ID), want, nil)
			}
		} else {
			want.Transparency, want.Visibility = "transparent", "private"
			err = a.request(ctx, http.MethodPost, a.eventsURL, want, nil)
		}
		if err != nil {
			return 0, err
		}
		count++
	}
	for _, stale := range existing {
		for _, item := range stale {
			if err := a.request(ctx, http.MethodDelete, a.eventsURL+"/"+url.PathEscape(item.ID), nil, nil); err != nil {
				return 0, err
			}
		}
	}
	return count, nil
}
