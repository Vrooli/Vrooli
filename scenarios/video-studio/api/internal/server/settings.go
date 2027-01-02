package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/studioreview"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

func (s *Server) StartReviews(ctx context.Context) {
	origin := strings.TrimRight(os.Getenv("VIDEO_STUDIO_PUBLIC_URL"), "/")
	if origin == "" {
		origin, _ = discovery.ResolveExternalURLForNotice(ctx, "video-studio")
		origin = strings.TrimRight(origin, "/")
		if origin == "" {
			origin = "http://localhost:" + os.Getenv("UI_PORT")
		}
	}
	s.reviews = studioreview.Start(ctx, "video-studio", "Video Studio", origin+"/?tab=review", credentialauthority.ServiceCredential, s.loadReviews)
}

func (s *Server) settings(ctx context.Context) (studioreview.Settings, error) {
	var raw []byte
	var cfg studioreview.Settings
	err := s.store.DB().QueryRowContext(ctx, "SELECT value FROM review_settings WHERE id=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return studioreview.Defaults(10), nil
	}
	if err != nil {
		return cfg, err
	}
	if err = json.Unmarshal(raw, &cfg); err != nil {
		return cfg, err
	}
	return cfg, cfg.Validate()
}

func (s *Server) loadReviews(ctx context.Context) (studioreview.Settings, int, error) {
	cfg, err := s.settings(ctx)
	if err != nil {
		return cfg, 0, err
	}
	count, err := s.pendingVideoReviews(ctx)
	return cfg, count, err
}

func (s *Server) reviewSettings(w http.ResponseWriter, r *http.Request) {
	var cfg studioreview.Settings
	var err error
	if r.Method == http.MethodPost {
		if !strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]), "application/json") || decodeJSON(r, &cfg) != nil {
			writeError(w, 400, "invalid_settings", "Expected JSON review settings")
			return
		}
		if err = cfg.Validate(); err != nil {
			writeError(w, 400, "invalid_settings", err.Error())
			return
		}
		raw, _ := json.Marshal(cfg)
		_, err = s.store.DB().ExecContext(r.Context(), "INSERT OR REPLACE INTO review_settings(id,value) VALUES(1,?)", string(raw))
		if err == nil && s.reviews != nil {
			s.reviews.Refresh()
		}
	} else {
		cfg, err = s.settings(r.Context())
	}
	if err != nil {
		writeError(w, 500, "settings_failed", err.Error())
		return
	}
	var status studioreview.Status
	if s.reviews != nil {
		status = s.reviews.Status()
	}
	writeJSON(w, 200, map[string]any{"settings": cfg, "status": status})
}
