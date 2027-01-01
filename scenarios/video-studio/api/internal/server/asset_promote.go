package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"video-studio/internal/library"
	"video-studio/internal/store"
)

// handlePromoteToAsset pushes locally registered bytes into Asset Studio's
// managed BlobStore with provenance, then records an asset:// location beside
// the existing source location. Asset Studio keeps its own release authority:
// the ingested asset enters in_review and the operator releases it there; Video
// Studio never marks it released on the operator's behalf.
func (s *Server) handlePromoteToAsset(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	loc, err := s.store.GetLocation(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	if loc.Scheme == "asset" {
		writeError(w, http.StatusConflict, "already_asset", "location is already an asset:// reference")
		return
	}
	var body struct {
		AssetStudioURL string `json:"asset_studio_url"`
		AltText        string `json:"alt_text"`
		Label          string `json:"label"`
		Rights         string `json:"rights"`
		MediaType      string `json:"media_type"`
		Width          int    `json:"width"`
		Height         int    `json:"height"`
		ActorID        string `json:"actor_id"`
		ActorKind      string `json:"actor_kind"`
		Strategy       string `json:"strategy"`
		ModelBacked    bool   `json:"model_backed"`
		Model          string `json:"model"`
		Prompt         string `json:"prompt"`
		NegativePrompt string `json:"negative_prompt"`
		Seed           string `json:"seed"`
		Parameters     string `json:"parameters"`
	}
	if err := decodeJSON(r, &body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	path, err := s.resolver.ResolveURI(loc.URI)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "not_local", "only locally resolvable locations can be promoted to Asset Studio: "+err.Error())
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "source_missing", err.Error())
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "source_empty", "source location has no bytes")
		return
	}
	sha, size, err := library.HashReader(bytes.NewReader(data))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "hash_failed", err.Error())
		return
	}
	if err := s.store.ApplyVerifiedMediaChecksum(ctx, loc.MediaID, sha, size); err != nil {
		writeMediaError(w, http.StatusInternalServerError, "media_verification_failed", err)
		return
	}
	var versionID, mediaRole, mediaMime string
	var mediaWidth, mediaHeight int
	err = s.store.DB().QueryRowContext(ctx, `SELECT version_id, role, width, height, mime_type FROM media WHERE id=?`, loc.MediaID).
		Scan(&versionID, &mediaRole, &mediaWidth, &mediaHeight, &mediaMime)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "media_read_failed", err.Error())
		return
	}
	width, height := body.Width, body.Height
	if width <= 0 {
		width = mediaWidth
	}
	if height <= 0 {
		height = mediaHeight
	}
	if width <= 0 || height <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "dimensions_required", "asset ingest requires positive width and height; supply them in the request or media metadata")
		return
	}
	mediaType := strings.TrimSpace(body.MediaType)
	if mediaType == "" {
		mediaType = strings.TrimSpace(mediaMime)
	}
	if mediaType == "" {
		mediaType = library.MimeForExt(path)
	}
	assetStudioURL := strings.TrimRight(strings.TrimSpace(body.AssetStudioURL), "/")
	if assetStudioURL == "" {
		assetStudioURL = s.resolver.AssetStudioURL()
	}
	if assetStudioURL == "" {
		writeError(w, http.StatusUnprocessableEntity, "asset_studio_unavailable", "set ASSET_STUDIO_API_URL or supply asset_studio_url to promote bytes into Asset Studio")
		return
	}
	altText := strings.TrimSpace(body.AltText)
	if altText == "" {
		if version, verr := s.store.GetVersion(ctx, versionID); verr == nil {
			altText = strings.TrimSpace(version.Summary)
			if altText == "" {
				if work, werr := s.store.GetWork(ctx, version.WorkID); werr == nil {
					altText = strings.TrimSpace(work.Title)
				}
			}
		}
	}
	if altText == "" {
		writeError(w, http.StatusUnprocessableEntity, "alt_text_required", "promote-to-asset requires alt_text (or a version summary/work title)")
		return
	}
	actorID := strings.TrimSpace(body.ActorID)
	if actorID == "" {
		actorID = "operator"
	}
	actorKind := strings.TrimSpace(body.ActorKind)
	if actorKind == "" {
		actorKind = "operator"
	}
	strategy := strings.TrimSpace(body.Strategy)
	if strategy == "" {
		strategy = "rendered"
	}
	parameters := strings.TrimSpace(body.Parameters)
	if parameters == "" {
		parameters = fmt.Sprintf(`{"media_role":%q}`, mediaRole)
	}
	ingest := map[string]any{
		"image":     base64.StdEncoding.EncodeToString(data),
		"mediaType": mediaType,
		"altText":   altText,
		"width":     width,
		"height":    height,
		"actorId":   actorID,
		"actorKind": actorKind,
		"provenance": map[string]any{
			"producingScenario": "video-studio",
			"strategy":          strategy,
			"modelBacked":       body.ModelBacked,
			"model":             body.Model,
			"prompt":            body.Prompt,
			"negativePrompt":    body.NegativePrompt,
			"seed":              body.Seed,
			"parameters":        parameters,
		},
	}
	raw, err := json.Marshal(ingest)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encode_failed", err.Error())
		return
	}
	endpoint := assetStudioURL + "/vrooli.asset_studio.v1.studio.StudioService/IngestExternalAsset"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_asset_studio_url", err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "asset_studio_unreachable", err.Error())
		return
	}
	defer resp.Body.Close()
	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		var envelope struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(respRaw, &envelope)
		msg := strings.TrimSpace(envelope.Message)
		if msg == "" {
			msg = strings.TrimSpace(string(respRaw))
		}
		if envelope.Code != "" {
			msg = envelope.Code + ": " + msg
		}
		writeError(w, http.StatusUnprocessableEntity, "asset_ingest_failed", msg)
		return
	}
	var ingested struct {
		Asset struct {
			ID        string `json:"id"`
			Status    string `json:"status"`
			MediaType string `json:"mediaType"`
			Width     int32  `json:"width"`
			Height    int32  `json:"height"`
		} `json:"asset"`
	}
	if err := json.Unmarshal(respRaw, &ingested); err != nil || ingested.Asset.ID == "" {
		writeError(w, http.StatusBadGateway, "asset_ingest_response_invalid", "Asset Studio did not return an asset id")
		return
	}
	available := true
	now := time.Now().UTC().Format(time.RFC3339)
	rights := strings.TrimSpace(body.Rights)
	if rights == "" {
		rights = loc.Rights
	}
	if rights == "" {
		rights = "own-work"
	}
	label := strings.TrimSpace(body.Label)
	if label == "" {
		label = "asset-studio"
	}
	created, err := s.store.UpsertLocation(ctx, store.UpsertLocationParams{
		MediaID: loc.MediaID, URI: "asset://" + ingested.Asset.ID, Scheme: "asset", Provider: "asset-studio",
		Label: label, Managed: false, Available: &available,
		VerifiedChecksum: sha, VerifiedSizeBytes: size, VerifiedAt: now,
		Rights: rights, Retention: "durable", PromotionStatus: "asset-studio-in-review",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "register_asset_failed", err.Error())
		return
	}
	if loc.ID != created.ID {
		_ = s.store.SetLocationPromotion(ctx, loc.ID, "promoted-asset")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source": loc, "location": created, "asset": ingested.Asset,
		"asset_studio_url": assetStudioURL,
		"note":             "Asset Studio admitted the bytes in_review; the operator releases the asset there after its normal verdict.",
	})
}
