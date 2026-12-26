package studio

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browsercapture"
	capture "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture/captureconnect"
)

// Bind evidence to the immutable preview served by this process. Neither an
// inbound Host nor a forwarded URL may select a different target.
func previewURL(id, entry string) (string, error) {
	port, err := strconv.ParseUint(os.Getenv("API_PORT"), 10, 16)
	if err != nil || port == 0 {
		return "", errors.New("local preview port unavailable")
	}
	target := url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port), Path: "/preview/" + id + "/" + entry}
	return target.String(), nil
}

type evidenceClient interface {
	Capture(context.Context, *connect.Request[capture.CaptureRequest]) (*connect.Response[capture.CaptureResponse], error)
}

func deviceControl() evidenceClient {
	owner := browsercapture.Owner(75 * time.Second)
	return captureconnect.NewCaptureServiceClient(owner.HTTP, owner.BaseURL)
}

type captureStatus struct {
	available bool
	reason    string
}

func (c *CaptureService) evidenceStatus() map[string]any {
	out := map[string]any{"role": "Device Control execution and artifact references for this preview"}
	if s := c.lastEvidence.Load(); s != nil {
		out["available"] = s.available
		if s.reason != "" {
			out["reason"] = s.reason
		}
	} else {
		out["reason"] = "Availability is checked during HTML capture."
	}
	return out
}

// The version's embedded measurements are independent. No probe permits
// capture of a different URL, and an unavailable peer recovers on the next run.
func (c *CaptureService) enrichEvidence(ctx context.Context, id, preview string, payload map[string]any) {
	result := map[string]any{}
	state := &captureStatus{available: true}
	for _, v := range []struct {
		key  string
		w, h int32
	}{{"desktop", 1440, 960}, {"mobile", 390, 844}} {
		req := &capture.CaptureRequest{
			Url: preview, Label: id + "-" + v.key,
			Captures: []capture.CaptureType{
				capture.CaptureType_CAPTURE_TYPE_SCREENSHOT,
				capture.CaptureType_CAPTURE_TYPE_CONSOLE_LOGS,
				capture.CaptureType_CAPTURE_TYPE_NETWORK,
				capture.CaptureType_CAPTURE_TYPE_PERFORMANCE,
				capture.CaptureType_CAPTURE_TYPE_ACCESSIBILITY,
			},
			Dimensions: &capture.Dimensions{Width: &v.w, Height: &v.h},
			WaitFor:    &capture.WaitFor{Spec: &capture.WaitFor_Networkidle{Networkidle: true}},
		}
		resp, err := c.evidence.Capture(ctx, connect.NewRequest(req))
		if err != nil || resp == nil || resp.Msg.GetDryRun() || resp.Msg.GetExecutionId() == "" || len(resp.Msg.GetArtifacts()) == 0 {
			state.available = false
			state.reason = "Device Control returned no execution evidence."
			if err != nil {
				state.reason = fmt.Sprintf("Device Control capture unavailable (%s).", connect.CodeOf(err))
			}
			result["reason"] = state.reason
			break
		}
		msg := resp.Msg
		artifacts := make([]map[string]string, 0, len(msg.Artifacts))
		for _, item := range msg.Artifacts {
			kind := strings.TrimPrefix(item.GetType().String(), "CAPTURE_TYPE_")
			artifacts = append(artifacts, map[string]string{"type": strings.ToLower(strings.ReplaceAll(kind, "_", "-")), "reference": item.GetReference()})
		}
		result[v.key] = map[string]any{"executionId": msg.ExecutionId, "durationMs": msg.DurationMs, "artifacts": artifacts}
	}
	c.lastEvidence.Store(state)
	result["available"] = state.available
	adapters, _ := payload["adapters"].(map[string]any)
	if adapters == nil {
		adapters = map[string]any{}
		payload["adapters"] = adapters
	}
	adapters["device_control"] = result
}
