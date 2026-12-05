package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/lpbsbatch"
)

func hostedFixturePolicy(origin string) lpbsbatch.DeploymentBatchPolicy {
	return lpbsbatch.DeploymentBatchPolicy{
		Provider: "fixture-provider", Model: "fixture-model", ReceiptOrigin: origin,
		MeterVersion: "fixture-meter-v1", UnitsPerCredit: 1, MaxCostMicros: 30,
		WorkTimeoutSeconds: 2, DeliveryWindowSeconds: 20,
	}
}

func hostedFixtureCredential(context.Context, string, string) (string, error) {
	return "fixture-bearer", nil
}

func writeHostedFixturePolicy(t *testing.T, p lpbsbatch.DeploymentPolicy) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "policy.json")
	payload, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func hostedFixtureScope(feature string) PrivateBatchSpeechScope {
	return PrivateBatchSpeechScope{
		OperationID: "operation-fixture", BusinessAccountID: "private-account", ActorID: "private-actor",
		AppKey: lpbsbatch.SpeechApp, FeatureID: feature, MaxCredits: 1, MaxCostMicros: 30,
	}
}

func hostedFixtureTranscription() PrivateBatchSpeechInput {
	return PrivateBatchSpeechInput{
		Audio: []byte{1, 0, 2, 0}, Format: lpbsbatch.PCM16Format, SampleRateHz: lpbsbatch.TranscriptionRate,
		Language: "en", InitialPrompt: "synthetic fixture",
	}
}

func TestHostedReceiptOptInAndSelectiveBearerLookups(t *testing.T) {
	policy := hostedFixturePolicy("http://127.0.0.1:1")
	path := writeHostedFixturePolicy(t, lpbsbatch.DeploymentPolicy{Version: 1, Transcription: &policy})
	badPath := writeHostedFixturePolicy(t, lpbsbatch.DeploymentPolicy{Version: 99, Transcription: &policy})
	bothPath := writeHostedFixturePolicy(t, lpbsbatch.DeploymentPolicy{Version: 1, Transcription: &policy,
		PresetSynthesis: &lpbsbatch.DeploymentPresetPolicy{
			DeploymentBatchPolicy: policy, Voices: map[string]string{"voice.neutral.default": "af_heart"},
		},
	})
	for _, tc := range []struct {
		name, path, bearer string
		configured, failed bool
		wantKeys           []string
	}{
		{"disabled", "", "", false, false, nil},
		{"invalid policy", badPath, "unused", false, true, nil},
		{"only transcription", path, "fixture-stt", true, false, []string{HostedSTTReceiptTokenField}},
		{"missing owner bearer", path, "", false, true, []string{HostedSTTReceiptTokenField}},
		{"malformed owner bearer", path, "private value\n", false, true, []string{HostedSTTReceiptTokenField}},
		{"second credential unavailable disables both", bothPath, "fixture-stt", false, true, []string{HostedSTTReceiptTokenField, HostedTTSReceiptTokenField}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var keys []string
			speech, synthesis, err := LoadHostedSpeechRoutes(t.Context(), tc.path, func(_ context.Context, id, field string) (string, error) {
				if id != "vrooli/ai-gateway" {
					t.Fatalf("unexpected credential identity %q", id)
				}
				keys = append(keys, field)
				if field == HostedTTSReceiptTokenField {
					return "", errors.New("fixture authority unavailable")
				}
				return tc.bearer, nil
			})
			if speech.Configured() != tc.configured || synthesis.Configured() || (err != nil) != tc.failed ||
				!reflect.DeepEqual(keys, tc.wantKeys) {
				t.Fatalf("configured speech=%v synthesis=%v err=%v env keys=%v", speech.Configured(), synthesis.Configured(), err, keys)
			}
			if err != nil && strings.Contains(err.Error(), "fixture authority unavailable") {
				t.Fatal("underlying authority error escaped startup boundary")
			}
			if tc.configured && speech.WorkTimeout != 2*time.Second {
				t.Fatalf("work timeout=%v", speech.WorkTimeout)
			}
		})
	}
}

