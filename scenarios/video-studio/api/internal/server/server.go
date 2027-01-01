// Package server exposes the Video Studio REST API and media reference surface.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/studioreview"
	"video-studio/internal/importer"
	"video-studio/internal/library"
	"video-studio/internal/quality"
	"video-studio/internal/store"
)

type Server struct {
	streamHashes streamChecks
	reviews      *studioreview.Service
	store        *store.Store
	resolver     *library.Resolver
	importer     *importer.Importer
	quality      *quality.Service
	qualityErr   error
}

func writeMediaError(w http.ResponseWriter, status int, code string, err error) {
	if errors.Is(err, store.ErrDifferentCut) {
		status, code = http.StatusConflict, "different_cut"
	}
	writeError(w, status, code, err.Error())
}

func New(s *store.Store, r *library.Resolver) *Server {
	service, err := quality.New(s, "")
	return &Server{store: s, resolver: r, importer: importer.New(s, r), quality: service, qualityErr: err}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/library", libraryResources)
	mux.HandleFunc("GET /api/v1/workspace", s.workspace)
	mux.HandleFunc("PUT /api/v1/workspace", s.workspace)
	mux.HandleFunc("GET /api/v1/settings/review", s.reviewSettings)
	mux.HandleFunc("POST /api/v1/settings/review", s.reviewSettings)
	mux.HandleFunc("GET /health", health.New("video-studio").Handler())
	mux.HandleFunc("GET /api/v1/health", health.New("video-studio").Handler())
	mux.HandleFunc("GET /api/v1/stats", s.handleStats)
	mux.HandleFunc("GET /api/v1/works", s.handleListWorks)
	mux.HandleFunc("POST /api/v1/works/{id}/baselines", s.handleLinkBaseline)
	mux.HandleFunc("POST /api/v1/works", s.handleCreateWork)
	mux.HandleFunc("GET /api/v1/works/{id}", s.handleGetWork)
	mux.HandleFunc("PATCH /api/v1/works/{id}", s.handleUpdateWork)
	mux.HandleFunc("POST /api/v1/works/{id}/versions", s.handleCreateVersion)
	mux.HandleFunc("GET /api/v1/versions/{id}", s.handleGetVersion)
	mux.HandleFunc("GET /api/v1/versions/{id}/content", s.handleVersionContent)
	mux.HandleFunc("POST /api/v1/versions/{id}/reviews", s.handleAddReview)
	mux.HandleFunc("POST /api/v1/versions/{id}/locations", s.handleRegisterLocation)
	mux.HandleFunc("GET /api/v1/locations/{id}", s.handleGetLocation)
	mux.HandleFunc("DELETE /api/v1/locations/{id}", s.handleDeleteLocation)
	mux.HandleFunc("POST /api/v1/locations/{id}/verify", s.handleVerifyLocation)
	mux.HandleFunc("POST /api/v1/locations/{id}/promote", s.handlePromoteLocation)
	mux.HandleFunc("POST /api/v1/locations/{id}/promote-asset", s.handlePromoteToAsset)
	mux.HandleFunc("GET /api/v1/locations/{id}/content", s.handleLocationContent)
	mux.HandleFunc("POST /api/v1/import/catalog", s.handleImportCatalog)
	mux.HandleFunc("GET /api/v1/formats", s.handleListFormats)
	mux.HandleFunc("GET /api/v1/formats/pick", s.handlePickFormat)
	mux.HandleFunc("GET /api/v1/formats/{key}", s.handleGetFormat)
	mux.HandleFunc("POST /api/v1/formats/sync", s.handleSyncFormats)
	mux.HandleFunc("GET /api/v1/collections", s.handleListCollections)
	mux.HandleFunc("POST /api/v1/collections", s.handleCreateCollection)
	mux.HandleFunc("POST /api/v1/collections/{id}/items", s.handleAddCollectionItem)
	mux.HandleFunc("POST /api/v1/registries/sync", s.handleSyncRegistries)
	mux.HandleFunc("GET /api/v1/pipeline", s.handleGetPipeline)
	mux.HandleFunc("GET /api/v1/hooks", s.handleListHooks)
	mux.HandleFunc("GET /api/v1/ad-formats", s.handleListAdFormats)
	mux.HandleFunc("GET /api/v1/ad-formats/{id}", s.handleGetAdFormat)
	mux.HandleFunc("GET /api/v1/adapters", s.handleListAdapters)
	mux.HandleFunc("GET /api/v1/adapters/{id}", s.handleGetAdapter)
	mux.HandleFunc("GET /api/v1/capabilities", s.handleListCapabilities)
	mux.HandleFunc("GET /api/v1/capabilities/{id}", s.handleGetCapability)
	mux.HandleFunc("GET /api/v1/channels", s.handleListChannels)
	mux.HandleFunc("GET /api/v1/channels/{id}", s.handleGetChannel)
	mux.HandleFunc("GET /api/v1/production-kits", s.handleListProductionKits)
	mux.HandleFunc("GET /api/v1/production-kits/{id}", s.handleGetProductionKit)
	mux.HandleFunc("GET /api/v1/styles", s.handleListStyles)
	mux.HandleFunc("GET /api/v1/styles/{id}", s.handleGetStyle)
	mux.HandleFunc("GET /api/v1/caption-kits", s.handleListCaptionKits)
	mux.HandleFunc("GET /api/v1/caption-kits/{id}", s.handleGetCaptionKit)
	mux.HandleFunc("GET /api/v1/library/coverage", s.handleLibraryCoverage)
	mux.HandleFunc("GET /api/v1/library/item", s.handleLibraryReferences)
	mux.HandleFunc("GET /api/v1/library/prompt", s.handleLibraryPrompt)
	mux.HandleFunc("GET /api/v1/library/references", s.handleListLibraryReferences)
	mux.HandleFunc("POST /api/v1/library/references", s.handleAttachLibraryReference)
	mux.HandleFunc("DELETE /api/v1/library/references/{id}", s.handleDetachLibraryReference)
	mux.HandleFunc("POST /api/v1/productions", s.handleCreateProduction)
	mux.HandleFunc("GET /api/v1/productions", s.handleListProductions)
	mux.HandleFunc("GET /api/v1/productions/{id}", s.handleGetProduction)
	mux.HandleFunc("PATCH /api/v1/productions/{id}", s.handleUpdateProduction)
	mux.HandleFunc("POST /api/v1/productions/{id}/format/pick", s.handlePickProductionFormat)
	mux.HandleFunc("POST /api/v1/productions/{id}/directions", s.handleGenerateDirections)
	mux.HandleFunc("POST /api/v1/productions/{id}/directions/select", s.handleSelectDirection)
	mux.HandleFunc("POST /api/v1/productions/{id}/stages/{stage}", s.handleProductionStageUpdate)
	mux.HandleFunc("GET /api/v1/productions/{id}/variants", s.handleListProductionVariants)
	mux.HandleFunc("POST /api/v1/productions/{id}/variants", s.handleCreateProductionVariant)
	mux.HandleFunc("POST /api/v1/productions/{id}/variants/generate", s.handleGenerateVariants)
	mux.HandleFunc("PATCH /api/v1/variants/{id}", s.handleUpdateVariant)
	mux.HandleFunc("GET /api/v1/outcomes", s.handleListOutcomes)
	mux.HandleFunc("GET /api/v1/kits", s.handleListKits)
	mux.HandleFunc("GET /api/v1/kits/{key}", s.handleGetKit)
	mux.HandleFunc("GET /kits/{key}", s.handleKitPage)
	mux.HandleFunc("GET /api/v1/quality/config", s.handleQualityConfig)
	mux.HandleFunc("GET /api/v1/quality/prompt", s.handleQualityPrompt)
	mux.HandleFunc("GET /api/v1/review/queue", s.handleReviewQueue)
	mux.HandleFunc("GET /api/v1/quality/snapshots", s.handleListSnapshots)
	mux.HandleFunc("POST /api/v1/quality/sync", s.handleSyncSnapshots)
	mux.HandleFunc("GET /api/v1/quality/snapshots/{version}", s.handleGetSnapshot)
	mux.HandleFunc("GET /api/v1/quality/findings", s.handleListFindings)
	mux.HandleFunc("POST /api/v1/quality/findings", s.handleCreateFinding)
	mux.HandleFunc("GET /api/v1/quality/findings/{id}", s.handleGetFinding)
	mux.HandleFunc("PATCH /api/v1/quality/findings/{id}", s.handleUpdateFinding)
	mux.HandleFunc("GET /api/v1/quality/findings/{id}/propagation", s.handlePropagation)
	mux.HandleFunc("POST /api/v1/quality/findings/{id}/propagate", s.handlePropagate)
	mux.HandleFunc("POST /api/v1/quality/findings/{id}/resolve", s.handleResolveFinding)
	mux.HandleFunc("GET /api/v1/quality/fix-queue", s.handleQualityFixQueue)
	mux.HandleFunc("GET /api/v1/quality/flags", s.handleListFlags)
	mux.HandleFunc("PATCH /api/v1/quality/flags/{id}", s.handleUpdateFlag)
	mux.HandleFunc("PATCH /api/v1/versions/{id}/metadata", s.handleVersionMetadata)
	mux.HandleFunc("GET /api/v1/quality/showcases", s.handleShowcases)
	mux.HandleFunc("GET /api/v1/quality/trust", s.handleQualityTrust)
	return withCORS(mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 32<<20))
	return dec.Decode(dst)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.Stats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stats_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleListWorks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := 100, 0
	if v := q.Get("limit"); v != "" {
		_, _ = fmt.Sscanf(v, "%d", &limit)
	}
	if v := q.Get("offset"); v != "" {
		_, _ = fmt.Sscanf(v, "%d", &offset)
	}
	filter := store.ListFilter{
		Scope: q.Get("scope"), Purpose: q.Get("purpose"),
		Category:  q.Get("category"),
		Lane:      q.Get("lane"),
		Status:    q.Get("status"),
		FormatKey: q.Get("format"),
		Query:     q.Get("q"),
		Tag:       q.Get("tag"),
		Sort:      q.Get("sort"),
		Limit:     limit,
		Offset:    offset,
	}
	if filter.Scope == "" {
		filter.Scope = "project"
	}
	works, total, err := s.store.ListWorks(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": works, "total": total, "limit": filter.Limit, "offset": filter.Offset,
		"scope": filter.Scope,
	})
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := true
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "work-" + fmt.Sprint(time.Now().UnixNano())
	}
	return out
}

