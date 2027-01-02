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
	// Wrapped engine and consent errors may contain the source transcript,
	// submitted identifiers or worker diagnostics. Only return public causes.
	for _, failure := range [...]struct {
		cause  error
		status int
		code   string
	}{
		{cloneconsent.ErrConsentMissing, http.StatusForbidden, "consent_required"},
		{cloneconsent.ErrConsentDigestMismatch, http.StatusForbidden, "consent_source_mismatch"},
		{cloneconsent.ErrConsentExpired, http.StatusForbidden, "consent_expired"},
		{cloneconsent.ErrConsentRevoked, http.StatusForbidden, "consent_revoked"},
		{cloneconsent.ErrConsentNotYetValid, http.StatusForbidden, "consent_not_yet_valid"},
		{cloneconsent.ErrConsentInvalid, http.StatusForbidden, "consent_invalid"},
		{cloneconsent.ErrAuthorityUnavailable, http.StatusServiceUnavailable, "consent_authority_unavailable"},
		{voicepcm.ErrSampleTooShort, http.StatusUnprocessableEntity, "small_sample_guard"},
		{voicepcm.ErrSampleTooLong, http.StatusUnprocessableEntity, "small_sample_guard"},
		{voicepcm.ErrSampleInsufficientVoice, http.StatusUnprocessableEntity, "small_sample_guard"},
		{voicepcm.ErrAudioInvalid, http.StatusBadRequest, "invalid_request"},
		{voicepcm.ErrTextInvalid, http.StatusBadRequest, "invalid_request"},
		{intclone.ErrExtractorBusy, http.StatusServiceUnavailable, "extractor_busy"},
		{intclone.ErrEngineUnavailable, http.StatusServiceUnavailable, "engine_unavailable"},
		{intclone.ErrEngineFailed, http.StatusBadGateway, "engine_failed"},
		{context.DeadlineExceeded, http.StatusGatewayTimeout, "timeout"},
		{context.Canceled, http.StatusRequestTimeout, "canceled"},
	} {
		if errors.Is(err, failure.cause) {
			writeJSON(w, failure.status, errorBody{Error: failure.code, Message: failure.cause.Error()})
			return
		}
	}
	writeJSON(w, http.StatusInternalServerError, errorBody{Error: "internal_error", Message: "voice processing failed"})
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
			return nil, errors.New("invalid multipart body")
		}
		name := part.FormName()
		limit, ok := limits[name]
		if !ok {
			_ = part.Close()
			return nil, errors.New("unexpected form field")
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
		"qualify":       16,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid_request", Message: err.Error()})
		return
	}
	var qualify bool
	if raw, present := parts["qualify"]; present {
		qualify, err = strconv.ParseBool(strings.TrimSpace(string(raw)))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid_request", Message: "qualify requires a boolean"})
			return
		}
	}
	xVector := strings.EqualFold(strings.TrimSpace(string(parts["x_vector_only"])), "true") || string(parts["x_vector_only"]) == "1"
	out, err := h.service.Synthesize(r.Context(), intclone.SynthesizeInput{
		SourceWAV: parts["source"], ConsentJSON: parts["consent"],
		Text: string(parts["text"]), Language: strings.TrimSpace(string(parts["language"])),
		XVectorOnly: xVector, Qualify: qualify,
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	if qualify {
		writeJSON(w, http.StatusOK, out.Qualification)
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
