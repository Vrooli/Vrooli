package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/studioreview"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

func (s *Studio) StartReviews(ctx context.Context, url string) {
	if s.liveNotifications && !database.IsTestMode(ctx) {
		s.reviewService = studioreview.Start(ctx, "web-studio", "Web Studio", url, credentialauthority.ServiceCredential, s.loadReviewSettings)
	}
}

func (s *Studio) loadReviewSettings(ctx context.Context) (studioreview.Settings, int, error) {
	p := studioreview.Defaults(5)
	var payload string
	err := s.db.QueryRowContext(ctx, "SELECT payload FROM review_settings WHERE id=1").Scan(&payload)
	if err == nil {
		err = json.Unmarshal([]byte(payload), &p)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, 0, err
	}
	items, _, err := s.Reviews(ctx)
	n := 0
	for _, item := range items {
		if item.Pending {
			n++
		}
	}
	return p, n, err
}

func (s *Studio) handleReviewSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	service := s.reviewService
	if database.IsTestMode(ctx) {
		service = nil
	}
	if r.Method == http.MethodPut {
		var input struct {
			Enabled, Notifications               *bool
			Sessions, MinutesPerItem, MaxMinutes int
		}
		if decodeJSON(r, &input) != nil || input.Enabled == nil || input.Notifications == nil {
			writeErr(w, 400, "invalid", "Provide both schedule and reminder preferences.")
			return
		}
		p := studioreview.Settings{Enabled: *input.Enabled, Notifications: *input.Notifications, Sessions: input.Sessions, MinutesPerItem: input.MinutesPerItem, MaxMinutes: input.MaxMinutes}
		if err := p.Validate(); err != nil {
			writeErr(w, 400, "invalid", err.Error())
			return
		}
		payload, _ := json.Marshal(p)
		if _, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO review_settings(id,payload) VALUES(1,?)", string(payload)); err != nil {
			writeErr(w, 500, "settings", err.Error())
			return
		}
		if service != nil {
			service.Refresh()
		}
	}
	p, n, err := s.loadReviewSettings(ctx)
	if err != nil {
		writeErr(w, 500, "settings", err.Error())
		return
	}
	var status studioreview.Status
	if service != nil {
		status = service.Status()
	}
	writeJSON(w, 200, map[string]any{"settings": p, "pending": n, "status": status})
}
