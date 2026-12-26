package voiceclone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/api-core/cloneconsent"
	"github.com/vrooli/api-core/voicepcm"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"audio-tools/internal/logx"
	intclone "audio-tools/internal/voiceclone"
)

const (
	maxSynthesizeRequestBytes = 12 << 20
	maxExtractRequestBytes    = 100 << 20
	maxConsentBytes           = 64 << 10
	maxTextBytes              = 32 << 10
)

type handler struct {
	service *intclone.Service
	logger  logx.Logger
}

type errorBody struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *handler) fail(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	switch {
	case errors.Is(err, cloneconsent.ErrConsentMissing):
		status, code = http.StatusForbidden, "consent_required"
	case errors.Is(err, cloneconsent.ErrConsentDigestMismatch):
		status, code = http.StatusForbidden, "consent_source_mismatch"
	case errors.Is(err, cloneconsent.ErrConsentExpired):
		status, code = http.StatusForbidden, "consent_expired"
	case errors.Is(err, cloneconsent.ErrConsentRevoked):
		status, code = http.StatusForbidden, "consent_revoked"
	case errors.Is(err, cloneconsent.ErrConsentNotYetValid):
		status, code = http.StatusForbidden, "consent_not_yet_valid"
	case errors.Is(err, cloneconsent.ErrConsentInvalid):
		status, code = http.StatusForbidden, "consent_invalid"
	case errors.Is(err, cloneconsent.ErrAuthorityUnavailable):
		status, code = http.StatusServiceUnavailable, "consent_authority_unavailable"
	case errors.Is(err, voicepcm.ErrSampleTooShort), errors.Is(err, voicepcm.ErrSampleTooLong),
		errors.Is(err, voicepcm.ErrSampleInsufficientVoice):
		status, code = http.StatusUnprocessableEntity, "small_sample_guard"
	case errors.Is(err, voicepcm.ErrAudioInvalid), errors.Is(err, voicepcm.ErrTextInvalid):
		status, code = http.StatusBadRequest, "invalid_request"
	case errors.Is(err, intclone.ErrExtractorBusy):
		status, code = http.StatusServiceUnavailable, "extractor_busy"
	case errors.Is(err, intclone.ErrEngineUnavailable):
		status, code = http.StatusServiceUnavailable, "engine_unavailable"
	case errors.Is(err, intclone.ErrEngineFailed):
		status, code = http.StatusBadGateway, "engine_failed"
	case errors.Is(err, context.DeadlineExceeded):
		status, code = http.StatusGatewayTimeout, "timeout"
	case errors.Is(err, context.Canceled):
		status, code = http.StatusRequestTimeout, "canceled"
	}
	// Refusals never echo audio or consent payloads; the message names only
	// the safe failure class and guard reason.
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	writeJSON(w, status, errorBody{Error: code, Message: msg})
}

// readMultipart streams bounded named parts into memory. It rejects unknown
// fields, duplicate fields and oversized parts before the service sees them.
func readMultipart(w http.ResponseWriter, r *http.Request, limits map[string]int64) (map[string][]byte, error) {
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, errors.New("multipart/form-data required")
	}
	mr := multipart.NewReader(r.Body, params["boundary"])
	out := make(map[string][]byte, len(limits))
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read multipart: %w", err)
		}
		name := part.FormName()
		limit, ok := limits[name]
		if !ok {
			_ = part.Close()
			return nil, fmt.Errorf("unexpected form field %q", name)
		}
		if _, dup := out[name]; dup {
			_ = part.Close()
			return nil, fmt.Errorf("duplicate form field %q", name)
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		_ = part.Close()
		if err != nil {
			return nil, fmt.Errorf("read field %q: %w", name, err)
		}
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("form field %q exceeds %d bytes", name, limit)
		}
		out[name] = data
	}
	return out, nil
}

func (h *handler) readiness(w http.ResponseWriter, _ *http.Request) {
	if h.service == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: "engine_unavailable", Message: "voiceclone service not configured"})
		return
	}
	writeJSON(w, http.StatusOK, h.service.Readiness())
}

