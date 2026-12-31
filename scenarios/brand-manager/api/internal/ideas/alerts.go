package ideas

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"time"
)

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
	return d.State != "" && d.Pending >= 0 && (!d.Weekly || prefs.Week) && (!d.Round || prefs.Round)
}

// Only fixed, aggregate updates leave this scenario. Brand names, draft text,
// prompts and findings stay in the library.
func alerts(settings func() ([]byte, error), send sender) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var prefs alertPreferences
		data, err := settings()
		if err != nil || json.Unmarshal(data, &prefs) != nil || !prefs.Enabled || r.Header.Get("X-Vrooli-Test-Mode") == "1" {
			http.Error(w, "Chimesail alerts are disabled", http.StatusForbidden)
			return
		}
		var d alertRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&d) != nil || !d.valid(prefs) {
			http.Error(w, "Invalid alert", 400)
			return
		}
		title := "Brand Manager"
		if d.Weekly {
			title += " · Weekly summary"
		}
		body := fmt.Sprintf("Items waiting in Activity: %d.", d.Pending)
		if d.Round {
			body = "A round of logo ideas is ready. " + body
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		key := fmt.Sprintf("brand-manager-%x", sha256.Sum256([]byte(d.State)))
		if err := send(ctx, "notifications", "send", "--title", title, "--body", body, "--sensitivity-label", "private", "--idempotency-key", key, "--json"); err != nil {
			http.Error(w, "Check the Notification Hub connection and delivery permissions.", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]bool{"accepted": true})
	}
}
