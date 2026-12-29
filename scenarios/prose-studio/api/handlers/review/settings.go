package review

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/studioreview"
)

func (s *Support) preferences() (studioreview.Settings, error) {
	data, err := os.ReadFile(s.SettingsPath)
	if errors.Is(err, os.ErrNotExist) {
		return studioreview.Defaults(8), nil
	}
	var prefs studioreview.Settings
	if err != nil {
		return prefs, err
	}
	if err = json.Unmarshal(data, &prefs); err != nil {
		return prefs, err
	}
	return prefs, prefs.Validate()
}

func (s *Support) Load(ctx context.Context) (studioreview.Settings, int, error) {
	prefs, err := s.preferences()
	if err != nil {
		return prefs, 0, err
	}
	count, err := s.Pending(ctx)
	return prefs, count, err
}

func (s *Support) settings(w http.ResponseWriter, r *http.Request) {
	if database.IsTestMode(r.Context()) || s.SettingsPath == "" {
		http.Error(w, "Owner settings unavailable", 503)
		return
	}
	var prefs studioreview.Settings
	if r.Method == http.MethodPut {
		var ok bool
		prefs, ok = readSettings(w, r)
		if !ok {
			return
		}
		if err := prefs.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		encoded, _ := json.Marshal(prefs)
		if storage.WriteFileAtomic(s.SettingsPath, encoded, 0600) != nil {
			http.Error(w, "Could not save settings", 500)
			return
		}
		if s.Scheduler != nil {
			s.Scheduler.Refresh()
		}
	} else {
		var err error
		prefs, err = s.preferences()
		if err != nil {
			http.Error(w, "Could not read settings", 500)
			return
		}
	}
	status := studioreview.Status{State: "unavailable"}
	if s.Scheduler != nil {
		status = s.Scheduler.Status()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{"settings": prefs, "status": status})
}

func readSettings(w http.ResponseWriter, r *http.Request) (studioreview.Settings, bool) {
	var body struct {
		Enabled        *bool
		Notifications  *bool
		Sessions       int
		MinutesPerItem int
		MaxMinutes     int
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil || json.Unmarshal(data, &body) != nil || body.Enabled == nil || body.Notifications == nil {
		http.Error(w, "Incomplete settings", 400)
		return studioreview.Settings{}, false
	}
	return studioreview.Settings{Enabled: *body.Enabled, Notifications: *body.Notifications, Sessions: body.Sessions, MinutesPerItem: body.MinutesPerItem, MaxMinutes: body.MaxMinutes}, true
}
