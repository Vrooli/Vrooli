// Package alerts sends opt-in, aggregate activity notices to Notification Hub.
package alerts

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"brand-manager/internal/httpx"
)

func Register(mux *http.ServeMux, settings func() ([]byte, error)) {
	mux.Handle("POST /api/v1/alerts", alerts(settings, notify))
}

type sender func(context.Context, ...string) error

func notify(ctx context.Context, args ...string) error {
	return exec.CommandContext(ctx, "notification-hub", args...).Run()
}

type alertPreferences struct {
	Enabled bool `json:"n_hub"`
	Week    bool `json:"n_week"`
	Round   bool `json:"n_done"`
}
type alertRequest struct {
	Pending       int
	Weekly, Round bool
	State         string
}

func (d alertRequest) valid(prefs alertPreferences) bool {
	return strings.TrimSpace(d.State) != "" && d.Pending >= 0 && (!d.Weekly || prefs.Week) && (!d.Round || prefs.Round)
}

// Only fixed, aggregate updates leave this scenario. Brand names, draft text,
// prompts and findings stay in the library.
func alerts(settings func() ([]byte, error), send sender) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vrooli-Test-Mode") == "1" {
			httpx.WriteError(w, 403, "writes_disabled", "Live alerts are unavailable in routed tests.")
			return
		}
		var prefs *alertPreferences
		data, err := settings()
		if err != nil || json.Unmarshal(data, &prefs) != nil || prefs == nil {
			httpx.WriteError(w, 503, "settings_unavailable", "Cannot read the alert preferences. Check library storage.")
			return
		}
		if !prefs.Enabled {
			httpx.WriteError(w, 403, "alerts_disabled", "Enable alerts in Settings before sending.")
			return
		}
		var d alertRequest
		if err := httpx.ReadJSON(w, r, 2048, &d); err != nil {
			httpx.WriteInputError(w, err, "Send one activity summary.", "Reduce the summary to 2 KiB or less.")
			return
		}
		if !d.valid(*prefs) {
			httpx.WriteError(w, 400, "invalid_alert", "Check the summary and enabled alert types.")
			return
		}
		deliverAlert(w, r, d, send)
	}
}

func (d alertRequest) message() (string, string) {
	title := "Brand Manager"
	if d.Weekly {
		title += " · Weekly summary"
	}
	body := fmt.Sprintf("Items waiting in Activity: %d.", d.Pending)
	if d.Round {
		body = "A round of logo ideas is ready. " + body
	}
	return title, body
}

func deliverAlert(w http.ResponseWriter, r *http.Request, d alertRequest, send sender) {
	title, body := d.message()
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	key := fmt.Sprintf("brand-manager-%x", sha256.Sum256([]byte(d.State)))
	if err := send(ctx, "notifications", "send", "--title", title, "--body", body, "--sensitivity-label", "private", "--idempotency-key", key, "--json"); err != nil {
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			httpx.WriteError(w, 504, "alert_timeout", "Notification Hub did not confirm delivery. Check the inbox before retrying.")
			return
		}
		httpx.WriteError(w, 503, "alert_unavailable", "Check the Notification Hub connection and delivery permissions.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"accepted": true})
}
