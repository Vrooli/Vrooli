package prose

import (
	"github.com/stretchr/testify/require"
	"os"
	"testing"
)

func TestAudienceLive(t *testing.T) {
	if os.Getenv("PROSE_AUDIENCE_LIVE") != "1" {
		t.Skip("optional local writing smoke")
	}
	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	studio := NewStudio(service)
	for _, v := range []struct{ id, msg string }{
		{"social-post", "Write one long X post, around 100 words. Open with the puzzle of a passing health check that tested the login page. Explain the redirect and include all three checks for developers: final URL, content type and expected JSON field. No invented circumstances."},
		{"ai-ugc", "12 second vertical packing demo with synthetic host. A rolled towel fits beside the shoes in the same bag. Use only that evidence."},
		{"hooks", "Give two openings for a clip where a JSON health probe accidentally returns a sign-in page. Show the correction by checking the content type."},
		{"launch-video", "15 second film for developers. Available real clips show a green 200, HTML login form and corrected JSON probe with missing field flagged. End on Check the body."},
		{"directory-page", "Write a comparison for beginners without clubs. Fictional test records verified Dec 1 2026. Elm Range rents clubs for $4. Ash Range requires your own clubs. Keep under 100 words."},
	} {
		t.Run(v.id, func(t *testing.T) {
			r, err := studio.Submit(t.Context(), Brief{Message: v.msg, Situation: v.id, Count: 1, LocalOnly: true}, false)
			require.NoError(t, err)
			require.NoError(t, studio.compose(t.Context(), &r))
			t.Log(r.Drafts[0])
			require.Greater(t, len(r.Drafts[0]), 130)
			if v.id == "social-post" {
				require.Greater(t, len(r.Drafts[0]), 280)
			}
		})
	}
}
