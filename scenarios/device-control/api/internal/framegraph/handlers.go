package framegraph

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
)

// HandlerOptions supplies the frame source and optional overrides for the
// shared pixel-only handlers. Callers own how frames are captured and how the
// typed action maps are executed.
type HandlerOptions struct {
	ObserveFrame func(ctx context.Context) (agentgraph.Result, error)
	OCR          func(ctx context.Context, cfg OCRConfig, img image.Image) (map[string]any, error)
	Now          func() time.Time
}

// Handlers returns the shared pixel-only handler set.
func Handlers(opts HandlerOptions) map[string]agentgraph.Handler {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.OCR == nil {
		opts.OCR = OCRImage
	}
	handlers := map[string]agentgraph.Handler{
		ObserverFrame: func(ctx context.Context, _ agentgraph.Call) (agentgraph.Result, error) {
			if opts.ObserveFrame == nil {
				return agentgraph.Result{}, fmt.Errorf("observer.frame is not configured for this graph runtime")
			}
			return opts.ObserveFrame(ctx)
		},
		ObserverOCR: func(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg OCRConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			img, err := ImageFromValue(call.Inputs[call.Node.Inputs[0]])
			if err != nil {
				return agentgraph.Result{}, err
			}
			value, err := opts.OCR(ctx, cfg, img)
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{Value: value}, nil
		},
		DetectorColor: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg ColorDetectorConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			img, err := ImageFromValue(call.Inputs[call.Node.Inputs[0]])
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{Value: ColorDetect(cfg, img)}, nil
		},
		DetectorBlob: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg BlobDetectorConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			img, err := ImageFromValue(call.Inputs[call.Node.Inputs[0]])
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{Value: DetectBlobs(cfg, img)}, nil
		},
		DetectorGap: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg GapDetectorConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			img, err := ImageFromValue(call.Inputs[call.Node.Inputs[0]])
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{Value: DetectGap(cfg, img)}, nil
		},
		TrackerLinear: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg TrackerConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			detector, ok := call.Inputs[call.Node.Inputs[0]].(map[string]any)
			if !ok || detector == nil {
				return agentgraph.Result{}, fmt.Errorf("tracker.linear requires a detector result input")
			}
			return agentgraph.Result{Value: TrackerUpdate(call.State, cfg, detector, opts.Now().UnixNano())}, nil
		},
		PolicyReactive: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg ReactivePolicyConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			detector, ok := call.Inputs[call.Node.Inputs[0]].(map[string]any)
			if !ok || detector == nil {
				return agentgraph.Result{}, fmt.Errorf("policy.reactive requires a detector result input")
			}
			return ReactiveDecision(call, cfg, detector), nil
		},
		PolicyTracker: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg TrackerPolicyConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			tracker, ok := call.Inputs[call.Node.Inputs[0]].(map[string]any)
			if !ok || tracker == nil {
				return agentgraph.Result{}, fmt.Errorf("policy.tracker requires a tracker.linear result input")
			}
			return TrackerDecision(call, cfg, tracker), nil
		},
		PolicyControl: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg ControlPolicyConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			target, ok := call.Inputs[call.Node.Inputs[0]].(map[string]any)
			if !ok || target == nil {
				return agentgraph.Result{}, fmt.Errorf("policy.control target input must be a tracker.linear result")
			}
			actuator, ok := call.Inputs[call.Node.Inputs[1]].(map[string]any)
			if !ok || actuator == nil {
				return agentgraph.Result{}, fmt.Errorf("policy.control actuator input must be a tracker.linear result")
			}
			if len(call.Node.Inputs) > 2 {
				preview, ok := call.Inputs[call.Node.Inputs[2]].(map[string]any)
				if !ok || preview == nil {
					return agentgraph.Result{}, fmt.Errorf("policy.control preview input must be a tracker.linear result")
				}
				return ControlDecision(call, cfg, target, actuator, preview), nil
			}
			return ControlDecision(call, cfg, target, actuator), nil
		},
		PolicyText: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg TextPolicyConfig
			if err := DecodeNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			observation, ok := call.Inputs[call.Node.Inputs[0]].(map[string]any)
			if !ok || observation == nil {
				return agentgraph.Result{}, fmt.Errorf("policy.text requires an observer.ocr result input")
			}
			return TextDecision(cfg, observation)
		},
	}
	return handlers
}
