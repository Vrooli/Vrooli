package capture

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/uiselectors"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	workflowv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

func TestCaptureInteractionBindsScenarioProjectAndRetainsMetadata(t *testing.T) {
	root, err := interactionProjectRoot("device-control")
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(root, "flows", "perf-devices-scroll.json"))
	require.NoError(t, err)
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec, Resolver: &fakeResolver{UIURL: "http://127.0.0.1:22345"}})
	_, err = client.Capture(t.Context(), connect.NewRequest(&capturev1.CaptureRequest{
		Url: "scenario=device-control", Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE},
		InteractionFlowJson: string(raw),
	}))
	require.NoError(t, err)
	require.Equal(t, 1, exec.Calls)
	require.Equal(t, root, exec.LastReq.GetParameters().GetProjectRoot())
	require.Equal(t, "http://127.0.0.1:22345/", exec.LastReq.GetParameters().GetStartUrl())
	flow := exec.LastReq.GetFlowDefinition()
	require.Equal(t, "perf-devices-scroll", flow.GetMetadata().GetName())
	require.Equal(t, "performance", flow.GetMetadata().GetLabels()["intent"])
	require.Equal(t, workflowv1.ExecutionMode_EXECUTION_MODE_OBSERVER, flow.GetMetadata().GetExecutionMode())
	require.Len(t, flow.GetNodes(), 4)
	manifest, _, err := uiselectors.Load(root)
	require.NoError(t, err)
	selector := flow.GetNodes()[2].GetAction().GetWait().GetSelector()
	require.Equal(t, "@selector/pages.inventory", selector)
	require.Equal(t, `[data-testid="device-inventory"]`, uiselectors.ResolveReference(selector, manifest))
}

func TestCaptureInteractionRejectsUnreviewedEffectsBeforeComposition(t *testing.T) {
	for name, raw := range map[string]string{
		"script":   `{"nodes":[{"id":"script","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}}]}`,
		"mutating": `{"metadata":{"execution_mode":"mutating"},"flow_definition":{"nodes":[{"id":"scroll","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":10}}}]}}`,
		"click":    `{"metadata":{"execution_mode":"observer"},"nodes":[{"id":"click","action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#write"}}}]}`,
		"other":    `{"nodes":[{"id":"navigate","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"scenario":"other"}}}]}`,
		"approval": `{"metadata":{"labels":{"requires_confirmation":"true"}},"nodes":[{"id":"scroll","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":10}}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			exec := &fakeExecutor{}
			client, _ := newTestServer(t, Deps{Executor: exec})
			_, err := client.Capture(t.Context(), connect.NewRequest(&capturev1.CaptureRequest{
				Url: "scenario=device-control", Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE},
				InteractionFlowJson: raw,
			}))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			require.ErrorContains(t, err, "interaction_flow_json")
			require.Zero(t, exec.Calls)
		})
	}
}

type captureInstanceResolver struct {
	seen string
}

func (r *captureInstanceResolver) ResolveScenarioURLDefault(_ context.Context, _ string) (string, error) {
	return "http://127.0.0.1:9999", nil
}
func (r *captureInstanceResolver) ResolveScenarioURL(_ context.Context, slug, port string) (string, error) {
	r.seen = slug
	if port != "UI_PORT" || slug != "device-control@review" {
		return "", nil
	}
	return "http://127.0.0.1:22346", nil
}

func TestCaptureInteractionPinsEveryNavigationToSelectedInstance(t *testing.T) {
	t.Setenv("VROOLI_VARIANT", "review")
	exec := &fakeExecutor{}
	resolver := &captureInstanceResolver{}
	client, _ := newTestServer(t, Deps{Executor: exec, Resolver: resolver})
	request := &capturev1.CaptureRequest{
		Url:                 "scenario=device-control,path=/example",
		Captures:            []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE},
		InteractionFlowJson: `{"nodes":[{"id":"route","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"scenario":"@scenario/self","scenario_path":"/example"}}}]}`,
	}
	_, err := client.Capture(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, "device-control@review", resolver.seen)
	require.Equal(t, "http://127.0.0.1:22346/example", exec.LastReq.GetParameters().GetStartUrl())
	require.Equal(t, "device-control@review", exec.LastReq.GetFlowDefinition().GetNodes()[1].GetAction().GetNavigate().GetScenario())
	t.Setenv("VROOLI_VARIANT", "unavailable")
	_, err = client.Capture(t.Context(), connect.NewRequest(request))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Equal(t, "device-control@unavailable", resolver.seen)
	require.Equal(t, 1, exec.Calls)
}
