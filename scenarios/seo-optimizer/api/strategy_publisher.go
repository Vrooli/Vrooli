package main

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"seo-optimizer-api/internal/capture"
	"seo-optimizer-api/internal/settings"
	"seo-optimizer-api/internal/strategy"
	"seo-optimizer-api/internal/workspace"
)

func publisherReview(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := workspaceActor(w, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		var in struct{ Source, Target string }
		fail := func(status int, message string) { workspaceJSON(w, status, map[string]string{"error": message}) }
		if err := workspaceInput(w, r, &in); err != nil {
			workspaceReply(w, nil, err)
			return
		}
		source, err := capture.PublicURL(in.Source)
		if err != nil {
			fail(400, err.Error())
			return
		}
		target, err := capture.PublicURL(in.Target)
		if err != nil || strategy.SameSite(source, target) {
			fail(400, "Choose an external publisher and a public destination.")
			return
		}
		var revision int64
		authorized := func() bool {
			tx, p, err := workspace.Begin(ctx, db, actor, r.PathValue("id"))
			if err != nil {
				workspaceReply(w, nil, err)
				return false
			}
			defer tx.Rollback()
			primary, err := capture.PublicURL(p.URL)
			if err != nil || !strategy.SameSite(primary, target) {
				fail(400, "Choose a page on this project’s website.")
				return false
			}
			if revision != 0 && revision != p.Revision {
				workspaceReply(w, nil, workspace.ErrConflict)
				return false
			}
			revision = p.Revision
			policy, _, err := settings.ReadPolicy(ctx, tx, p)
			if err != nil {
				workspaceReply(w, nil, err)
				return false
			}
			if !policy.Allows(settings.Browser) {
				fail(403, "Public checks are off for this project.")
				return false
			}
			return true
		}
		if !authorized() {
			return
		}
		if _, busy := origins.LoadOrStore(source.Host, true); busy {
			fail(429, "This publisher is already being checked.")
			return
		}
		defer origins.Delete(source.Host)
		select {
		case captureSlots <- struct{}{}:
			defer func() { <-captureSlots }()
		default:
			fail(429, "Please retry when other checks finish.")
			return
		}
		_, raw, err := capture.Fetch(ctx, source)
		if err != nil {
			fail(422, err.Error())
			return
		}
		report, err := strategy.InspectPublisher(source, target, raw, time.Now())
		if err != nil {
			fail(422, "Could not inspect the publisher page.")
			return
		}
		if authorized() {
			workspaceReply(w, report, nil)
		}
	}
}
