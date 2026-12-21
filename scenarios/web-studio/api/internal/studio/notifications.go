package studio

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os/exec"
	"time"

	"github.com/vrooli/api-core/database"
)

type notificationSettings struct {
	Created   bool `json:"created"`
	Updated   bool `json:"updated"`
	Decisions bool `json:"decisions"`
}

func (s *Studio) notificationSettings(ctx context.Context) (notificationSettings, error) {
	var p notificationSettings
	err := s.db.QueryRowContext(ctx, "SELECT created,updated,decisions FROM notification_settings WHERE id=1").Scan(&p.Created, &p.Updated, &p.Decisions)
	if errors.Is(err, sql.ErrNoRows) {
		return notificationSettings{true, true, true}, nil
	}
	return p, err
}
func (s *Studio) handleNotifications(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodPut {
		var p struct{ Created, Updated, Decisions *bool }
		if decodeJSON(r, &p) != nil || p.Created == nil || p.Updated == nil || p.Decisions == nil {
			writeErr(w, 400, "invalid", "Provide created, updated and decisions as booleans.")
			return
		}
		if _, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO notification_settings(id,created,updated,decisions) VALUES(1,?,?,?)", *p.Created, *p.Updated, *p.Decisions); err != nil {
			writeErr(w, 500, "settings", err.Error())
			return
		}
	}
	p, err := s.notificationSettings(ctx)
	if err != nil {
		writeErr(w, 500, "settings", err.Error())
		return
	}
	writeJSON(w, 200, p)
}

type suppressNotifications struct{}

func (s *Studio) automatic(ctx context.Context) notificationSettings {
	if !s.liveNotifications || database.IsTestMode(ctx) || ctx.Value(suppressNotifications{}) != nil {
		return notificationSettings{}
	}
	p, err := s.notificationSettings(ctx)
	if err != nil {
		log.Printf("notification settings unavailable: %v", err)
		return notificationSettings{}
	}
	return p
}
func (s *Studio) notifyWork(ctx context.Context, id, change string, created bool) {
	p := s.automatic(ctx)
	if (created && !p.Created) || (!created && !p.Updated) {
		return
	}
	var title, stamp string
	if err := s.db.QueryRowContext(ctx, "SELECT title,updated_at FROM works WHERE id=?", id).Scan(&title, &stamp); err != nil {
		log.Printf("notification for %s: %v", id, err)
		return
	}
	run, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	err := exec.CommandContext(run, "notification-hub", "notifications", "send", "--title", "Web Studio · "+change, "--body", title+" ("+id+")", "--sensitivity-label", "private", "--idempotency-key", "web-studio:"+id+":"+stamp+":"+change, "--json").Run()
	if err != nil {
		log.Printf("notification for %s failed: %v", id, err)
	}
}
