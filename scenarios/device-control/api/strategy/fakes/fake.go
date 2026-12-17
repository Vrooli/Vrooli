package fakes

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Strategy is a deterministic adapter fake used by conformance and flow
// tests. It records the exact calls while returning a valid PNG frame.
type Strategy struct {
	Declaration  strategy.Declaration
	ObserveErr   error
	ActuateErr   error
	LifecycleErr error
	mu           sync.Mutex
	Actuations   []strategy.Actuation
	Lifecycles   []strategy.AppLifecycleRequest
}

func New(id string, status string, capabilities ...string) *Strategy {
	caps := make(map[string]strategy.Capability, len(capabilities))
	for _, name := range capabilities {
		capability := strategy.Capability{Name: name, Status: status}
		if name == strategy.CapInput {
			capability.InputSteps = append(strategy.TouchInputSteps(), "screen")
		}
		caps[name] = capability
	}
	var operations []string
	if _, ok := caps[strategy.CapMedia]; ok {
		operations = []string{"play", "pause", "stop", "next", "previous", "volume"}
	}
	return &Strategy{Declaration: strategy.Declaration{Operations: operations, StrategyID: id, Description: "deterministic test strategy", Status: status, Capabilities: caps, EvidenceClass: "release-grade", MinimumUsefulFPS: 5, Promotable: true}}
}
func (s *Strategy) ID() string                                             { return s.Declaration.StrategyID }
func (s *Strategy) Describe(context.Context) (strategy.Declaration, error) { return s.Declaration, nil }
func (s *Strategy) Observe(context.Context) (strategy.Frame, error) {
	if s.ObserveErr != nil {
		return strategy.Frame{}, s.ObserveErr
	}
	var out bytes.Buffer
	_ = png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	return strategy.Frame{Width: 2, Height: 2, Scale: 1, Timestamp: time.Now().UTC(), MediaType: "image/png", Bytes: out.Bytes()}, nil
}

func (s *Strategy) Actuate(_ context.Context, a strategy.Actuation) error {
	s.mu.Lock()
	s.Actuations = append(s.Actuations, a)
	s.mu.Unlock()
	return s.ActuateErr
}

func (s *Strategy) Calls() []strategy.Actuation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]strategy.Actuation(nil), s.Actuations...)
}

func (s *Strategy) AppLifecycle(_ context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	s.mu.Lock()
	s.Lifecycles = append(s.Lifecycles, request)
	s.mu.Unlock()
	if s.LifecycleErr != nil {
		return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusUnavailable, Reason: s.LifecycleErr.Error()}, s.LifecycleErr
	}
	return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable}, nil
}

func (s *Strategy) LifecycleCalls() []strategy.AppLifecycleRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]strategy.AppLifecycleRequest(nil), s.Lifecycles...)
}
