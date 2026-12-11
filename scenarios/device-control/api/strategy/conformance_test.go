package strategy

import (
	"context"
	"testing"
)

// conformanceOperationMatrix advertises every operation family checked by
// Verify. Implementations record any invocation so the fixture locks down
// Verify's declarative-only contract as new interfaces are added.
type conformanceOperationMatrix struct {
	verificationSideEffects
	operations []string
}

func (s *conformanceOperationMatrix) Describe(context.Context) (Declaration, error) {
	caps := map[string]Capability{}
	for _, name := range []string{CapScreenshot, CapInput, CapProperty, CapScreenControl, CapSensor, CapMedia, CapPairing} {
		caps[name] = Capability{Name: name, Status: StatusAvailable}
	}
	return Declaration{
		StrategyID: s.ID(), Status: StatusAvailable, Capabilities: caps,
		Properties:       []PropertyDescriptor{{Name: "power", ValueType: "boolean"}},
		StateObservation: StateObservation{Mode: "push"},
	}, nil
}

func (s *conformanceOperationMatrix) GetProperty(context.Context, string) (any, error) {
	s.operations = append(s.operations, "get-property")
	return nil, nil
}
func (s *conformanceOperationMatrix) SetProperty(context.Context, PropertySet) error {
	s.operations = append(s.operations, "set-property")
	return nil
}
func (s *conformanceOperationMatrix) ReadState(context.Context) (DeviceState, error) {
	s.operations = append(s.operations, "read-state")
	return DeviceState{}, nil
}
func (s *conformanceOperationMatrix) SetScreenState(context.Context, string) error {
	s.operations = append(s.operations, "set-screen-state")
	return nil
}
func (s *conformanceOperationMatrix) ReadSensors(context.Context) ([]SensorReading, error) {
	s.operations = append(s.operations, "read-sensors")
	return nil, nil
}
func (s *conformanceOperationMatrix) ControlMedia(context.Context, MediaCommand) error {
	s.operations = append(s.operations, "control-media")
	return nil
}
func (s *conformanceOperationMatrix) Pair(context.Context, PairRequest) (PairResult, error) {
	s.operations = append(s.operations, "pair")
	return PairResult{}, nil
}
func (s *conformanceOperationMatrix) ObserveState(context.Context, StateChangeSink) error {
	s.operations = append(s.operations, "observe-state")
	return nil
}

func TestVerifySideEffectMatrixNeverCallsOperationInterfaces(t *testing.T) {
	target := &conformanceOperationMatrix{}
	report := Verify(context.Background(), target)
	if len(report.Failed) != 0 {
		t.Fatalf("unexpected verification failures: %v", report.Failed)
	}
	if target.observes != 0 || len(target.actuates) != 0 || len(target.operations) != 0 {
		t.Fatalf("Verify performed side effects: observe=%d actuate=%d operations=%v", target.observes, len(target.actuates), target.operations)
	}
	for _, want := range []string{"observe-interface", "actuate-interface", "property", "state-reader", "sensor", "media", "pairing", "state-observation"} {
		if !contains(report.Passed, want) {
			t.Errorf("report %v does not record structural check %q", report.Passed, want)
		}
	}
}

type verificationSideEffects struct {
	screenshot bool
	observes   int
	actuates   []Actuation
}

func (s *verificationSideEffects) ID() string { return "verification-side-effects" }
func (s *verificationSideEffects) Describe(context.Context) (Declaration, error) {
	capabilities := map[string]Capability{
		CapInput: {Name: CapInput, Status: StatusAvailable},
	}
	if s.screenshot {
		capabilities[CapScreenshot] = Capability{Name: CapScreenshot, Status: StatusAvailable}
	}
	return Declaration{
		StrategyID:   s.ID(),
		Status:       StatusAvailable,
		Capabilities: capabilities,
	}, nil
}
func (s *verificationSideEffects) Observe(context.Context) (Frame, error) {
	s.observes++
	return Frame{Width: 1, Height: 1}, nil
}
func (s *verificationSideEffects) Actuate(_ context.Context, input Actuation) error {
	s.actuates = append(s.actuates, input)
	return nil
}

func TestVerifyChecksInterfacesWithoutCapturingOrDispatchingInput(t *testing.T) {
	target := &verificationSideEffects{screenshot: true}

	report := Verify(context.Background(), target)

	if len(report.Failed) != 0 {
		t.Fatalf("unexpected verification failures: %v", report.Failed)
	}
	if target.observes != 0 {
		t.Fatalf("Verify captured %d frames, want none", target.observes)
	}
	if len(target.actuates) != 0 {
		t.Fatalf("Verify dispatched %d input events, want none", len(target.actuates))
	}
	if !contains(report.Passed, "observe-interface") || !contains(report.Passed, "actuate-interface") {
		t.Fatalf("report %v does not record interface conformance", report.Passed)
	}
}

func TestVerifyScreenlessInputDoesNotSendEnter(t *testing.T) {
	target := &verificationSideEffects{}

	report := Verify(context.Background(), target)

	if len(report.Failed) != 0 {
		t.Fatalf("unexpected verification failures: %v", report.Failed)
	}
	if len(target.actuates) != 0 {
		t.Fatalf("screenless verification dispatched input: %v", target.actuates)
	}
	if !contains(report.Passed, "actuate-interface") {
		t.Fatalf("report %v does not record interface conformance", report.Passed)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
