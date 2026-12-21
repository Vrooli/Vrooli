package server

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"video-studio/internal/store"
)

var closedFindingStatuses = map[string]bool{
	"fixed": true, "verified": true, "accepted": true, "wontfix": true, "duplicate": true,
}

func queuePrimaryVersion(work store.Work) *store.Version {
	var fallback *store.Version
	for i := range work.Versions {
		v := &work.Versions[i]
		if v.Role == "master" || v.Role == "film" {
			if v.Status == "deliverable" {
				return v
			}
			if fallback == nil {
				fallback = v
			}
		}
	}
	if fallback != nil {
		return fallback
	}
	if len(work.Versions) > 0 {
		return &work.Versions[0]
	}
	return nil
}

func queueLocationID(version store.Version, roles ...string) string {
	for _, role := range roles {
		for _, media := range version.Media {
			if media.Role != role {
				continue
			}
			for _, loc := range media.Locations {
				if loc.Managed && loc.Available != nil && *loc.Available {
					return loc.ID
				}
			}
			for _, loc := range media.Locations {
				if loc.Available != nil && *loc.Available {
					return loc.ID
				}
			}
			for _, loc := range media.Locations {
				return loc.ID
			}
		}
	}
	return ""
}

func (s *Server) handleReviewQueue(w http.ResponseWriter, r *http.Request) {
	items, counts, total, err := s.reviewQueue(r.Context(), r.URL.Query())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "review_queue_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"schema_version": 1,
		"count":          len(items),
		"total_works":    total,
		"counts":         counts,
		"items":          items,
	})
}

func (s *Server) pendingVideoReviews(ctx context.Context) (int, error) {
	_, counts, _, err := s.reviewQueue(ctx, nil)
	return counts["unrated"] + counts["needs_revision"] + counts["needs_investigation"], err
}

