package driver_test

import (
	"bytes"
	"crypto/sha256"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/drivertest"
	"google.golang.org/protobuf/proto"
)

// Count and fingerprint the original receipt. A second click would change
// both the counter on the page and the image bytes.
type observedReceipts struct {
	http.Transport
	digest         [32]byte
	size           int
	contentType    string
	containsMarker bool
}

func (o *observedReceipts) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := o.Transport.RoundTrip(req)
	if err != nil || res.StatusCode != http.StatusOK || !strings.HasSuffix(req.URL.Path, "/run") {
		return res, err
	}
	wire, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		return nil, err
	}
	o.digest, o.size = sha256.Sum256(wire), len(wire)
	o.containsMarker = bytes.Contains(wire, []byte("sentinel-on-wire"))
	o.contentType = res.Header.Get("Content-Type")
	res.Body = io.NopCloser(bytes.NewReader(wire))
	return res, nil
}

func TestStepOutcomeAgainstIsolatedDriver(t *testing.T) {
	observed := &observedReceipts{}
	t.Cleanup(observed.CloseIdleConnections)
	client := drivertest.Isolated(t, driver.WithHTTPClient(&http.Client{Transport: observed, Timeout: time.Minute}))
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><title>Step receipt</title>
<button id="target" style="position:absolute;top:210.5px;left:120.25px;width:166px;height:45px" onclick="this.textContent=Number(this.textContent)+1; console.warn(location.search.slice(1)); console.warn('X-Vrooli-Test-Lease-ID', secret)">0</button>
<canvas id="noise" width="900" height="540" style="position:absolute;left:320px;top:10px"></canvas>
<!-- sentinel-on-wire -->
<input type="hidden" value="sentinel-on-wire">
<section data-private><span id="sentinel-on-wire">sentinel-on-wire</span></section>
<div style="display:none">sentinel-on-wire</div>
<div hidden>sentinel-on-wire</div>
<div aria-hidden="true">sentinel-on-wire</div>
<textarea style="display:none">sentinel-on-wire</textarea>
<template>sentinel-on-wire</template>
<div data-testid="public" data-other="sentinel-on-wire"><a href="/?code=sentinel-on-wire">Receipt &amp; details</a></div>
<script>
const secret = "sentinel-on-wire";
const ctx = document.getElementById("noise").getContext("2d");
const img = ctx.createImageData(900,540);
let seed = 1;
for(let i=0;i<img.data.length;i++) {
  seed = (Math.imul(seed,1664525)+1013904223)>>>0;
  img.data[i] = i%4===3 ? 255 : seed>>>24;
}
ctx.putImageData(img,0,0);
</script>`)
	}))
	defer fixture.Close()
	ctx := t.Context()
	execID := uuid.New()
	session, err := client.CreateSession(ctx, &driver.CreateSessionRequest{
		ExecutionID: execID.String(), WorkflowID: uuid.NewString(),
		Options: driver.SessionOptions{ReuseMode: "fresh", FrameScale: "css", Viewport: driver.Viewport{Width: 1280, Height: 720}},
	})
	require.NoError(t, err)
	defer func() {
		_, err := client.CloseSessionWithLease(ctx, session.SessionID, execID.String(), session.LeaseID)
		require.NoError(t, err)
	}()
	run := func(sequence uint64, id string, action *actions.ActionDefinition) contracts.StepOutcome {
		t.Helper()
		started := time.Now()
		instruction := contracts.CompiledInstruction{
			Index: int(sequence), NodeID: id, Attempt: 1, InvocationID: "case-" + id, Action: action,
		}
		if action.GetClick() != nil {
			instruction.Metadata = map[string]string{"observe_contact": "true"}
		}
		if sequence > 4 {
			instruction.Telemetry = &execution.StepTelemetryDirective{Screenshot: execution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_NEVER}
		}
		result, err := client.RunInstruction(ctx, session.SessionID, execID.String(), session.LeaseID, sequence, instruction)
		require.False(t, observed.containsMarker, "credential appeared on receipt")
		require.NoError(t, err)
		t.Logf("%s bytes=%d elapsed=%v type=%s success=%t geometry=%t matches=%d assertion=%t", id, observed.size, time.Since(started), observed.contentType, result.Success, result.ElementBoundingBox != nil, result.SelectorMatchCount, result.Assertion != nil)
		return result
	}
	nav := run(1, "open", &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_NAVIGATE, Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{Url: fixture.URL + "/?token=sentinel-on-wire"}}})
	require.True(t, nav.Success, "%+v", nav.Failure)
	clickOn := func(selector string) *actions.ActionDefinition {
		return &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK, Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: selector}}}
	}
	press := clickOn("#target")
	click := run(2, "click", press)
	require.True(t, click.Success, "%+v", click.Failure)
	digest := observed.digest
	replay := run(2, "click", press)
	require.True(t, replay.Success)
	require.Equal(t, digest, observed.digest, "retry must return the same bytes")
	require.True(t, proto.Equal(click.ClickPosition, replay.ClickPosition), "retry changed trusted contact")
	require.NotNil(t, click.ElementSnapshot)
	require.Equal(t, "button", click.ElementSnapshot.TagName)
	require.GreaterOrEqual(t, len(click.ConsoleLogs), 2)
	require.Equal(t, "[REDACTED]", click.ConsoleLogs[0].Text)
	require.Equal(t, "[REDACTED]", click.ConsoleLogs[1].Text)
	require.NotZero(t, click.ConsoleLogs[0].Timestamp)
	require.NotNil(t, click.FocusedElement)
	require.NotNil(t, click.DOMSnapshot)
	require.NotZero(t, click.DOMSnapshot.CollectedAt)
	for _, public := range []string{`<title>Step receipt</title>`, `<button id="target">1</button>`, `data-testid="public"`, "Receipt &amp; details"} {
		require.True(t, strings.Contains(click.DOMSnapshot.HTML, public), "missing structural marker %q", public)
	}
	for _, private := range []string{"<script", "onclick=", "style=", "href=", "data-other=", "value="} {
		require.False(t, strings.Contains(click.DOMSnapshot.HTML, private), "unexpected markup %q", private)
	}
	expect := func(value string) *actions.ActionDefinition {
		return &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_ASSERT, Params: &actions.ActionDefinition_Assert{Assert: &actions.AssertParams{
			Selector: "#target", Mode: base.AssertionMode_ASSERTION_MODE_TEXT_EQUALS, Expected: &common.JsonValue{Kind: &common.JsonValue_StringValue{StringValue: value}},
		}}}
	}
	count := run(3, "counter", expect("1"))
	require.True(t, count.Success, "%+v", count.Failure)
	mismatch := run(4, "mismatch", expect("2"))
	require.False(t, mismatch.Success)
	require.NotNil(t, click.Screenshot)
	t.Logf("image bytes=%d", len(click.Screenshot.Data))
	require.Greater(t, len(click.Screenshot.Data), 1<<20)
	require.NotZero(t, click.Screenshot.CaptureTime)
	image, err := png.DecodeConfig(bytes.NewReader(click.Screenshot.Data))
	require.NoError(t, err)
	require.Equal(t, image.Width, click.Screenshot.Width)
	require.Equal(t, image.Height, click.Screenshot.Height)
	require.NotNil(t, click.ElementBoundingBox)
	require.Equal(t, 120.25, click.ElementBoundingBox.X)
	require.Equal(t, 210.5, click.ElementBoundingBox.Y)
	require.Equal(t, 166.0, click.ElementBoundingBox.Width)
	require.Equal(t, 45.0, click.ElementBoundingBox.Height)
	require.Equal(t, 1, click.SelectorMatchCount)
	require.Equal(t, "#target", click.UsedSelector)
	require.Equal(t, execID, click.ExecutionID)
	require.Equal(t, "application/protobuf", observed.contentType)
	require.NotNil(t, mismatch.Screenshot)
	require.Less(t, observed.size, len(mismatch.Screenshot.Data)+64*1024, "screenshot bytes should appear once")
	require.NotNil(t, count.Assertion)
	require.Equal(t, "1", count.Assertion.Actual)
	require.NotNil(t, mismatch.Assertion)
	require.Equal(t, "1", mismatch.Assertion.Actual)
	require.Equal(t, "2", mismatch.Assertion.Expected)

	require.NotNil(t, mismatch.Failure)
	require.Equal(t, "ASSERTION_FAILED", mismatch.Failure.Code)
	require.Equal(t, contracts.FailureKindEngine, mismatch.Failure.Kind)
	require.False(t, mismatch.Failure.Retryable)
	require.NotNil(t, mismatch.Failure.OccurredAt)
	require.Nil(t, mismatch.ClickPosition)
	expression := "document.querySelector('#target').textContent === '2'"
	predicate := run(5, "condition", &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CONDITIONAL, Params: &actions.ActionDefinition_Conditional{Conditional: &actions.ConditionalParams{
		ConditionType: actions.ConditionalType_CONDITIONAL_TYPE_EXPRESSION, Expression: &expression,
	}}})
	require.True(t, predicate.Success)
	require.Nil(t, predicate.Screenshot)
	require.NotNil(t, predicate.Condition)
	require.False(t, predicate.Condition.Outcome)
	require.Equal(t, false, predicate.Condition.Actual)
	require.Equal(t, true, predicate.Condition.Expected)
	data := run(6, "value", &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_EVALUATE, Params: &actions.ActionDefinition_Evaluate{Evaluate: &actions.EvaluateParams{
		Expression: "({ boolValue: false, list: [null, true, 7, 2.125, 'value'], privateIntact: document.querySelector('textarea').value === secret && document.querySelector('[data-private]').textContent === secret })",
	}}})
	require.True(t, data.Success)
	require.Nil(t, data.Screenshot)
	require.Equal(t, map[string]any{"boolValue": false, "privateIntact": true, "list": []any{nil, true, int64(7), 2.125, "value"}}, data.ExtractedData["result"])

	// Contact is optional under load. If its short arm deadline elapsed,
	// sample the inert canvas independently. Never repeat the counter effect
	// and never accept an estimated centre in place of a measured point.
	at := click.ClickPosition
	wantX, wantY := 203.25, 233.0
	if at == nil {
		wantX, wantY = 770, 280
		for i, name := range []string{"canvas-a", "canvas-b"} {
			sample := run(uint64(i+7), name, clickOn("#noise"))
			require.True(t, sample.Success)
			at = sample.ClickPosition
			if at != nil {
				break
			}
		}
	}
	require.NotNil(t, at, "at least one trusted contact must reach the client")
	t.Logf("contact=(%.2f, %.2f)", at.X, at.Y)
	require.InDelta(t, wantX, at.X, 1)
	require.InDelta(t, wantY, at.Y, 1)
}
