package capacity

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestWhisperModelBudgetAndResidentIsolation(t *testing.T) {
	ms, err := LoadDeclaredResources("../..")
	if err != nil {
		t.Fatal(err)
	}
	s := Sizer{Manifests: ms, ChoicesKnown: true, Choices: map[string]FitResourceChoice{"whisper": {Tunables: map[string]any{WhisperModelTunable: "medium-model"}}}}
	spec, ok, err := s.SpecLoader("../..")("whisper")
	if err != nil || !ok {
		t.Fatal(err)
	}
	if spec.Profile.Model.Name != "ggml-medium.bin" || spec.PreferredBytes != 2487<<20 || spec.Profile.Steps[0].AmountBytes != spec.PreferredBytes || spec.Profile.Steps[1].AmountBytes != 0 || spec.Profile.Steps[2].AmountBytes != 0 {
		t.Fatalf("invalid medium profile %+v %+v", spec, spec.Profile)
	}
	m, _ := s.declaration("whisper")
	if m.Claim.Profile.Model.Name != "ggml-small.bin" || m.Claim.PreferredBytes != 1<<30 {
		t.Fatal("default mutated")
	}
	c := CapacityClaim{OwnerKind: OwnerKindResource, OwnerID: "whisper", Status: StatusGranted, DegradeProfile: m.Claim.Profile, AmountBytes: 1 << 30, PreferredBytes: 1 << 30}
	if _, err := s.Resolver()(c); err == nil {
		t.Fatal("small sample recorded as medium")
	}
	if _, ok := s.Converge(c, Policy{}, time.Now()); ok {
		t.Fatal("preference changed resident model")
	}
	c.DegradeProfile = spec.Profile
	if _, err := s.Resolver()(c); err != nil {
		t.Fatal(err)
	}
	s.Choices["whisper"].Tunables[WhisperModelTunable] = "not-declared"
	if _, _, err := s.SpecLoader("../..")("whisper"); err == nil {
		t.Fatal("unknown choice accepted")
	}
}

func TestWhisperAdmissionRejectsStaleModel(t *testing.T) {
	ctx := context.Background()
	open, clock := admitTestStore(t)
	choices := map[string]FitResourceChoice{}
	opts := AdmitOptions{Root: "../..", ResourceName: "whisper", OpenStore: open, Clock: clock, Source: StaticSource{Inventory: snapshotWith(16, 4)}, EnforceEnv: EnforceAdvisory, NoReclaim: true, OperatorChoices: func(context.Context) (map[string]FitResourceChoice, error) { return choices, nil }}
	small, err := AdmitResource(ctx, opts)
	if err != nil || small.ClaimID == "" {
		t.Fatalf("small admission %+v %v", small, err)
	}
	ms, err := LoadDeclaredResources(opts.Root)
	if err != nil {
		t.Fatal(err)
	}
	s := Sizer{Manifests: ms, ChoicesKnown: true, Choices: choices}
	m, _ := s.declaration("whisper")
	m.Enabled = true
	opts.ExpectedModel = m.Claim.Profile.Model
	choices["whisper"] = FitResourceChoice{Tunables: map[string]any{WhisperModelTunable: "medium-model"}}
	if _, err := AdmitResource(ctx, opts); err == nil || !strings.Contains(err.Error(), "model changed") {
		t.Fatalf("racing selection %v", err)
	}
	selected, _ := s.manifest("whisper")
	opts.ExpectedModel = selected.Claim.Profile.Model
	opts.ReuseClaimID = small.ClaimID
	opts.MinimumClaimBytes = 1
	if _, err := AdmitResource(ctx, opts); err == nil || !strings.Contains(err.Error(), "current manifest policy") {
		t.Fatalf("reused small for medium %v", err)
	}
	fit := Fit(FitMachine{VRAMBytes: 16 << 30, UsableBytes: 12 << 30, Backends: []string{"vulkan"}}, FitState{Resources: choices}, []DeclaredResource{m}, nil, Policy{})
	opts.ReuseClaimID = ""
	opts.MinimumClaimBytes = 0
	medium, err := AdmitResource(ctx, opts)
	if err != nil || medium.ClaimID == small.ClaimID || medium.Verdict.GrantedBytes != fit.StaticBytes || fit.StaticBytes != selected.Claim.PreferredBytes {
		t.Fatalf("medium admission %+v fit %+v err %v", medium, fit, err)
	}
}
