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
					v := SpeakerVerifyResult{ProfileID: tc.id, Matched: tc.remote, Score: tc.score, Threshold: .35, Sufficient: true, VoicedSeconds: 2}
					other := SpeakerVerifyResult{ProfileID: "second", Score: .2, Sufficient: true, VoicedSeconds: 2}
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
