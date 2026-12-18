//go:build audio_lab

// Package voiceclone mounts the explicitly staged local audition surface.
package voiceclone

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"audio-tools/internal/modulekit"
	clone "audio-tools/internal/voiceclone"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
)

const (
	Path          = "/api/v1/tts/voice-clone"
	maxWAVBytes   = 44 + 20*clone.SampleRate*2
	minWAVBytes   = 44 + 5*clone.SampleRate*2
	ownVoice      = "self-voice-once"
	attemptHeader = "X-Vrooli-Clone-Attempt"
)

type audition struct {
	engine *clone.Service
	intake chan struct{}
}

// Module is used only by a lab composition with an explicitly isolated
// engine. Bootstrap and model catalog discovery cannot select this adapter.
func Module(engine *clone.Service) modulekit.Module {
	h := audition{engine: engine, intake: make(chan struct{}, 1)}
	return modulekit.Module{
		Name: "voiceclone-audition",
		Mount: func(r *mux.Router) {
			r.HandleFunc(Path, h.guard(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})).Methods(http.MethodGet)
			r.HandleFunc(Path+"/approval", h.guard(h.approve)).Methods(http.MethodPost)
			r.HandleFunc(Path+"/approval", h.guard(h.revoke)).Methods(http.MethodDelete)
			r.HandleFunc(Path, h.guard(h.synthesize)).Methods(http.MethodPost)
		},
	}
}

func (a audition) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if a.engine == nil {
			http.Error(w, "audition unavailable", http.StatusNotFound)
			return
		}
		if !a.engine.CanAccess(r.Context()) {
			http.Error(w, "verified human identity required", http.StatusUnauthorized)
			return
		}
		if r.URL.RawQuery != "" || (r.Method != http.MethodGet && !apihttp.MatchesWebSocketOrigin(r)) {
			http.Error(w, "same-origin audition request required", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (a audition) approve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Vrooli-Clone-Intent") != ownVoice {
		http.Error(w, "explicit self-voice audition approval required", http.StatusBadRequest)
		return
	}
	attempt, err := approvalAttemptID(r)
	if err != nil {
		replyError(w, err)
		return
	}
	pcm, err := a.readReference(w, r)
	if err != nil {
		replyError(w, err)
		return
	}
	defer clear(pcm)
	source, err := uuid.NewRandom()
	if err != nil {
		replyError(w, clone.ErrInference)
		return
	}
	id := source.String()
	receipt, err := a.engine.ApproveOwnVoiceAttempt(r.Context(), clone.Scope{
		Purpose: clone.Purpose, Provider: clone.Provider, Model: clone.Model,
		ReferenceID: id, SHA256: sha256.Sum256(pcm),
	}, attempt)
	if err != nil {
		replyError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(struct {
		ReferenceID string `json:"referenceId"`
		Receipt     string `json:"receipt"`
		ExpiresAt   string `json:"expiresAt"`
	}{id, receipt.Token, receipt.ExpiresAt.Format(time.RFC3339Nano)}); err != nil {
		// A disconnected recipient cannot finish the approved operation.
		_ = a.engine.Revoke(context.WithoutCancel(r.Context()), receipt.Token)
	}
}

func (a audition) revoke(w http.ResponseWriter, r *http.Request) {
	attempt, err := approvalAttemptID(r)
	token := r.Header.Get("X-Vrooli-Clone-Receipt")
	switch {
	case err != nil || (attempt != "" && token != ""):
		err = clone.ErrInput
	case attempt != "":
		err = a.engine.RevokeOwnVoiceAttempt(r.Context(), attempt)
	default:
		err = a.engine.Revoke(r.Context(), token)
	}
	if err != nil {
		replyError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func approvalAttemptID(r *http.Request) (string, error) {
	value := r.Header.Get(attemptHeader)
	if value == "" {
		return "", nil
	}
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil || id.String() != value {
		return "", clone.ErrInput
	}
	return value, nil
}

func (a audition) synthesize(w http.ResponseWriter, r *http.Request) {
	receipt := r.Header.Get("X-Vrooli-Clone-Receipt")
	if receipt == "" {
		replyError(w, clone.ErrConsent)
		return
	}
	encoded := r.Header.Get("X-Vrooli-Clone-Text")
	if len(encoded) > 512*3 {
		replyError(w, clone.ErrInput)
		return
	}
	text, err := url.PathUnescape(encoded)
	if err != nil {
		replyError(w, clone.ErrInput)
		return
	}
	pcm, err := a.readReference(w, r)
	if err != nil {
		replyError(w, err)
		return
	}
	wav, err := a.engine.Execute(r.Context(), clone.Request{
		Purpose: clone.Purpose, Provider: clone.Provider, Model: clone.Model,
		ReferenceID: r.Header.Get("X-Vrooli-Clone-Reference"), Receipt: receipt,
		Text: text, ReferencePCM: pcm,
	})
	if err != nil {
		replyError(w, err)
		return
	}
	defer clear(wav)
	w.Header().Set("Content-Type", "audio/wav")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(wav)
}

func (a audition) readReference(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	select {
	case a.intake <- struct{}{}:
		defer func() { <-a.intake }()
	default:
		return nil, clone.ErrBusy
	}
	controller := http.NewResponseController(w)
	if err := controller.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return nil, clone.ErrInference
	}
	defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	return readReference(w, r)
}

func readReference(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if r.Header.Get("Content-Type") != "audio/wav" {
		return nil, clone.ErrInput
	}
	if r.ContentLength > maxWAVBytes {
		return nil, errTooLarge
	}
	payload := make([]byte, maxWAVBytes+1)
	defer func() { clear(payload[:44]) }()
	// Use one owned allocation so rejection can clear the entire read buffer.
	r.Body = http.MaxBytesReader(w, r.Body, maxWAVBytes)
	read, err := io.ReadFull(r.Body, payload)
	defer r.Body.Close()
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		clear(payload)
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return nil, errTooLarge
		}
		return nil, clone.ErrInput
	}
	if !canonicalWAV(payload[:read]) {
		clear(payload)
		return nil, clone.ErrInput
	}
	return payload[44:read:read], nil
}