func validPurpose(w http.ResponseWriter, value any) bool {
	switch value {
	case "concept", "showcase", "supporting", "unclassified":
		return true
	}
	writeError(w, http.StatusBadRequest, "invalid_purpose", "purpose must be concept, showcase, supporting or unclassified")
	return false
}

func (s *Server) handleCreateWork(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID        string   `json:"id"`
		Title     string   `json:"title"`
		Summary   string   `json:"summary"`
		Category  string   `json:"category"`
		Lane      string   `json:"lane"`
		FormatKey string   `json:"format_key"`
		Campaign  string   `json:"campaign"`
		Status    string   `json:"status"`
		Scope     string   `json:"scope"`
		Purpose   string   `json:"purpose"`
		Tags      []string `json:"tags"`
		Version   *struct {
			ID       string `json:"id"`
			Label    string `json:"version_label"`
			Role     string `json:"role"`
			Status   string `json:"status"`
			Summary  string `json:"summary"`
			Location string `json:"uri"`
		} `json:"version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		writeError(w, http.StatusBadRequest, "title_required", "title is required")
		return
	}
	id := body.ID
	if id == "" {
		id = slugify(body.Title)
	}
	if body.Status == "" {
		body.Status = "active"
	}
	if body.Purpose != "" && !validPurpose(w, body.Purpose) {
		return
	}
	if body.Scope == "" {
		body.Scope = "project"
	}
	if err := s.store.UpsertWork(r.Context(), store.Work{
		ID: id, Title: body.Title, Summary: body.Summary, Category: body.Category, Lane: body.Lane,
		FormatKey: body.FormatKey, Campaign: body.Campaign, Status: body.Status, Scope: body.Scope, Purpose: body.Purpose, Tags: body.Tags,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "create_failed", err.Error())
		return
	}
	if body.Version != nil {
		vid := body.Version.ID
		if vid == "" {
			vid = id + "-v1"
		}
		role := body.Version.Role
		if role == "" {
			role = "master"
		}
		status := body.Version.Status
		if status == "" {
			status = "draft"
		}
		if err := s.store.UpsertVersion(r.Context(), store.Version{
			ID: vid, WorkID: id, VersionLabel: body.Version.Label, Role: role, Status: status, Summary: body.Version.Summary,
		}); err != nil {
			writeMediaError(w, http.StatusInternalServerError, "create_version_failed", err)
			return
		}
		if err := s.store.UpsertMedia(r.Context(), store.Media{
			ID: "media-" + vid, VersionID: vid, Role: "picture", MetadataJSON: "{}",
		}); err != nil {
			writeMediaError(w, http.StatusInternalServerError, "create_media_failed", err)
			return
		}
		if body.Version.Location != "" {
			if _, err := s.registerLocationForVersion(r.Context(), vid, "picture", body.Version.Location, "registered", "own-work", "durable", nil, true); err != nil {
				writeMediaError(w, http.StatusBadRequest, "register_failed", err)
				return
			}
		}
	}
	work, err := s.store.GetWork(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, work)
}

func (s *Server) handleGetWork(w http.ResponseWriter, r *http.Request) {
	work, err := s.store.GetWork(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "work not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) handleUpdateWork(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if v, ok := body["purpose"]; ok && !validPurpose(w, v) {
		return
	}
	fields := map[string]string{}
	for _, k := range []string{"title", "summary", "category", "lane", "format_key", "campaign", "status", "scope", "purpose"} {
		if v, ok := body[k]; ok {
			if sv, ok := v.(string); ok {
				fields[k] = sv
			}
		}
	}
	work, err := s.store.UpdateWork(r.Context(), r.PathValue("id"), fields)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "work not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	if rawTags, ok := body["tags"]; ok {
		if arr, ok := rawTags.([]any); ok {
			tags := make([]string, 0, len(arr))
			for _, item := range arr {
				if sv, ok := item.(string); ok {
					tags = append(tags, sv)
				}
			}
			if err := s.store.SetTags(r.Context(), work.ID, tags); err != nil {
				writeError(w, http.StatusInternalServerError, "update_tags_failed", err.Error())
				return
			}
			work, _ = s.store.GetWork(r.Context(), work.ID)
		}
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) handleCreateVersion(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("id")
	if _, err := s.store.GetWork(r.Context(), workID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "work not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var body struct {
		ID              string            `json:"id"`
		Models          map[string]string `json:"models"`
		Rights          string            `json:"rights"`
		VersionLabel    string            `json:"version_label"`
		Role            string            `json:"role"`
		Kind            string            `json:"kind"`
		Status          string            `json:"status"`
		Origin          string            `json:"origin"`
		Owner           string            `json:"owner"`
		DeliverableID   string            `json:"deliverable_id"`
		ManifestPath    string            `json:"manifest_path"`
		Summary         string            `json:"summary"`
		DurationSeconds float64           `json:"duration_seconds"`
		Width           int               `json:"width"`
		Height          int               `json:"height"`
		FPS             float64           `json:"fps"`
		VideoCodec      string            `json:"video_codec"`
		AudioCodec      string            `json:"audio_codec"`
		HasAudio        bool              `json:"has_audio"`
		SizeBytes       int64             `json:"size_bytes"`
		Sha256          string            `json:"sha256"`
		URI             string            `json:"uri"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if body.Rights == "" {
		body.Rights = "own-work"
	}
	if body.AudioCodec != "" {
		body.HasAudio = true
	}
	versionID := body.ID
	if versionID == "" {
		versionID = store.NewVersionID(workID)
	}
	role := body.Role
	if role == "" {
		role = "master"
	}
	status := body.Status
	if status == "" {
		status = "draft"
	}
	if err := s.store.UpsertVersion(r.Context(), store.Version{
		Models: body.Models, ID: versionID, WorkID: workID, VersionLabel: body.VersionLabel, Role: role, Kind: body.Kind,
		Status: status, Origin: body.Origin, Owner: body.Owner, DeliverableID: body.DeliverableID,
		ManifestPath: body.ManifestPath, Summary: body.Summary, DurationSeconds: body.DurationSeconds,
		Width: body.Width, Height: body.Height, FPS: body.FPS, VideoCodec: body.VideoCodec,
		AudioCodec: body.AudioCodec, HasAudio: body.HasAudio, SizeBytes: body.SizeBytes, Sha256: body.Sha256,
	}); err != nil {
		writeMediaError(w, http.StatusInternalServerError, "create_version_failed", err)
		return
	}
	if err := s.store.UpsertMedia(r.Context(), store.Media{
		ID: "media-" + versionID, VersionID: versionID, Role: "picture",
		DurationSeconds: body.DurationSeconds, Width: body.Width, Height: body.Height, FPS: body.FPS,
		VideoCodec: body.VideoCodec, AudioCodec: body.AudioCodec, HasAudio: body.HasAudio,
		SizeBytes: body.SizeBytes, Sha256: body.Sha256, MetadataJSON: "{}",
	}); err != nil {
		writeMediaError(w, http.StatusInternalServerError, "create_media_failed", err)
		return
	}
	if body.URI != "" {
		if _, err := s.registerLocationForVersion(r.Context(), versionID, "picture", body.URI, "registered", body.Rights, "durable", nil, true); err != nil {
			writeMediaError(w, http.StatusBadRequest, "register_failed", err)
			return
		}
	}
	v, err := s.store.GetVersion(r.Context(), versionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	v, err := s.store.GetVersion(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "version not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleAddReview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reviewer string   `json:"reviewer"`
		Rating   *float64 `json:"rating"`
		Scale    float64  `json:"scale"`
		Decision string   `json:"decision"`
		Feedback string   `json:"feedback"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	versionID := r.PathValue("id")
	if _, err := s.store.GetVersion(r.Context(), versionID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "version not found")
		return
	}
	review, err := s.store.AddReview(r.Context(), store.Review{
		VersionID: versionID, Reviewer: body.Reviewer, Rating: body.Rating, Scale: body.Scale,
		Decision: body.Decision, Feedback: body.Feedback, Source: "manual",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "review_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, review)
}

func parseURI(uri string) (library.ParsedURI, error) {
	return library.ParseURI(uri)
}

func (s *Server) registerLocationForVersion(ctx context.Context, versionID, mediaRole, uri, label, rights, retention string, managed *bool, verify bool) (store.Location, error) {
	if mediaRole == "" {
		mediaRole = "picture"
	}
	p, err := parseURI(uri)
	if err != nil {
		return store.Location{}, err
	}
	version, err := s.store.GetVersion(ctx, versionID)
	if err != nil {
		return store.Location{}, err
	}
	var mediaID string
	for _, m := range version.Media {
		if m.Role == mediaRole {
			mediaID = m.ID
			break
		}
	}
	if mediaID == "" {
		mediaID = "media-" + versionID
		if mediaRole != "picture" {
			mediaID += "-" + mediaRole
		}
		if err := s.store.UpsertMedia(ctx, store.Media{
			ID: mediaID, VersionID: versionID, Role: mediaRole, MetadataJSON: "{}",
		}); err != nil {
			return store.Location{}, err
		}
	}
	isManaged := p.Scheme == "storage"
	if managed != nil {
		isManaged = *managed
	}
	if rights == "" {
		rights = "own-work"
	}
	if retention == "" {
		if isManaged {
			retention = "durable"
		} else {
			retention = "reclaimable"
		}
	}
	if label == "" {
		label = p.Scheme + "-location"
	}
	params := store.UpsertLocationParams{
		MediaID: mediaID, URI: uri, Scheme: p.Scheme, Provider: "video-studio",
		StorageScenario: p.Scenario, StorageClass: p.Class, StorageSubpath: p.Subpath,
		Label: label, Managed: isManaged, Rights: rights, Retention: retention,
	}
	loc, err := s.store.UpsertLocation(ctx, params)
	if err != nil {
		return store.Location{}, err
	}
	if verify {
		loc, err = s.verifyLocation(ctx, loc)
		// Keep offline references, but never report a conflict as a new copy.
		if err != nil && !errors.Is(err, library.ErrNonLocal) && !os.IsNotExist(err) {
			return loc, err
		}
	}
	return loc, nil
}

func (s *Server) handleRegisterLocation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URI       string `json:"uri"`
		MediaRole string `json:"media_role"`
		Label     string `json:"label"`
		Rights    string `json:"rights"`
		Retention string `json:"retention"`
		Managed   *bool  `json:"managed"`
		Verify    *bool  `json:"verify"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if body.URI == "" {
		writeError(w, http.StatusBadRequest, "uri_required", "uri is required")
		return
	}
	verify := true
	if body.Verify != nil {
		verify = *body.Verify
	}
	loc, err := s.registerLocationForVersion(r.Context(), r.PathValue("id"), body.MediaRole, body.URI, body.Label, body.Rights, body.Retention, body.Managed, verify)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "version not found")
		return
	}
	if err != nil {
		writeMediaError(w, http.StatusBadRequest, "register_failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, loc)
}

func (s *Server) handleGetLocation(w http.ResponseWriter, r *http.Request) {
	loc, err := s.store.GetLocation(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, loc)
}

func (s *Server) handleDeleteLocation(w http.ResponseWriter, r *http.Request) {
	err := s.store.DeleteLocation(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": r.PathValue("id")})
}

// Probe the source once. Availability and the expected digest belong to the
// store, including when a paired asset is temporarily offline.
func (s *Server) locationHash(ctx context.Context, loc store.Location) (string, int64, error) {
	if loc.Scheme == "asset" {
		reader, _, err := s.resolver.FetchAsset(ctx, strings.TrimPrefix(loc.URI, "asset://"))
		if err != nil {
			return "", 0, err
		}
		defer reader.Close()
		return library.HashReader(reader)
	}
	path, err := s.resolver.ResolveURI(loc.URI)
	if err != nil {
		return "", 0, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", 0, err
	}
	if !st.Mode().IsRegular() {
		return "", 0, errors.New("source is not a regular file")
	}
	return library.HashFile(path)
}

func (s *Server) verifyLocation(ctx context.Context, loc store.Location) (store.Location, error) {
	sha, size, probeErr := s.locationHash(ctx, loc)
	if errors.Is(probeErr, library.ErrNonLocal) {
		return loc, probeErr
	}
	updated, err := s.store.UpdateLocationVerification(ctx, loc.ID, probeErr == nil, sha, size, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return updated, err
	}
	return updated, probeErr
}

func (s *Server) handleVerifyLocation(w http.ResponseWriter, r *http.Request) {
	loc, err := s.store.GetLocation(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	updated, verr := s.verifyLocation(r.Context(), loc)
	if verr != nil {
		status, code := http.StatusUnprocessableEntity, "source_unavailable"
		switch {
		case errors.Is(verr, store.ErrDifferentCut):
			status, code = http.StatusConflict, "different_cut"
		case errors.Is(verr, library.ErrNonLocal):
			code = "reference_only"
		case updated.ID == "":
			status, code = http.StatusInternalServerError, "verification_failed"
		}
		writeJSON(w, status, map[string]any{"location": updated, "verified": false, "error": map[string]string{"code": code, "message": verr.Error()}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"location": updated, "verified": true})
}

func (s *Server) handlePromoteLocation(w http.ResponseWriter, r *http.Request) {
	loc, err := s.store.GetLocation(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	path, err := s.resolver.ResolveURI(loc.URI)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "not_local", err.Error())
		return
	}
	if _, err := os.Stat(path); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "source_missing", err.Error())
		return
	}
	subdir := "media"
	// Thumbnails live under media/thumbnails; preserve role by checking media.
	media, err := s.findMedia(r.Context(), loc.MediaID)
	if err == nil && media.Role == "thumbnail" {
		subdir = "media/thumbnails"
	}
	stored, err := s.resolver.StoreCopy(path, subdir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "promote_failed", err.Error())
		return
	}
	available := true
	now := time.Now().UTC().Format(time.RFC3339)
	rights := loc.Rights
	if rights == "" {
		rights = "own-work"
	}
	created, err := s.store.UpsertLocation(r.Context(), store.UpsertLocationParams{
		MediaID: loc.MediaID, URI: stored.URI, Scheme: "storage", Provider: "video-studio",
		StorageScenario: library.SelfScenario, StorageClass: "data", StorageSubpath: stored.RelSubpath,
		Label: "managed-master", Managed: true, Available: &available,
		VerifiedChecksum: stored.Sha256, VerifiedSizeBytes: stored.SizeBytes, VerifiedAt: now,
		Rights: rights, Retention: "durable", PromotionStatus: "managed",
	})
	if err != nil {
		writeMediaError(w, http.StatusInternalServerError, "promote_failed", err)
		return
	}
	if loc.ID != created.ID {
		_ = s.store.SetLocationPromotion(r.Context(), loc.ID, "promoted-source")
	}
	writeJSON(w, http.StatusOK, map[string]any{"source": loc, "location": created, "promoted": true})
}

func (s *Server) findMedia(ctx context.Context, id string) (store.Media, error) {
	m := store.Media{ID: id}
	err := s.store.DB().QueryRowContext(ctx, `SELECT m.version_id,m.role,m.mime_type,
		CASE WHEN m.role IN ('picture','video','master') AND v.sha256<>'' THEN v.sha256 ELSE m.sha256 END
		FROM media m JOIN versions v ON m.version_id=v.id WHERE m.id=?`, id).Scan(&m.VersionID, &m.Role, &m.MimeType, &m.Sha256)
	return m, err
}

func (s *Server) proxyAssetLocation(w http.ResponseWriter, r *http.Request, loc store.Location) {
	assetID := strings.TrimPrefix(loc.URI, "asset://")
	endpoint := s.resolver.AssetContentURL(assetID)
	if endpoint == "" {
		writeError(w, http.StatusConflict, "non_local_reference", "this location is a governed reference and has no local bytes; configure ASSET_STUDIO_API_URL or use its owning provider")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, endpoint, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "proxy_failed", err.Error())
		return
	}
	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "asset_studio_unreachable", err.Error())
		return
	}
	defer resp.Body.Close()
	for _, header := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Cache-Control"} {
		if value := resp.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", "attachment; filename="+assetID)
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	}
}

