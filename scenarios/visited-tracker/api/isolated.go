package main

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/devrouting"
)

// campaignPreviewRoutes is a lease-local, read-only campaign after one visit.
// Primary file enumeration, attention RPCs and writes have no test entry point.
func campaignPreviewRoutes(_ devrouting.Workspace) http.Handler {
	id, file, visit := uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	// Each request computes its own staleness and coverage on fresh values.
	campaign := func() Campaign {
		return Campaign{
			ID: id, Name: "new-user", Status: "active", FromAgent: "workflow-health",
			CreatedAt: now, UpdatedAt: now, Patterns: []string{"*.md"},
			TrackedFiles: []TrackedFile{{
				ID: file, FilePath: "welcome.md", FirstSeen: now, LastModified: now,
				LastVisited: &now, VisitCount: 1,
			}},
			Visits: []Visit{{ID: visit, FileID: file, Timestamp: now}},
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/campaigns", func(w http.ResponseWriter, _ *http.Request) {
		writeCampaignList(w, []Campaign{campaign()})
	})
	detail := "GET /api/v1/campaigns/" + id.String()
	mux.HandleFunc(detail, func(w http.ResponseWriter, _ *http.Request) {
		current := campaign()
		writeCampaignDetail(w, &current)
	})
	for path, write := range map[string]func(http.ResponseWriter, *http.Request, *Campaign){
		"least-visited": writeLeastVisited, "most-stale": writeMostStale,
	} {
		mux.HandleFunc(detail+"/prioritize/"+path, func(w http.ResponseWriter, r *http.Request) {
			current := campaign()
			updateStalenessScores(&current)
			write(w, r, &current)
		})
	}
	return mux
}
