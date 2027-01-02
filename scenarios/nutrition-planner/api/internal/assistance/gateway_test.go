package assistance

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	inference "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type runFunc func(context.Context, *connect.Request[inference.RunRequest]) (*connect.Response[inference.RunResponse], error)

func (r runFunc) Run(ctx context.Context, req *connect.Request[inference.RunRequest]) (*connect.Response[inference.RunResponse], error) {
	return r(ctx, req)
}

func TestGatewayExtractorRequiresLocalSourcedProposal(t *testing.T) {
	const source = "Lentil soup\n- 200 g red lentils\n- 1 L water\n-5 g salt"
	for _, test := range []struct {
		name, response string
		valid          bool
	}{
		{"sourced", `{"name":"Lentil soup","ingredients":["200 g red lentils","1 L water"],"questions":["How many servings?"]}`, true},
		{"invented quantity", `{"name":"Lentil soup","ingredients":["300 g red lentils"],"questions":[]}`, false},
		{"removed sign", `{"name":"Lentil soup","ingredients":["5 g salt"],"questions":[]}`, false},
		{"invented title", `{"name":"Italian lentil soup","ingredients":[],"questions":[]}`, false},
		{"untrusted field", `{"name":"Lentil soup","ingredients":[],"questions":[],"protein":45}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			gateway := GatewayExtractor{Client: runFunc(func(_ context.Context, req *connect.Request[inference.RunRequest]) (*connect.Response[inference.RunResponse], error) {
				require.Equal(t, source, req.Msg.GetSource())
				require.Equal(t, shared.Profile_PROFILE_LOCAL_ONLY, req.Msg.GetProfile())
				require.Equal(t, shared.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, req.Msg.GetPrivacyClass())
				require.Equal(t, "extract.structured", req.Msg.GetRole())
				require.EqualValues(t, 1, req.Msg.GetMaxProviderCalls())
				require.False(t, req.Msg.GetAllowSemanticEscalation())
				return connect.NewResponse(&inference.RunResponse{Validated: true, ValueJson: test.response}), nil
			})}
			proposal, err := gateway.Extract(t.Context(), source)
			if test.valid {
				require.NoError(t, err)
				require.Equal(t, []string{"200 g red lentils", "1 L water"}, proposal.Ingredients)
			} else {
				require.ErrorIs(t, err, ErrInvalidProposal)
				require.Empty(t, proposal.Ingredients)
			}
		})
	}
}
