package desktop

import (
	"errors"
	"net/http"

	"github.com/adaptive-scale/listodo/internal/googlecalendar"
)

func (s *Server) calendarRoutes(mux *http.ServeMux) {
	status := func(w http.ResponseWriter, actionErr error) {
		if actionErr != nil {
			s.respond(w, nil, actionErr)
			return
		}
		result, err := s.calendar.Status()
		s.respond(w, result, err)
	}
	mux.HandleFunc("GET /api/google-calendar", func(w http.ResponseWriter, r *http.Request) {
		status(w, nil)
	})
	mux.HandleFunc("POST /api/google-calendar/connect", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Installed *googlecalendar.Client `json:"installed"`
		}
		if !s.decode(w, r, &input) {
			return
		}
		if s.localURL == "" {
			status(w, errors.New("Open the Listodo app before connecting"))
			return
		}
		status(w, s.calendar.Begin(s.localURL+"/google-calendar/callback", input.Installed))
	})
	mux.HandleFunc("GET /google-calendar/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		q := r.URL.Query()
		if err := s.calendar.Finish(r.Context(), q.Get("state"), q.Get("code"), q.Get("error")); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte("Google Calendar is connected. You can close this tab and return to Listodo."))
	})
	mux.HandleFunc("POST /api/google-calendar/sync", func(w http.ResponseWriter, r *http.Request) {
		status(w, s.calendar.SyncNow())
	})
	mux.HandleFunc("POST /api/google-calendar/disconnect", func(w http.ResponseWriter, r *http.Request) {
		status(w, s.calendar.Disconnect(r.Context()))
	})
}