func (s *Server) reviewQueue(ctx context.Context, q url.Values) ([]map[string]any, map[string]int, int, error) {
	statusFilter := strings.TrimSpace(q.Get("status"))
	works, _, err := s.store.ListWorks(ctx, store.ListFilter{
		Scope: "project", Purpose: q.Get("purpose"), Category: strings.TrimSpace(q.Get("category")),
		Lane: strings.TrimSpace(q.Get("lane")), Query: strings.TrimSpace(q.Get("q")),
		Sort: "recent", Limit: 500,
	})
	if err != nil {
		return nil, nil, 0, err
	}
	snapshotsByVersion := map[string]map[string]any{}
	if s.quality != nil {
		if snapshots, err := s.quality.ListSnapshots(ctx, "project", false); err == nil {
			for _, row := range snapshots {
				if id := asString(row["version_id"]); id != "" {
					snapshotsByVersion[id] = row
				}
			}
		}
	}
	findingsByVersion := map[string][]map[string]any{}
	if s.quality != nil {
		if findings, err := s.quality.ListFindings(ctx, "", "", "", "", ""); err == nil {
			for _, finding := range findings {
				id := asString(finding["version_id"])
				if id == "" {
					continue
				}
				if closedFindingStatuses[asString(finding["status"])] {
					continue
				}
				findingsByVersion[id] = append(findingsByVersion[id], finding)
			}
		}
	}
	allFlags := []map[string]any{}
	if s.quality != nil {
		if flags, err := s.quality.ListFlags(ctx, "", "", "", ""); err == nil {
			allFlags = flags
		}
	}
	items := make([]map[string]any, 0, len(works))
	counts := map[string]int{"unrated": 0, "needs_revision": 0, "needs_investigation": 0, "rated": 0, "publish_ready": 0}
	for _, work := range works {
		version := queuePrimaryVersion(work)
		if version == nil {
			continue
		}
		snapshot := snapshotsByVersion[version.ID]
		productionID := ""
		if snapshot != nil {
			productionID = asString(snapshot["production_id"])
		}
		var latestRating *float64
		latestDecision := ""
		latestFeedback := ""
		latestReviewedAt := ""
		latestReviewer := ""
		latestSort := ""
		for _, review := range version.Reviews {
			when := review.ReviewedAt
			if when == "" {
				when = review.CreatedAt
			}
			if review.Rating != nil && latestRating == nil || (review.Rating != nil && when >= latestSort) {
				latestRating = review.Rating
			}
			if when >= latestSort {
				latestSort = when
				latestFeedback = review.Feedback
				latestReviewedAt = when
				latestReviewer = review.Reviewer
				if review.Decision != "" {
					latestDecision = review.Decision
				} else if latestDecision == "" {
					latestDecision = ""
				}
			}
		}
		openFindings := findingsByVersion[version.ID]
		openBlocking := 0
		for _, finding := range openFindings {
			severity := asString(finding["severity"])
			if severity == "blocker" || severity == "high" {
				openBlocking++
			}
		}
		openFlags := []map[string]any{}
		for _, flag := range allFlags {
			status := asString(flag["status"])
			if status == "resolved" || status == "dismissed" {
				continue
			}
			targetKind := asString(flag["target_kind"])
			targetID := asString(flag["target_id"])
			targetVersion := asString(flag["target_version_id"])
			if (targetKind == "version" && targetID == version.ID) ||
				(targetVersion != "" && targetVersion == version.ID) ||
				(targetKind == "production" && productionID != "" && targetID == productionID) {
				openFlags = append(openFlags, flag)
			}
		}
		state := "rated"
		switch {
		case len(openFlags) > 0 || openBlocking > 0:
			state = "needs_investigation"
		case latestDecision == "revise" || latestDecision == "reject":
			state = "needs_revision"
		case latestRating == nil && latestDecision == "" && latestFeedback == "":
			state = "unrated"
		case latestRating != nil && *latestRating >= 9.5 && (latestDecision == "publish_as_is" || latestDecision == "publishable" || latestDecision == "approve"):
			state = "publish_ready"
		}
		if statusFilter != "" {
			if statusFilter == "flagged" && state != "needs_investigation" {
				continue
			}
			if statusFilter != "flagged" {
				if statusFilter == "rated" {
					if state != "rated" && state != "publish_ready" {
						continue
					}
				} else if statusFilter != state {
					continue
				}
			}
		}
		counts[state]++
		compactFindings := make([]map[string]any, 0, len(openFindings))
		for _, finding := range openFindings {
			compactFindings = append(compactFindings, map[string]any{
				"id": finding["id"], "title": finding["title"], "statement": finding["statement"],
				"facet": finding["facet"], "severity": finding["severity"], "status": finding["status"],
			})
		}
		compactFlags := make([]map[string]any, 0, len(openFlags))
		for _, flag := range openFlags {
			compactFlags = append(compactFlags, map[string]any{
				"id": flag["id"], "finding_id": flag["finding_id"], "finding_title": flag["finding_title"],
				"severity": flag["severity"], "facet": flag["facet"], "status": flag["status"],
				"why": flag["why"], "target_kind": flag["target_kind"], "target_id": flag["target_id"],
			})
		}
		item := map[string]any{
			"purpose": work.Purpose, "work_id": work.ID, "work_title": work.Title, "work_summary": work.Summary,
			"category": work.Category, "lane": work.Lane, "format_key": work.FormatKey,
			"campaign": work.Campaign, "work_updated_at": work.UpdatedAt,
			"version_id": version.ID, "version_label": version.VersionLabel, "role": version.Role,
			"version_status": version.Status, "duration_seconds": version.DurationSeconds,
			"width": version.Width, "height": version.Height, "fps": version.FPS,
			"has_audio": version.HasAudio, "size_bytes": version.SizeBytes, "sha256": version.Sha256,
			"summary": version.Summary, "created_at": version.CreatedAt, "mtime": version.Mtime,
			"latest_rating": latestRating, "latest_decision": latestDecision,
			"latest_feedback": latestFeedback, "latest_reviewed_at": latestReviewedAt,
			"latest_reviewer": latestReviewer, "review_state": state,
			"open_findings": compactFindings, "open_finding_count": len(openFindings),
			"open_blocking_count": openBlocking, "open_flags": compactFlags, "open_flag_count": len(openFlags),
			"content_url":           "/api/v1/versions/" + version.ID + "/content",
			"playable_location_id":  queueLocationID(*version, "picture", "video", "master"),
			"thumbnail_location_id": queueLocationID(*version, "thumbnail"),
		}
		if snapshot != nil {
			item["snapshot"] = map[string]any{
				"snapshot_id": snapshot["snapshot_id"], "posture": snapshot["posture"],
				"audit_passed": snapshot["audit_passed"], "unknown_count": snapshot["unknown_count"],
				"production_id": productionID, "production_stage": snapshot["production_stage"],
				"production_status": snapshot["production_status"], "failed_rules": snapshot["failed_rules"],
			}
		}
		items = append(items, item)
	}
	priority := map[string]int{"needs_investigation": 0, "needs_revision": 1, "unrated": 2, "rated": 3, "publish_ready": 4}
	sort.SliceStable(items, func(i, j int) bool {
		left := priority[asString(items[i]["review_state"])]
		right := priority[asString(items[j]["review_state"])]
		if left != right {
			return left < right
		}
		leftDate := asString(items[i]["mtime"])
		if leftDate == "" {
			leftDate = asString(items[i]["created_at"])
		}
		rightDate := asString(items[j]["mtime"])
		if rightDate == "" {
			rightDate = asString(items[j]["created_at"])
		}
		if leftDate != rightDate {
			return leftDate > rightDate
		}
		return asString(items[i]["work_updated_at"]) > asString(items[j]["work_updated_at"])
	})
	return items, counts, len(works), nil
}
