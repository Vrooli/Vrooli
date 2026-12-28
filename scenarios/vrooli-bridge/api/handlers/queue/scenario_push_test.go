package queue

import (
	"crypto/ed25519"
	"testing"

	"vrooli-bridge/internal/channelsign"
	"vrooli-bridge/internal/presence"
	internalScenario "vrooli-bridge/internal/scenario"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	"google.golang.org/protobuf/proto"
)

type identityKey struct{ ed25519.PrivateKey }

func (k identityKey) Sign(data []byte) []byte { return ed25519.Sign(k.PrivateKey, data) }

// The app over there learns which person or app asks, and can check it.
func TestACarriedCallNamesWhoAsks(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	hub := presence.NewHub(schedule.System())
	line := hub.Connect("office")
	defer line.Close()
	push := func(request internalScenario.Request) *channelv1.ScenarioRequest {
		request.Scenario, request.Service, request.Method, request.Body = "demo", "demo.Service", "Change", []byte("wish")
		sent, err := NewChannelScenarioPusher(hub, identityKey{private}).Push(t.Context(), "office", request)
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		frame, err := channelsign.Open(public, <-line.Out())
		require.NoError(t, err)
		return frame.GetScenarioRequest()
	}
	require.Nil(t, push(internalScenario.Request{}).GetCaller(), "nobody is made up")
	for path, kind := range map[string]channelv1.CallerKind{"": channelv1.CallerKind_CALLER_KIND_PERSON, "demo.Service/Change": channelv1.CallerKind_CALLER_KIND_APP} {
		signed := push(internalScenario.Request{Subject: "person", HTTPPath: path, App: kind == channelv1.CallerKind_CALLER_KIND_APP}).GetCaller()
		require.True(t, ed25519.Verify(public, nodestate.CallerProof(signed.GetCaller()), signed.GetSignature()))
		caller := &channelv1.Caller{}
		require.NoError(t, proto.Unmarshal(signed.GetCaller(), caller))
		require.Equal(t, []string{"office", "demo", "/demo.Service/Change", "person"}, []string{caller.GetNodeId(), caller.GetScenario(), caller.GetProcedure(), caller.GetSubject()})
		require.Equal(t, kind, caller.GetKind())
	}
}
