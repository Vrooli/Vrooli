//go:build audio_lab

package voiceclone

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"audio-tools/internal/audioformat"
	clone "audio-tools/internal/voiceclone"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

type engine func(context.Context, string, []byte, int) ([]byte, error)

func (f engine) Synthesize(ctx context.Context, text string, pcm []byte, steps int) ([]byte, error) {
	return f(ctx, text, pcm, steps)
}

func TestAuditionTransportRequiresExplicitSameOwnerExactWAVApproval(t *testing.T) {
	var calls int
	service, err := clone.New(engine(func(_ context.Context, text string, pcm []byte, _ int) ([]byte, error) {
		calls++
		require.Equal(t, "Listen, café.", text)
		require.Len(t, pcm, 240_000)
		return []byte{12, 34}, nil
	}))
	require.NoError(t, err)
	defer service.Close()
	router := mux.NewRouter()
	Module(service).Mount(router)
	var grant struct{ Receipt, ReferenceID string }

	send := func(method, suffix, user, origin, intent string, wav []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://audio.test"+Path+suffix, bytes.NewReader(wav))
		r.Header.Set("Content-Type", "audio/wav")
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Vrooli-Clone-Intent", intent)
		r.Header.Set("X-Vrooli-Clone-Reference", grant.ReferenceID)
		r.Header.Set("X-Vrooli-Clone-Receipt", grant.Receipt)
		r.Header.Set("X-Vrooli-Clone-Text", "Listen%2C%20caf%C3%A9.")
		if user != "" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
				Kind: identity.ActorHuman, Subject: user, Source: identity.SourceScenarioAuthenticator, Verified: true,
			}))
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		return rec
	}
	origin := "https://audio.test"
	wav := audioformat.WAVFromPCM16Mono(bytes.Repeat([]byte{2, 3}, 120_000), clone.SampleRate)
	require.Equal(t, 401, send("POST", "/approval", "", origin, ownVoice, wav).Code)
	require.Equal(t, 403, send("POST", "/approval", "alice", "https://other.test", ownVoice, wav).Code)
	require.Equal(t, 403, send("POST", "/approval", "alice", "", ownVoice, wav).Code)
	require.Equal(t, 403, send("POST", "/approval?q=private", "alice", origin, ownVoice, wav).Code)
	require.Equal(t, 400, send("POST", "/approval", "alice", origin, "", wav).Code)
	require.Equal(t, 413, send("POST", "/approval", "alice", origin, ownVoice, make([]byte, maxWAVBytes+1)).Code)
	require.Equal(t, 400, send("POST", "/approval", "alice", origin, ownVoice, wav[:len(wav)-2]).Code)
	require.Equal(t, 204, send("GET", "", "alice", "", "", nil).Code)
	require.Equal(t, 403, send("POST", "", "alice", origin, "", wav).Code)
	accepted := send("POST", "/approval", "alice", origin, ownVoice, wav)
	require.Equal(t, 201, accepted.Code)
	require.NoError(t, json.Unmarshal(accepted.Body.Bytes(), &grant))
	require.Equal(t, 403, send("POST", "", "bob", origin, "", wav).Code)
	require.Equal(t, 403, send("DELETE", "/approval", "bob", origin, "", nil).Code)
	changed := bytes.Clone(wav)
	changed[len(changed)-1] ^= 1
	require.Equal(t, 403, send("POST", "", "alice", origin, "", changed).Code)
	require.Zero(t, calls)
	synthesized := send("POST", "", "alice", origin, "", wav)
	require.Equal(t, 200, synthesized.Code)
	require.Equal(t, "audio/wav", synthesized.Header().Get("Content-Type"))
	require.Equal(t, []byte{12, 34}, synthesized.Body.Bytes()[44:])
	require.Equal(t, 403, send("POST", "", "alice", origin, "", wav).Code)
	require.Equal(t, 1, calls)
	accepted = send("POST", "/approval", "alice", origin, ownVoice, wav)
	require.NoError(t, json.Unmarshal(accepted.Body.Bytes(), &grant))
	require.Equal(t, 204, send("DELETE", "/approval", "alice", origin, "", nil).Code)
	require.Equal(t, 403, send("POST", "", "alice", origin, "", wav).Code)
	require.Equal(t, 1, calls)
}

func TestNoncanonicalReferenceAndOversizedChunkedBodies(t *testing.T) {
	valid := audioformat.WAVFromPCM16Mono(make([]byte, 240_000), clone.SampleRate)
	require.True(t, canonicalWAV(valid))
	for idx := 0; idx < 44; idx++ {
		wav := bytes.Clone(valid)
		wav[idx] ^= 1
		require.Falsef(t, canonicalWAV(wav), "byte %d escaped verification", idx)
	}
	for _, size := range []int{1, 43, minWAVBytes - 1, maxWAVBytes + 1} {
		r := httptest.NewRequest("POST", Path, bytes.NewReader(make([]byte, size)))
		r.ContentLength = -1
		r.Header.Set("Content-Type", "audio/wav")
		pcm, err := readReference(httptest.NewRecorder(), r)
		require.Nil(t, pcm)
		if size > maxWAVBytes {
			require.ErrorIs(t, err, errTooLarge)
		} else {
			require.ErrorIs(t, err, clone.ErrInput)
		}
	}
}
