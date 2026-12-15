package prose

import (
	"github.com/stretchr/testify/require"
	"os"
	"testing"
)

func TestCadenceDraftFields(t *testing.T) {
	service, _ := newTestService(t)
	studio := NewStudio(service)
	service.gateway = longPostGateway{`{"completeDraft":"Only one."}`}
	text, err := studio.infer(t.Context(), &Run{}, "draft", "write.cadence", "Write", "Brief", 1)
	require.NoError(t, err)
	require.Equal(t, []string{"Only one."}, text)
	service.gateway = longPostGateway{`{"completeDraft":"First.","alternativeDraft":"Other."}`}
	text, err = studio.infer(t.Context(), &Run{}, "draft", "write.cadence", "Write", "Brief", 2)
	require.NoError(t, err)
	require.Equal(t, []string{"First.", "Other."}, text)
	service.gateway = longPostGateway{`{"completeDraft":","}`}
	_, err = studio.infer(t.Context(), &Run{}, "draft", "write.cadence", "Write", "Brief", 1)
	require.ErrorContains(t, err, "no usable prose")
}

func TestCadenceLocal(t *testing.T) {
	if os.Getenv("PROSE_CADENCE_LIVE") != "1" {
		t.Skip("optional local noncommercial writing test")
	}
	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	studio := NewStudio(service)
	for _, count := range []int{1, 2} {
		r := Run{Request: Brief{Message: "Write a personal thank-you note to Jo for watering my basil. Offer to bring pesto on Saturday.", Model: "write.cadence", LocalOnly: true, Count: count}, Situation: &Situation{Instructions: "Give the finished personal note only. Preserve the facts."}}
		require.NoError(t, studio.compose(t.Context(), &r))
		require.Len(t, r.Drafts, count)
		t.Log(r.Model, r.Drafts)
		for _, text := range r.Drafts {
			require.Greater(t, len(text), 40)
		}
	}
}