func TestHostedReceiptRoutesTransmitCanonicalInputAndReturnMeasuredOutputs(t *testing.T) {
	transcription := hostedFixtureTranscription()
	preset := PrivateBatchSynthesisInput{Text: "é 你", Voice: "af_heart", Language: "en", Format: "wav", Speed: 1.2}
	wav := []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\xc0\x5d\x00\x00\x80\xbb\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x01\x00")
	sourceSpeech := PrivateBatchSpeechResult{
		Text: "This is a fixture.", Language: "en", Provider: "fixture-provider", Model: "fixture-model",
		ReceiptID: "transcript-receipt", ProcessedSamples: 1, CostMicros: 7,
	}
	sourceSynthesis := PrivateBatchSynthesisResult{
		Audio: wav, Format: "wav", Voice: "af_heart", Language: "en", Provider: "fixture-provider",
		Model: "fixture-model", ReceiptID: "synthesis-receipt", ProcessedUnits: 3, CostMicros: 11,
	}
	var requests atomic.Int64
	receiptService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var input, result any
		var bearer, cap string
		switch r.URL.Path {
		case transcribeReceiptPath:
			input, result, bearer, cap = transcription, sourceSpeech, "owner-stt-synthetic", "7"
		case synthesizeReceiptPath:
			input, result, bearer, cap = preset, sourceSynthesis, "owner-tts-synthetic", "30"
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		payload, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		want, err := json.Marshal(input)
		if err != nil {
			t.Error(err)
		}
		if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.Header.Get("Idempotency-Key") != "operation-fixture" ||
			r.Header.Get("Authorization") != "Bearer "+bearer || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Accept") != "application/json" || r.Header.Get("Cookie") != "" ||
			r.Header.Get(lpbsbatch.ReceiptMaxCostHeader) != cap || !bytes.Equal(payload, want) {
			t.Errorf("unexpected request scope on %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(receiptService.Close)
	batch := hostedFixturePolicy(receiptService.URL)
	path := writeHostedFixturePolicy(t, lpbsbatch.DeploymentPolicy{Version: 1, Transcription: &batch,
		PresetSynthesis: &lpbsbatch.DeploymentPresetPolicy{
			DeploymentBatchPolicy: batch, Voices: map[string]string{"voice.neutral.default": "af_heart", "voice.read.default": "af_heart"},
		},
	})
	speech, synthesis, err := LoadHostedSpeechRoutes(t.Context(), path, func(_ context.Context, id, field string) (string, error) {
		if id != HostedReceiptCredentialIdentity {
			t.Fatalf("unexpected credential identity %q", id)
		}
		return map[string]string{
			HostedSTTReceiptTokenField: "owner-stt-synthetic",
			HostedTTSReceiptTokenField: "owner-tts-synthetic",
		}[field], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []*hostedReceiptEndpoint{speech.Transcriber.(*hostedReceiptEndpoint), synthesis.Synthesizer.(*hostedReceiptEndpoint)} {
		if endpoint.http.Transport.(*http.Transport).Proxy != nil {
			t.Fatal("receipt requests can consult an ambient proxy")
		}
	}
	sttScope := hostedFixtureScope(lpbsbatch.TranscriptionFeature)
	sttScope.MaxCostMicros = 7
	gotSpeech, err := speech.Dispatch(t.Context(), sttScope, transcription)
	if err != nil || gotSpeech != sourceSpeech {
		t.Fatalf("transcript=%+v error=%v", gotSpeech, err)
	}
	ttsScope := hostedFixtureScope(lpbsbatch.PresetSynthesisFeature)
	ttsScope.MaxCostMicros = 35
	gotTTS, err := synthesis.Dispatch(t.Context(), ttsScope, preset)
	if err != nil || !reflect.DeepEqual(gotTTS, sourceSynthesis) {
		t.Fatalf("synthesis receipt=%q cost=%d error=%v", gotTTS.ReceiptID, gotTTS.CostMicros, err)
	}
	preset.Voice = "voice.neutral.default"
	if _, err := synthesis.Dispatch(t.Context(), hostedFixtureScope(lpbsbatch.PresetSynthesisFeature), preset); !errors.Is(err, ErrPrivateBatchSpeechRefused) {
		t.Fatalf("unmapped voice error=%v", err)
	}
	if requests.Load() != 2 {
		t.Fatalf("owner receipt service saw %d requests, want 2", requests.Load())
	}
}

func TestHostedReceiptSpendCapPreventsFixtureBillingAndRejectsExcessReceipt(t *testing.T) {
	const fixtureCost = 12
	var billed, requests atomic.Int64
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		limit, err := strconv.ParseInt(r.Header.Get(lpbsbatch.ReceiptMaxCostHeader), 10, 64)
		if err != nil {
			t.Errorf("invalid supplier spending cap: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.Header.Get("Idempotency-Key") {
		case "fixture-prebill-refusal":
			if limit < fixtureCost {
				w.WriteHeader(http.StatusPaymentRequired)
				return
			}
			billed.Add(fixtureCost)
		case "fixture-excess-receipt":
			// An intentionally invalid receipt after work was reported.
			if limit != 11 {
				t.Errorf("fixture excess received cap %d, want 11", limit)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"text":"fixture","provider":"fixture-provider","model":"fixture-model","receipt_id":"receipt","processed_samples":1,"cost_micros":12}`)
	}))
	t.Cleanup(fixture.Close)
	route, err := newHostedTranscriptionRoute(t.Context(), hostedFixturePolicy(fixture.URL), hostedFixtureCredential)
	if err != nil {
		t.Fatal(err)
	}
	scope := hostedFixtureScope(lpbsbatch.TranscriptionFeature)
	scope.MaxCostMicros = 11
	for _, operation := range []string{"fixture-prebill-refusal", "fixture-excess-receipt"} {
		scope.OperationID = operation
		result, err := route.Dispatch(t.Context(), scope, hostedFixtureTranscription())
		if result != (PrivateBatchSpeechResult{}) || !errors.Is(err, ErrPrivateBatchSpeechPending) {
			t.Fatalf("operation=%s result=%+v err=%v", operation, result, err)
		}
	}
	if billed.Load() != 0 || requests.Load() != 2 {
		t.Fatalf("fixture billed=%d requests=%d", billed.Load(), requests.Load())
	}
}

func TestHostedReceiptRechecksCredentialForEveryDispatch(t *testing.T) {
	bearers := make(chan string, 5)
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearers <- r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"text":"fixture","provider":"fixture-provider","model":"fixture-model","receipt_id":"receipt","processed_samples":1,"cost_micros":1}`)
	}))
	t.Cleanup(fixture.Close)
	policy := hostedFixturePolicy(fixture.URL)
	path := writeHostedFixturePolicy(t, lpbsbatch.DeploymentPolicy{Version: 1, Transcription: &policy})
	ownerToken := "startup-synthetic"
	var ownerErr error
	var lookups int
	route, _, err := LoadHostedSpeechRoutes(t.Context(), path, func(_ context.Context, id, field string) (string, error) {
		if id != HostedReceiptCredentialIdentity || field != HostedSTTReceiptTokenField {
			t.Fatalf("unexpected credential lookup %q/%q", id, field)
		}
		lookups++
		return ownerToken, ownerErr
	})
	if err != nil {
		t.Fatal(err)
	}
	if lookups != 1 {
		t.Fatalf("startup credential lookups=%d", lookups)
	}
	scope := hostedFixtureScope(lpbsbatch.TranscriptionFeature)
	for _, current := range []string{"current-synthetic", "rotated-synthetic"} {
		ownerToken = current
		if _, err := route.Dispatch(t.Context(), scope, hostedFixtureTranscription()); err != nil {
			t.Fatal(err)
		}
		if got := <-bearers; got != "Bearer "+current {
			t.Fatalf("supplier received stale credential after lookup %d", lookups)
		}
	}
	ownerToken = ""
	ownerErr = errors.New("fixture binding revoked")
	if _, err := route.Dispatch(t.Context(), scope, hostedFixtureTranscription()); !errors.Is(err, ErrPrivateBatchSpeechPending) {
		t.Fatalf("revoked dispatch error=%v", err)
	}
	ownerErr = nil
	ownerToken = "invalid\n"
	if _, err := route.Dispatch(t.Context(), scope, hostedFixtureTranscription()); !errors.Is(err, ErrPrivateBatchSpeechPending) {
		t.Fatalf("malformed replacement dispatch error=%v", err)
	}
	if len(bearers) != 0 || lookups != 5 {
		t.Fatalf("unexpected supplier requests=%d credential lookups=%d", len(bearers), lookups)
	}
}

func TestHostedReceiptRefusesUnattestedResults(t *testing.T) {
	valid := `{"text":"","provider":"fixture-provider","model":"fixture-model","receipt_id":"receipt","processed_samples":1,"cost_micros":0}`
	for _, tc := range []struct {
		name, body string
		success    bool
	}{
		{"explicit zero cost and silence", valid, true},
		{"missing spend", strings.Replace(valid, `,"cost_micros":0`, "", 1), false},
		{"null spend", strings.Replace(valid, `"cost_micros":0`, `"cost_micros":null`, 1), false},
		{"missing transcript", strings.Replace(valid, `"text":"",`, "", 1), false},
		{"wrong provider", strings.Replace(valid, "fixture-provider", "bad-provider", 1), false},
		{"wrong model", strings.Replace(valid, "fixture-model", "bad-model", 1), false},
		{"missing receipt", strings.Replace(valid, `"receipt"`, `""`, 1), false},
		{"over ceiling", strings.Replace(valid, `"cost_micros":0`, `"cost_micros":31`, 1), false},
		{"units exceed input", strings.Replace(valid, `"processed_samples":1`, `"processed_samples":3`, 1), false},
		{"trailing JSON", valid + "{}", false},
		{"receipt exceeds wire limit", valid + strings.Repeat(" ", 1<<20), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(fixture.Close)
			route, err := newHostedTranscriptionRoute(t.Context(), hostedFixturePolicy(fixture.URL), hostedFixtureCredential)
			if err != nil {
				t.Fatal(err)
			}
			result, err := route.Dispatch(t.Context(), hostedFixtureScope(lpbsbatch.TranscriptionFeature), hostedFixtureTranscription())
			if tc.success {
				if result.ReceiptID != "receipt" || err != nil {
					t.Fatalf("explicit measured result=%+v error=%v", result, err)
				}
			} else if result != (PrivateBatchSpeechResult{}) || !errors.Is(err, ErrPrivateBatchSpeechPending) {
				t.Fatalf("unverified result escaped: %+v error=%v", result, err)
			}
		})
	}
}

func TestHostedReceiptRejectsRedirectBeforeAnySecondRequest(t *testing.T) {
	var targetRequests atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		targetRequests.Add(1)
	}))
	t.Cleanup(target.Close)
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(fixture.Close)
	route, err := newHostedTranscriptionRoute(t.Context(), hostedFixturePolicy(fixture.URL), hostedFixtureCredential)
	if err != nil {
		t.Fatal(err)
	}
	_, err = route.Dispatch(t.Context(), hostedFixtureScope(lpbsbatch.TranscriptionFeature), hostedFixtureTranscription())
	if !errors.Is(err, ErrPrivateBatchSpeechPending) || targetRequests.Load() != 0 {
		t.Fatalf("error=%v target requests=%d", err, targetRequests.Load())
	}
}