func (s *Server) streamLocation(w http.ResponseWriter, r *http.Request, loc store.Location) {
	media, err := s.findMedia(r.Context(), loc.MediaID)
	if err != nil {
		writeMediaError(w, http.StatusInternalServerError, "media_read_failed", err)
		return
	}
	if loc.Scheme == "asset" {
		if media.Sha256 != "" && !strings.EqualFold(media.Sha256, loc.VerifiedChecksum) {
			if _, err := s.verifyLocation(r.Context(), loc); err != nil {
				writeMediaError(w, http.StatusConflict, "unverified_asset", err)
				return
			}
		}
		s.proxyAssetLocation(w, r, loc)
		return
	}
	path, err := s.resolver.ResolveURI(loc.URI)
	if err != nil {
		if errors.Is(err, library.ErrNonLocal) {
			writeError(w, http.StatusConflict, "non_local_reference", "this location is a governed reference and has no local bytes; use its owning provider")
			return
		}
		writeError(w, http.StatusInternalServerError, "resolve_failed", err.Error())
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "content_missing", "registered location file is unavailable")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeError(w, http.StatusNotFound, "content_missing", "registered location is not a readable file")
		return
	}
	if err := s.streamHashes.check(f, st, media.Sha256); err != nil {
		writeMediaError(w, http.StatusInternalServerError, "media_read_failed", err)
		return
	}
	ctype := media.MimeType
	if ctype == "" {
		ctype = library.MimeForExt(path)
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=60")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", "attachment; filename="+filepath.Base(path))
	}
	http.ServeContent(mediaStream{w}, r, filepath.Base(path), st.ModTime(), f)
}

