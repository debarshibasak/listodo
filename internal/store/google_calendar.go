package store

import "errors"

// Calendar credentials are private to the sync service and excluded from snapshots and exports.
func (s *Store) GoogleCalendarConnection() (string, error) {
	var raw string
	err := s.db.QueryRow("SELECT COALESCE((SELECT data FROM google_calendar WHERE id=1), '')").Scan(&raw)
	return raw, err
}

func (s *Store) SaveGoogleCalendarConnection(previous, next string) error {
	result, err := s.db.Exec(`INSERT INTO google_calendar(id,data)
		SELECT 1, ? WHERE COALESCE((SELECT data FROM google_calendar WHERE id=1), '') = ?
		ON CONFLICT(id) DO UPDATE SET data=excluded.data`, next, previous)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return errors.New("Google Calendar settings changed. Try again")
	}
	return err
}
