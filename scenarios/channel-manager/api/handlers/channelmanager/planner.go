package channelmanager

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"channel-manager/internal/operator"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/timerequests"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const sourceApp = "channel-manager"

type plannerClient interface {
	List(context.Context, int64) ([]timerequests.View, int64, error)
	Upsert(context.Context, timerequests.Request) (timerequests.View, error)
	Withdraw(context.Context, string) (timerequests.View, error)
}

var personalPlanner = timerequests.NewClient(sourceApp, authority.ServiceCredential(timerequests.CredentialIdentity(sourceApp), timerequests.CredentialField))

// Planner owns flexible placement. Keep the publishing instant in the title
// and verify the returned placement before reporting an exact match.
func markers(doc workspaceDocument, now time.Time) ([]timerequests.Request, error) {
	zone, _, err := doc.schedulePreferences()
	if err != nil {
		return nil, err
	}
	var out []timerequests.Request
	if doc.S.Paused {
		return out, nil
	}
	for _, p := range doc.S.Posts {
		if p.St != "Scheduled" || p.A < 0 || p.A >= len(doc.S.Accounts) || doc.S.Accounts[p.A].Mode != "Ready" || doc.S.Broken && doc.S.URL == p.Link {
			continue
		}
		at, err := time.ParseInLocation(postTimeLayout, p.D+" "+p.T, zone)
		if err != nil {
			return nil, err
		}
		if !at.After(now) {
			continue
		}
		start := at.Hour()*60 + at.Minute()
		title := fmt.Sprintf("%s %s · %s", p.T, zone, strings.Join(strings.Fields(p.Name), " "))
		if chars := []rune(title); len(chars) > 140 {
			title = string(chars[:139]) + "…"
		}
		out = append(out, timerequests.Request{ExternalID: "post-" + strconv.FormatInt(p.ID, 10), SourceRevision: fmt.Sprintf("%x", sha256.Sum256([]byte(p.D+title))), Title: title, Kind: "publishing", OpenURL: "/#/planner", Minutes: min(5, 1440-start), EarliestDate: p.D, DueDate: p.D, NotBeforeMinute: start, NotAfterMinute: min(start+5, 1440)})
	}
	return out, nil
}

type markerReport struct {
	Revision int64  `json:"revision"`
	Zone     string `json:"zone"`
	Upcoming int    `json:"upcoming"`
	Removed  int    `json:"removed"`
	Matched  int    `json:"matched"`
}

func (report *markerReport) sync(ctx context.Context, client plannerClient, items []timerequests.Request) error {
	prior, _, err := client.List(ctx, 0)
	if err != nil {
		return err
	}
	current := map[string]bool{}
	for _, r := range items {
		current[r.ExternalID] = true
		v, err := client.Upsert(ctx, r)
		if err != nil {
			return err
		}
		if v.State == timerequests.StatePlaced && len(v.Placements) == 1 && v.Placements[0].LocalDate == r.DueDate && v.Placements[0].StartMinute == r.NotBeforeMinute {
			report.Matched++
		}
	}
	for _, v := range prior {
		if !strings.HasPrefix(v.ExternalID, "post-") || current[v.ExternalID] || v.State == timerequests.StateWithdrawn || v.State == timerequests.StateDone {
			continue
		}
		if _, err := client.Withdraw(ctx, v.ExternalID); err != nil {
			return err
		}
		report.Removed++
	}
	return nil
}

// Explicit snapshot sync. A stopped planner or a partial retry can never
// invalidate a campaign save, approve a post or initiate a provider handoff.
func (h *api) plannerSnapshot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	if database.IsTestMode(r.Context()) || !operator.Verified(r.Context()) {
		fail(403, "Open Channel Manager as the owner to share reminders.")
		return
	}
	h.plannerMu.Lock()
	defer h.plannerMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	current, err := h.store.LoadWorkspace(ctx)
	var doc workspaceDocument
	if err != nil || json.Unmarshal(current.State, &doc) != nil || !doc.complete() {
		fail(409, "Save your campaign first.")
		return
	}
	items, err := markers(doc, h.clock.Now())
	if err != nil {
		fail(422, "Check the campaign time zone and dates.")
		return
	}
	report := markerReport{Revision: current.Revision, Zone: doc.Prefs.Zone, Upcoming: len(items)}
	if r.Method == http.MethodPost {
		if r.Header.Get("If-Match") != fmt.Sprintf(`"%d"`, current.Revision) {
			fail(409, "The schedule changed. Preview again.")
			return
		}
		if err := report.sync(ctx, personalPlanner, items); err != nil {
			fail(503, "Personal Planner did not confirm all changes. Reconnect and retry this snapshot.")
			return
		}
	}
	writeJSON(w, 200, report)
}