// Browsers pause reads when their playback buffer fills. Bound each write
// independently so a film can outlive the API's ordinary response deadline.
type mediaStream struct{ http.ResponseWriter }

func (s mediaStream) Write(data []byte) (int, error) {
	err := http.NewResponseController(s.ResponseWriter).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		return 0, err
	}
	return s.ResponseWriter.Write(data)
}

func (s *Server) handleLocationContent(w http.ResponseWriter, r *http.Request) {
	loc, err := s.store.GetLocation(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	s.streamLocation(w, r, loc)
}

func (s *Server) handleVersionContent(w http.ResponseWriter, r *http.Request) {
	v, err := s.store.GetVersion(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "version not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var chosen *store.Location
	for i := range v.Media {
		m := &v.Media[i]
		if m.Role != "picture" && m.Role != "video" && m.Role != "master" {
			continue
		}
		for j := range m.Locations {
			loc := &m.Locations[j]
			if loc.Available != nil && !*loc.Available {
				continue
			}
			if chosen == nil {
				chosen = loc
				continue
			}
			// Prefer managed, then available local locations.
			if loc.Managed && !chosen.Managed {
				chosen = loc
			} else if loc.Managed == chosen.Managed && loc.Scheme == "storage" && chosen.Scheme != "storage" {
				chosen = loc
			}
		}
	}
	if chosen == nil {
		writeError(w, http.StatusNotFound, "no_media", "version has no picture media location")
		return
	}
	s.streamLocation(w, r, *chosen)
}

func (s *Server) handleImportCatalog(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CatalogPath string `json:"catalog_path"`
		SourceRoot  string `json:"source_root"`
		Mode        string `json:"mode"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if body.CatalogPath == "" {
		writeError(w, http.StatusBadRequest, "catalog_path_required", "catalog_path is required")
		return
	}
	summary, err := s.importer.Run(r.Context(), importer.Options{
		CatalogPath: body.CatalogPath, SourceRoot: body.SourceRoot, Mode: body.Mode,
	})
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": map[string]any{"code": "import_failed", "message": err.Error()}, "partial_summary": summary,
		})
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleListFormats(w http.ResponseWriter, r *http.Request) {
	formats, err := s.store.ListFormats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	proof, err := s.formatEvidence(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "proof_failed", err.Error())
		return
	}
	for i := range formats {
		formats[i].ProofCount, formats[i].ProofStatus = proof.status(formats[i].Key)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": formats, "total": len(formats)})
}

func (s *Server) handleGetFormat(w http.ResponseWriter, r *http.Request) {
	format, err := s.store.GetFormat(r.Context(), r.PathValue("key"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "format not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	proof, err := s.formatEvidence(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "proof_failed", err.Error())
		return
	}
	format.ProofCount, format.ProofStatus = proof.status(format.Key)
	writeJSON(w, http.StatusOK, format)
}

func (s *Server) handlePickFormat(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	formats, err := s.store.ListFormats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	if key := q.Get("format"); key != "" {
		f, err := s.store.GetFormat(r.Context(), key)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "format not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
			return
		}
		formats = []store.FormatRecord{f}
	}
	category := q.Get("category")
	includeAll := q.Get("include_non_active") == "1"
	proof, err := s.formatEvidence(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "proof_failed", err.Error())
		return
	}
	requireProof := q.Get("proof") == "proven"
	candidates := make([]store.FormatRecord, 0, len(formats))
	for _, f := range formats {
		if category != "" && f.Category != category {
			continue
		}
		if !includeAll && f.Status != "active" {
			continue
		}
		proofCount, proofStatus := proof.status(f.Key)
		if requireProof && proofCount == 0 {
			continue
		}
		f.ProofCount, f.ProofStatus = proofCount, proofStatus
		candidates = append(candidates, f)
	}
	if len(candidates) == 0 {
		writeError(w, http.StatusNotFound, "no_formats", "no format records match those filters")
		return
	}
	var seed int64 = 1
	if raw := q.Get("seed"); raw != "" {
		if _, err := fmt.Sscanf(raw, "%d", &seed); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_seed", "seed must be an integer")
			return
		}
	}
	rng := rand.New(rand.NewSource(seed))
	chosen := candidates[rng.Intn(len(candidates))]
	rec, _ := chosen.Record.(map[string]any)
	card, err := s.pickStyleCard(r.Context(), category, chosen.Key, seed, map[string]any{}, "", "")
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "style_pick_failed", err.Error())
		return
	}
	if len(card) == 0 {
		card = map[string]any{
			"schema": "vrooli.video.style-card/v1", "format": chosen.Key, "category": chosen.Category,
			"name": chosen.Name, "seed": seed, "source_record": chosen.SourcePath,
		}
	}
	for _, k := range []string{
		"description", "promise", "runtime_seconds", "aspect_ratios", "channels", "hook", "structure",
		"visual_grammar", "typography", "motion", "sound", "design_aesthetics", "quality_rules",
		"technologies", "skills", "disclosure", "sources", "evidence_grade", "status",
	} {
		if v, ok := rec[k]; ok {
			card[k] = v
		}
	}
	card["proof_status"] = chosen.ProofStatus
	card["proof_count"] = chosen.ProofCount
	writeJSON(w, http.StatusOK, card)
}

func (s *Server) handleSyncFormats(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Records []map[string]any `json:"records"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	synced := 0
	for _, rec := range body.Records {
		key := asString(rec["id"])
		if key == "" {
			key = asString(rec["key"])
		}
		if key == "" {
			continue
		}
		if err := s.store.UpsertFormat(r.Context(), store.FormatRecord{
			Key: key, Name: asString(rec["name"]), Category: asString(rec["category"]),
			Status: asString(rec["status"]), SourcePath: asString(rec["_path"]), Record: rec,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		synced++
	}
	formats, err := s.store.ListFormats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"synced": synced, "total": len(formats), "items": formats})
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (s *Server) handleListCollections(w http.ResponseWriter, r *http.Request) {
	cols, err := s.store.ListCollections(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": cols, "total": len(cols)})
}

func (s *Server) handleCreateCollection(w http.ResponseWriter, r *http.Request) {
	var c store.Collection
	if err := decodeJSON(r, &c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	created, err := s.store.CreateCollection(r.Context(), c)
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleAddCollectionItem(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkID string `json:"work_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if body.WorkID == "" {
		writeError(w, http.StatusBadRequest, "work_id_required", "work_id is required")
		return
	}
	err := s.store.AddCollectionItem(r.Context(), r.PathValue("id"), body.WorkID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "collection or work not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "add_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"collection_id": r.PathValue("id"), "work_id": body.WorkID})
}

func (s *Server) handleLinkBaseline(w http.ResponseWriter, r *http.Request) {
	var body struct {
		store.Baseline
		Title string `json:"title"`
		Note  string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, 400, "invalid_json", err.Error())
		return
	}
	if err := s.store.LinkBaseline(r.Context(), r.PathValue("id"), body.Title, body.Note, body.Baseline); err != nil {
		writeError(w, 400, "invalid_baseline", err.Error())
		return
	}
	writeJSON(w, 200, body)
}
