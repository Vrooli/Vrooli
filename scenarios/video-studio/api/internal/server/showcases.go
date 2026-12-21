package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"video-studio/internal/store"
)

func (s *Server) handleShowcases(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	q := r.URL.Query()
	count := 3
	if q.Has("count") {
		var err error
		count, err = strconv.Atoi(q.Get("count"))
		if err != nil || count < 1 || count > 100 {
			writeError(w, 400, "invalid_count", "count must be 1 to 100")
			return
		}
	}
	routes, err := s.quality.ShowcasePlan(r.Context(), q.Get("format"))
	if err != nil {
		writeQualityError(w, err)
		return
	}
	if count > len(routes) {
		count = len(routes)
	}
	writeJSON(w, 200, map[string]any{"items": routes, "batch": routes[:count], "total": len(routes)})
}

func (s *Server) handleVersionMetadata(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Models map[string]string `json:"models"`
		Audio  string            `json:"audio_codec"`
		Video  string            `json:"video_codec"`
	}
	if err := decodeJSON(r, &body); err != nil || (body.Models == nil && body.Audio == "" && body.Video == "") {
		writeError(w, 400, "invalid_metadata", "provide models, audio_codec or video_codec")
		return
	}
	ctx := r.Context()
	id := r.PathValue("id")
	if _, err := s.store.GetVersion(ctx, id); errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "not_found", "version not found")
		return
	} else if err != nil {
		writeError(w, 500, "read_failed", err.Error())
		return
	}
	if body.Models == nil {
		body.Models = map[string]string{}
	}
	models, _ := json.Marshal(body.Models)
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `UPDATE versions SET models_json=json_patch(coalesce(nullif(models_json,'null'),'{}'),?),audio_codec=coalesce(nullif(?,''),audio_codec),video_codec=coalesce(nullif(?,''),video_codec),has_audio=CASE WHEN ?<>'' THEN 1 ELSE has_audio END WHERE id=?`, string(models), body.Audio, body.Video, body.Audio, id)
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE media SET audio_codec=coalesce(nullif(?,''),audio_codec), video_codec=coalesce(nullif(?,''),video_codec),has_audio=CASE WHEN ?<>'' THEN 1 ELSE has_audio END WHERE version_id=? AND role='picture'`, body.Audio, body.Video, body.Audio, id)
		}
		if err == nil {
			err = tx.Commit()
		}
	}
	if err != nil {
		writeError(w, 500, "metadata_failed", err.Error())
		return
	}
	v, err := s.store.GetVersion(ctx, id)
	if err != nil {
		writeError(w, 500, "read_failed", err.Error())
		return
	}
	writeJSON(w, 200, v)
}
