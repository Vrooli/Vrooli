package workflow

import (
	"testing"

	"github.com/stretchr/testify/require"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/proto"
)

func TestEphemeralAdmissionIsSeparateFromRecoveryAndLiveInputs(t *testing.T) {
	values := map[string]*common.JsonValue{"note": {Kind: &common.JsonValue_StringValue{StringValue: "private-form-content"}}}
	params := &basexecution.ExecutionParameters{InitialStore: values, InitialParams: values, ArtifactConfig: &basexecution.ArtifactCollectionConfig{Profile: proto.String("custom")}}
	require.Same(t, params, admissionParameters(params, nil))
	require.Same(t, params, admissionParameters(params, &ExecuteOptions{}))
	saved := admissionParameters(params, &ExecuteOptions{EphemeralInputs: true})
	require.Nil(t, saved.InitialStore)
	require.Nil(t, saved.InitialParams)
	require.Equal(t, "custom", saved.ArtifactConfig.GetProfile())
	require.NotContains(t, saved.String(), "private-form-content")
	require.Equal(t, "private-form-content", params.InitialStore["note"].GetStringValue())
}