func TestHostedPresetRejectsInvalidReceipt(t *testing.T) {
	const receipt = `{"format":"wav","voice":"af_heart","language":"en","provider":"fixture-provider","model":"fixture-model","receipt_id":"receipt","processed_units":3`
	const wav = `,"audio":"UklGRiYAAABXQVZFZm10IBAAAAABAAEAwF0AAIC7AAACABAAZGF0YQIAAAABAA=="}`
	for _, tc := range []struct {
		name string
		body string
	}{
		{"missing cost", receipt + wav},
		{"invalid WAV", receipt + `,"cost_micros":1,"audio":"RklMRQ=="}`},
		{"over signed cap", receipt + `,"cost_micros":12` + wav},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(fixture.Close)
			route, err := newHostedPresetRoute(t.Context(), lpbsbatch.DeploymentPresetPolicy{
				DeploymentBatchPolicy: hostedFixturePolicy(fixture.URL),
				Voices:                map[string]string{"voice.neutral.default": "af_heart"},
			}, hostedFixtureCredential)
			if err != nil {
				t.Fatal(err)
			}
			input := PrivateBatchSynthesisInput{Text: "é 你", Voice: "af_heart", Language: "en", Format: "wav", Speed: 1}
			scope := hostedFixtureScope(lpbsbatch.PresetSynthesisFeature)
			scope.MaxCostMicros = 11
			result, err := route.Dispatch(t.Context(), scope, input)
			if len(result.Audio) != 0 || result.ReceiptID != "" || !errors.Is(err, ErrPrivateBatchSpeechPending) {
				t.Fatalf("unverified synthesis receipt=%q bytes=%d err=%v", result.ReceiptID, len(result.Audio), err)
			}
		})
	}
}

func TestHostedReceiptPropagatesRequesterCancellation(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	fixture := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
		close(stopped)
	}))
	t.Cleanup(fixture.Close)
	policy := hostedFixturePolicy(fixture.URL)
	route, err := newHostedTranscriptionRoute(t.Context(), policy, hostedFixtureCredential)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := route.Dispatch(ctx, hostedFixtureScope(lpbsbatch.TranscriptionFeature), hostedFixtureTranscription())
		done <- err
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(time.Second):
		t.Fatal("request did not reach the receipt service")
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("receipt service did not observe request cancellation")
	}
	if err := <-done; !errors.Is(err, ErrPrivateBatchSpeechPending) {
		t.Fatalf("error=%v", err)
	}
}