func (h *handler) synthesize(w http.ResponseWriter, r *http.Request) {
	if h.service == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: "engine_unavailable", Message: "voiceclone service not configured"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSynthesizeRequestBytes)
	parts, err := readMultipart(w, r, map[string]int64{
		"source":        voicepcm.MaxSourceBytes,
		"consent":       maxConsentBytes,
		"text":          maxTextBytes,
		"language":      128,
		"x_vector_only": 16,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid_request", Message: err.Error()})
		return
	}
	xVector := strings.EqualFold(strings.TrimSpace(string(parts["x_vector_only"])), "true") || string(parts["x_vector_only"]) == "1"
	out, err := h.service.Synthesize(r.Context(), intclone.SynthesizeInput{
		SourceWAV: parts["source"], ConsentJSON: parts["consent"],
		Text: string(parts["text"]), Language: strings.TrimSpace(string(parts["language"])),
		XVectorOnly: xVector,
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	hdr := w.Header()
	hdr.Set("Content-Type", "audio/wav")
	hdr.Set("Cache-Control", "no-store")
	hdr.Set("X-Voiceclone-Route", out.RouteID)
	hdr.Set("X-Voiceclone-Consent-Id", out.ConsentID)
	hdr.Set("X-Voiceclone-Source-Sha256", out.SourceSHA256)
	hdr.Set("X-Voiceclone-Source-Duration-Ms", strconv.FormatFloat(out.SourceDurationMs, 'f', 1, 64))
	hdr.Set("X-Voiceclone-Audio-Duration-Ms", strconv.FormatFloat(out.DurationMs, 'f', 1, 64))
	hdr.Set("X-Voiceclone-Latency-Ms", strconv.FormatFloat(out.LatencyMs, 'f', 1, 64))
	hdr.Set("X-Voiceclone-Gen-Ms", strconv.FormatFloat(out.GenMs, 'f', 1, 64))
	hdr.Set("X-Voiceclone-Load-Ms", strconv.FormatFloat(out.LoadMs, 'f', 1, 64))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out.WAV)
}

func (h *handler) extract(w http.ResponseWriter, r *http.Request) {
	if h.service == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: "engine_unavailable", Message: "voiceclone service not configured"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxExtractRequestBytes)
	parts, err := readMultipart(w, r, map[string]int64{
		"audio":  voicepcm.MaxExtractBytes,
		"target": voicepcm.MaxExtractBytes,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid_request", Message: err.Error()})
		return
	}
	out, err := h.service.Extract(r.Context(), intclone.ExtractInput{
		AudioWAV: parts["audio"], TargetWAV: parts["target"],
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	hdr := w.Header()
	hdr.Set("Content-Type", "audio/wav")
	hdr.Set("Cache-Control", "no-store")
	hdr.Set("X-Voiceclone-Extract-Route", out.RouteID)
	hdr.Set("X-Voiceclone-Audio-Duration-Ms", strconv.FormatFloat(out.DurationMs, 'f', 1, 64))
	hdr.Set("X-Voiceclone-Latency-Ms", strconv.FormatFloat(out.LatencyMs, 'f', 1, 64))
	hdr.Set("X-Extract-Snr-Est-Db", strconv.FormatFloat(out.Stats.SNREstDB, 'f', 2, 64))
	hdr.Set("X-Extract-Hf-Ratio", strconv.FormatFloat(out.Stats.HFRatio, 'f', 4, 64))
	hdr.Set("X-Extract-Low-Ratio", strconv.FormatFloat(out.Stats.LowRatio, 'f', 4, 64))
	hdr.Set("X-Extract-Hf-Flatness", strconv.FormatFloat(out.Stats.HFFlatness, 'f', 4, 64))
	hdr.Set("X-Extract-Method", out.Stats.Method)
	hdr.Set("X-Extract-Backend", out.Stats.Backend)
	hdr.Set("X-Extract-Neural-Available", strconv.FormatBool(out.Stats.NeuralAvailable))
	hdr.Set("X-Extract-Denoise-Applied", strconv.FormatBool(out.Stats.DenoiseApplied))
	if out.TargetMatchBefore != nil {
		hdr.Set("X-Extract-Target-Match-Before", fmt.Sprintf("%.6f", *out.TargetMatchBefore))
	}
	if out.TargetMatchAfter != nil {
		hdr.Set("X-Extract-Target-Match-After", fmt.Sprintf("%.6f", *out.TargetMatchAfter))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out.WAV)
}
