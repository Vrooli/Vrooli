package safety

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"image-tools/internal/safety"
)

func TestSendCheckIncludesTheOnePendingOwnerQuestion(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	_, err := f.generate(t, ctx, "logo", "ask")
	require.NoError(t, err)
	raw := `{"ref":"out/logo.png","sell":true}`
	for _, path := range []string{"send/check", "send"} {
		response := f.request(ctx, "POST", path, raw)
		var answer safety.SendDecision
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
		require.Equal(t, "ask", answer.Verdict)
		require.Equal(t, []string{"terms"}, answer.Confirmations)
	}
	sent := f.request(ctx, "POST", "send", `{"ref":"out/logo.png","sell":true,"ok":["terms"]}`)
	require.Equal(t, 200, sent.Code)
	require.NotEmpty(t, sent.Header().Get("X-Decision-ID"))
}
