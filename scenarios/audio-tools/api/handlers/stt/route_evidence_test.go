package stt

import (
	"context"
	"path/filepath"
	"testing"

	"audio-tools/internal/evidence"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func TestRouteEvidenceMatchesSelectorWithoutFallbackWrites(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "target.db")
	store := openQualifiedStore(t, path)
	rule := evidence.DefaultRule()
	client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t), EvidenceRouter: evidence.NewRouter(store, rule)})
	read := func() *sttv1.GetRouteEvidenceResponse {
		res, err := client.GetRouteEvidence(ctx, connect.NewRequest(&sttv1.GetRouteEvidenceRequest{}))
		require.NoError(t, err)
		return res.Msg
	}
	fallback := read()
	require.True(t, fallback.Fallback)
	require.Empty(t, fallback.EligibleRouteIds)
	events, err := store.ListFallbacks(ctx, evidence.JobDictate)
	require.NoError(t, err)
	require.Empty(t, events)

	newControl(t, dir, "whisper-small", 100).importInto(t, path)
	newControl(t, dir, "whisper-medium", 200).importInto(t, path)
	measured := read()
	owner, err := evidence.ExplainChoice(ctx, store, rule, evidence.ChoiceRequest{Job: evidence.JobDictate, Platform: evidenceHostPlatform(), Condition: "cpu"})
	require.NoError(t, err)
	require.False(t, measured.Fallback)
	require.Equal(t, owner.Choice.RouteID, measured.RouteId)
	require.Equal(t, owner.Choice.RuleSHA256, measured.RuleSha256)
	require.ElementsMatch(t, []string{"whisper-small", "whisper-medium"}, measured.EligibleRouteIds)
}
