package library

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

func (h *HTTPHandler) SetAnalysis(lookup func(context.Context, string) (map[string]string, error), check func(context.Context, []byte) (map[string]string, error)) {
	h.lookup, h.check = lookup, check
}

// This allowlist also protects future endpoints. Names, notes, face regions,
// folder paths and raw blob references are never part of the guest projection.
func guestRoute(r *http.Request) bool {
	path, ok := strings.CutPrefix(r.URL.Path, "/api/v1/library/")
	if !ok || r.Method != http.MethodGet || !guestGalleryPath(strings.Split(path, "/")) {
		return false
	}
	query := r.URL.Query()
	for key, values := range query {
		if len(values) != 1 {
			return false
		}
		switch key {
		case "preview", "sort", "limit", "cursor", "album_id", "year", "month", "media_kind", "state":
		default:
			return false
		}
	}
	state := query.Get("state")
	return state == "" || state == "active"
}

func guestGalleryPath(p []string) bool {
	if p[0] != "libraries" {
		return false
	}
	switch len(p) {
	case 1:
		return true
	case 3:
		return p[2] == "assets" || p[2] == "albums"
	case 4:
		return p[2] == "assets"
	case 5:
		if p[2] == "albums" {
			return p[4] == "assets"
		}
		return p[2] == "assets" && (p[4] == "thumbnail" || p[4] == "details")
	}
	return false
}

func guestAsset(a Asset) Asset {
	return Asset{ID: a.ID, LibraryID: a.LibraryID, MediaKind: a.MediaKind, MediaType: a.MediaType, Format: a.Format,
		Width: a.Width, Height: a.Height, Orientation: a.Orientation, SizeBytes: a.SizeBytes, RelativePath: a.ID + "." + a.Format,
		LocationCount: 1, ImportedAt: a.ImportedAt, CaptureTimeUTC: a.CaptureTimeUTC, LifecycleState: "active"}
}

func (h *HTTPHandler) gallery(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		capability := WriteCapability
		if r.Method == http.MethodGet {
			capability = ReadCapability
		}
		owner, ok := h.owner(w, r, capability)
		if !ok {
			return
		}
		library := r.PathValue("library")
		if action == "backup" {
			h.backupRoute(w, r, owner, library)
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
		decoder.DisallowUnknownFields()
		item, err := h.galleryResult(r, decoder, action, owner, library)
		catalogResult(w, http.StatusOK, item, err)
	}
}

func (h *HTTPHandler) galleryResult(r *http.Request, decoder *json.Decoder, action, owner, library string) (any, error) {
	ctx, id := r.Context(), r.PathValue("id")
	switch action {
	case "summary":
		return h.repository.Summary(ctx, owner, library)
	case "analysis":
		var in struct {
			Action string `json:"action"`
		}
		if r.Method == http.MethodPost && (!singleCatalogValue(decoder, &in) || in.Action == "") {
			return nil, ErrInvalid
		}
		return h.repository.Analysis(ctx, owner, library, in.Action)
	case "tidy":
		query := r.URL.Query()
		limit, _ := strconv.Atoi(query.Get("limit"))
		return h.repository.Tidy(ctx, owner, library, query.Get("cursor"), limit)
	case "empty":
		count, err := h.EmptyTrash(ctx, owner, library)
		return map[string]int64{"deleted_count": count}, err
	case "details":
		a, err := h.repository.GetAsset(ctx, owner, library, id)
		if guest(ctx) {
			a = guestAsset(a)
		}
		return a, err
	}
	return h.editGalleryItem(ctx, decoder, action, owner, library, id)
}

// A missing property must never turn a private photo public or clear a cover.
// Explicit false and an explicit empty asset ID are meaningful owner choices.
func (h *HTTPHandler) editGalleryItem(ctx context.Context, decoder *json.Decoder, action, owner, library, id string) (any, error) {
	switch action {
	case "private":
		var in struct {
			Private *bool `json:"private"`
		}
		if singleCatalogValue(decoder, &in) && in.Private != nil {
			return h.repository.SetPrivate(ctx, owner, library, id, *in.Private)
		}
	case "portrait":
		var in struct {
			Asset  *string         `json:"asset_id"`
			Region *PortraitRegion `json:"region"`
		}
		if singleCatalogValue(decoder, &in) && in.Asset != nil {
			subject, err := h.repository.SetCover(ctx, owner, library, id, *in.Asset, in.Region)
			return map[string]Subject{"subject": subject}, err
		}
	case "rename":
		var in struct {
			Label string `json:"label"`
		}
		if singleCatalogValue(decoder, &in) {
			return h.repository.RenameSubject(ctx, owner, library, id, in.Label)
		}
	}
	return nil, ErrInvalid
}

func (h *HTTPHandler) backupRoute(w http.ResponseWriter, r *http.Request, owner, library string) {
	ctx := r.Context()
	if err := h.repository.requireOwnedLibrary(ctx, owner, library); err != nil {
		writeLibraryError(w, err)
		return
	}
	if r.Method == "GET" {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="Photos.zip"`)
		w.Header().Set("Cache-Control", "no-store")
		if err := h.writeBackup(ctx, w, owner, library); err != nil {
			// Never let a client treat a short stream as a complete backup.
			slog.Warn("backup interrupted", "error", err)
			panic(http.ErrAbortHandler)
		}
		return
	}
	result, err := h.restoreBackup(ctx, owner, library, http.MaxBytesReader(w, r.Body, 1<<40))
	if errors.Is(err, ErrAlreadyExists) {
		http.Error(w, "Restore into an empty library.", http.StatusConflict)
		return
	}
	catalogResult(w, http.StatusOK, result, err)
}
