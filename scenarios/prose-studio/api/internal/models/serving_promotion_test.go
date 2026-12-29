package models

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPrivatePromotionHasNoHiddenGlobalPolicySideEffects(t *testing.T) {
	f := newVoiceFixture(t)
	owner := &pilot{}
	startPilot(t, owner)
	policyPath := filepath.Join(f.root, "model-policy.json")
	original := `{"roles":{"write.human":{"model":"garden-1"}},"models":{}}`
	require.NoError(t, os.WriteFile(policyPath, []byte(original), 0600))
	t.Setenv("PROSE_STUDIO_SERVING_POLICY", policyPath)
	t.Setenv("PROSE_STUDIO_SERVING_TARGET", "ai-gateway")
	t.Setenv("PROSE_STUDIO_SERVING_RESOURCE_POLICY", policyPath)
	var calls []string
	s := trainingStore{f.db, recordingRunner(t, f, &calls, nil)}
	v, e := s.promote(t.Context(), f.job, f.result, f.original, f.manifest, "gate")
	require.NoError(t, e)
	require.Equal(t, f.job.ID, v.Job)
	for _, call := range calls {
		require.False(t, strings.HasPrefix(call, "variants serve-") || strings.HasPrefix(call, "variants rollback"), "unexpected global serving call %q", call)
	}
	after, err := os.ReadFile(policyPath)
	require.NoError(t, err)
	require.Equal(t, original, string(after))
	require.Contains(t, calls, "adapters check")
	require.Contains(t, calls, "adapters materialize")
	require.Contains(t, calls, "variants promote")
}

func TestPromotionConsentRequiresExactReviewedPhrase(t *testing.T) {
	for _, test := range []struct {
		name     string
		eligible bool
		confirms string
		status   int
		ok       bool
	}{
		{name: "missing", eligible: true, status: http.StatusConflict},
		{name: "wrong phrase", eligible: true, confirms: "authorize private use", status: http.StatusConflict},
		{name: "extra whitespace", eligible: true, confirms: " I reviewed this voice and authorize private use ", status: http.StatusConflict},
		{name: "ineligible", eligible: false, confirms: "I reviewed this voice and authorize private use", status: http.StatusConflict},
		{name: "exact", eligible: true, confirms: "I reviewed this voice and authorize private use", status: http.StatusOK, ok: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := `{}`
			if test.confirms != "" {
				body = encode(object{"confirmation": test.confirms})
			}
			w := httptest.NewRecorder()
			review := reviewBatch{eligible: test.eligible}
			ok := review.confirm(w, httptest.NewRequest("POST", "/", strings.NewReader(body)), "denied")
			require.Equal(t, test.ok, ok)
			require.Equal(t, test.status, w.Code, w.Body.String())
		})
	}
}
