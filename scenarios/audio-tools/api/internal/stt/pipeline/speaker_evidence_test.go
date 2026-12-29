package pipeline

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestSpeakerEvidenceBoundToRequest(t *testing.T) {
	const threshold = .40000049
	for _, tc := range []struct {
		name, id     string
		score        float64
		remote, want bool
	}{
		{"below rounded cutoff", "reader", .4000001, true, false},
		{"different profile", "other", .82, true, false},
		{"anonymous", "", .82, true, false},
		{"out of range", "reader", 1.5, true, false},
		{"remote rejection", "reader", .85, false, false},
		{"exact threshold", "reader", threshold, true, true},
	} {
		for _, mode := range []string{"single", "batch", "legacy"} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if mode == "legacy" && r.URL.Path == "/v1/verify-batch" {
						http.NotFound(w, r)
						return
					}
					if err := r.ParseMultipartForm(1 << 20); err != nil {
						t.Error(err)
						return
					}
					got, err := strconv.ParseFloat(r.FormValue("threshold"), 64)
					if err != nil || got != threshold {
						t.Errorf("sent threshold %.10f, want %.10f", got, threshold)
					}
					v := SpeakerVerifyResult{NClips: 1, ProfileID: tc.id, Matched: tc.remote, Score: tc.score, Threshold: .35, Sufficient: true, VoicedSeconds: 2}
					other := SpeakerVerifyResult{NClips: 1, ProfileID: "second", Score: .2, Sufficient: true, VoicedSeconds: 2}
					if r.URL.Path == "/v1/verify-batch" {
						json.NewEncoder(w).Encode(map[string]any{"results": []SpeakerVerifyResult{v, other}})
						return
					}
					if r.FormValue("profile_id") == "second" {
						v = other
					}
					json.NewEncoder(w).Encode(v)
				}))
				defer srv.Close()
				cfg := SpeakerConfig{Enabled: true, Mode: "filter", ProfileIDs: []string{"reader"}, Threshold: threshold}
				if mode != "single" {
					cfg.ProfileIDs = append(cfg.ProfileIDs, "second")
				}
				d := EvaluateSpeaker(t.Context(), cfg, &SpeakerClient{BaseURL: srv.URL, Doer: srv.Client()}, []byte{0, 1})
				if d.Allowed != tc.want || d.Matched != tc.want || d.Threshold != threshold || (tc.want && d.ProfileID != "reader") {
					t.Errorf("unexpected verification %+v", d)
				}
			})
		}
	}
}

func TestSpeakerExplicitScoreAtZeroThreshold(t *testing.T) {
	for _, field := range []string{"", `,"score":null`, `,"score":0`} {
		t.Run(field, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"profile_id":"reader","matched":true,"sufficient":true` + field + `}`))
			}))
			defer srv.Close()
			c := &SpeakerClient{BaseURL: srv.URL, Doer: srv.Client()}
			v, err := c.Verify(t.Context(), []byte{1}, "reader", 0)
			if field == `,"score":0` {
				if err != nil || !v.Matched {
					t.Fatalf("explicit zero rejected: %+v %v", v, err)
				}
			} else if err == nil || v.Matched {
				t.Fatalf("accepted absent score: %+v", v)
			}
		})
	}
}

func TestNoEnrollmentCannotConfirmSpeaker(t *testing.T) {
	for _, count := range []int{0, 1} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(SpeakerVerifyResult{ProfileID: "reader", Matched: true, Sufficient: true, NClips: count})
			}))
			defer srv.Close()
			c := &SpeakerClient{BaseURL: srv.URL, Doer: srv.Client()}
			v, err := c.Verify(t.Context(), []byte{1}, "reader", 0)
			if v.Matched != (count > 0) || (count > 0 && err != nil) {
				t.Fatalf("n_clips=%d: got %+v, %v", count, v, err)
			}
		})
	}
}

func TestConflictingBatchAudioCannotConfirmSpeaker(t *testing.T) {
	for _, tc := range []struct {
		name   string
		modify func(*SpeakerVerifyResult)
	}{
		{"sufficiency", func(v *SpeakerVerifyResult) { v.Sufficient = false }},
		{"voiced", func(v *SpeakerVerifyResult) { v.VoicedSeconds = 1.1 }},
		{"duration", func(v *SpeakerVerifyResult) { v.AudioSeconds = 2.5 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := SpeakerVerifyResult{ProfileID: "one", Score: .8, Matched: true, Sufficient: true, VoicedSeconds: 1.5, AudioSeconds: 2, NClips: 2}
			b := a
			b.ProfileID, b.Score, b.Matched = "two", .1, false
			tc.modify(&b)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/verify-batch" {
					t.Error("invalid proof was retried")
					http.Error(w, "unexpected route", 500)
					return
				}
				results := []*SpeakerVerifyResult{&a, nil, &b}
				if r.FormValue("profile_ids") == `["two","missing","one"]` {
					results[0], results[2] = results[2], results[0]
				}
				json.NewEncoder(w).Encode(map[string]any{"results": results})
			}))
			defer srv.Close()
			client := &SpeakerClient{BaseURL: srv.URL, Doer: srv.Client()}
			for _, order := range [][]string{{"one", "missing", "two"}, {"two", "missing", "one"}} {
				for _, fallback := range []bool{false, true} {
					cfg := SpeakerConfig{Enabled: true, Mode: "filter", ProfileIDs: order, Threshold: .4, FallbackWithoutVerification: fallback}
					d := EvaluateSpeaker(t.Context(), cfg, client, []byte{1, 2})
					if d.Matched || d.Applied || d.Allowed != fallback || d.ErrorMessage == "" {
						t.Fatalf("inconsistent batch: %+v", d)
					}
				}
			}
		})
	}
}
