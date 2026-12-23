package browsertargets

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

type positionedBrowser struct {
	*delayedScreenshotBrowser
	observed []map[string]string
}

func (b *positionedBrowser) Run(_ context.Context, in contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	b.observed = append(b.observed, in.Metadata)
	if in.Metadata["observe_contact"] == "true" {
		return contracts.StepOutcome{Success: true, ClickPosition: &contracts.Point{X: 21, Y: 8}}, nil
	}
	return contracts.StepOutcome{Success: true}, nil
}

func activityClient(t *testing.T, svc *Service, policy AgentPolicy) func(string, int) *bufio.Reader {
	t.Helper()
	server := httptest.NewServer(PrivateHandler(svc, nil))
	t.Cleanup(server.Close)
	client := server.Client()
	client.Timeout = 3 * time.Second
	return func(owner string, expected int) *bufio.Reader {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/browser/targets/"+policy.TargetID.String()+"/activity", nil)
		require.NoError(t, err)
		req.Header.Set(OwnerHeader, owner)
		resp, err := client.Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { resp.Body.Close() })
		require.Equal(t, expected, resp.StatusCode)
		if expected != http.StatusOK {
			return nil
		}
		require.Equal(t, "application/x-ndjson", resp.Header.Get("Content-Type"))
		require.Contains(t, resp.Header.Get("Cache-Control"), "no-store")
		r := bufio.NewReader(resp.Body)
		line, err := r.ReadString('\n')
		require.NoError(t, err)
		require.Equal(t, "\n", line)
		return r
	}
}

func TestActivityObservesOnlyCurrentAgentTurn(t *testing.T) {
	svc, policy, turn := sharedBrowser(t)
	ctx := t.Context()
	state := svc.lookup(ownerA, policy.TargetID)
	driver := &positionedBrowser{delayedScreenshotBrowser: state.browser.(*delayedScreenshotBrowser)}
	state.browser = driver
	epoch, err := svc.AttachAgent(ctx, policy, nil)
	require.NoError(t, err)
	require.Equal(t, turn.ControlID, epoch)
	open := activityClient(t, svc, policy)
	open(ownerB, http.StatusConflict)
	click := contracts.CompiledInstruction{Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK, Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: "button.private"}}}}
	click.Metadata = map[string]string{"observe_contact": "true", "private": "forged"}
	_, err = svc.RunAgent(ctx, policy, epoch, click)
	require.NoError(t, err)
	r := open(ownerA, http.StatusOK)
	input := contracts.CompiledInstruction{Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_INPUT, Params: &actions.ActionDefinition_Input{Input: &actions.InputParams{Selector: "#account", Value: "private"}}}}
	_, err = svc.RunAgent(ctx, policy, epoch, input)
	require.NoError(t, err)
	result, err := svc.RunAgent(ctx, policy, epoch, click)
	require.NoError(t, err)
	require.Equal(t, []map[string]string{nil, nil, {"observe_contact": "true"}}, driver.observed)
	require.Nil(t, result.ClickPosition, "caller does not get telemetry data")
	for _, want := range []string{`{"kind":"typing"}`, `{"kind":"click","at":{"x":21,"y":8}}`} {
		line, err := r.ReadString('\n')
		require.NoError(t, err)
		require.JSONEq(t, want, line)
	}
	_, err = svc.TakeControl(ctx, ownerA, policy.TargetID, epoch)
	require.NoError(t, err)
	_, err = svc.RunAgent(ctx, policy, epoch, click)
	require.Error(t, err)
	_, err = r.ReadByte()
	require.ErrorIs(t, err, io.EOF)
	open(ownerA, http.StatusConflict)
}

func TestActivityEndsAtExpiryWithNoAgentTraffic(t *testing.T) {
	svc, policy, _ := sharedBrowser(t)
	open := activityClient(t, svc, policy)
	svc.lookup(ownerA, policy.TargetID).claim.expires = svc.now().Add(150 * time.Millisecond)
	r := open(ownerA, http.StatusOK)
	_, err := r.ReadByte()
	require.ErrorIs(t, err, io.EOF)
}