func canonicalWAV(wav []byte) bool {
	// This narrow audition accepts unambiguous PCM16 WAV only. Every header
	// field is pinned so the PCM digest identifies the exact accepted file.
	return len(wav) >= minWAVBytes && len(wav) <= maxWAVBytes && len(wav)%2 == 0 &&
		bytes.Equal(wav[:4], []byte("RIFF")) && binary.LittleEndian.Uint32(wav[4:8]) == uint32(len(wav)-8) &&
		bytes.Equal(wav[8:16], []byte("WAVEfmt ")) && binary.LittleEndian.Uint32(wav[16:20]) == 16 &&
		binary.LittleEndian.Uint16(wav[20:22]) == 1 && binary.LittleEndian.Uint16(wav[22:24]) == 1 &&
		binary.LittleEndian.Uint32(wav[24:28]) == clone.SampleRate &&
		binary.LittleEndian.Uint32(wav[28:32]) == clone.SampleRate*2 &&
		binary.LittleEndian.Uint16(wav[32:34]) == 2 && binary.LittleEndian.Uint16(wav[34:36]) == 16 &&
		bytes.Equal(wav[36:40], []byte("data")) && binary.LittleEndian.Uint32(wav[40:44]) == uint32(len(wav)-44)
}

var errTooLarge = errors.New("voice reference exceeds the audition limit")

func replyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errTooLarge):
		http.Error(w, "voice reference exceeds the audition limit", http.StatusRequestEntityTooLarge)
	case errors.Is(err, clone.ErrInput):
		http.Error(w, "use a 5–20 second, mono 24 kHz PCM16 WAV and text under 512 bytes", http.StatusBadRequest)
	case errors.Is(err, clone.ErrConsent):
		http.Error(w, "approval is invalid, expired, revoked, or used", http.StatusForbidden)
	case errors.Is(err, clone.ErrBusy):
		http.Error(w, "audition capacity is busy", http.StatusTooManyRequests)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		http.Error(w, "audition canceled or timed out", http.StatusRequestTimeout)
	default:
		http.Error(w, "local audition could not complete", http.StatusServiceUnavailable)
	}
}
