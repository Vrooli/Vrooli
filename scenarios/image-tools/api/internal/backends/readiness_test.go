package backends

import (
	"context"
	"testing"
)

type observedProvider struct {
	fakeProvider
	software int
	hardware int
}

func (p *observedProvider) Availability(ctx context.Context) Availability {
	p.software++
	return p.fakeProvider.Availability(ctx)
}

func (p *observedProvider) GPUCapable() bool {
	p.hardware++
	return true
}

func TestOperationReadinessDoesNotRunTheFullDoctor(t *testing.T) {
	registry := New()
	provider := func(name, op string) *observedProvider {
		p := &observedProvider{fakeProvider: fakeProvider{name: name, ops: []string{op}, available: true, detail: "loaded"}}
		if err := registry.Register(p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	scanner := provider("scanner", "ocr")
	python := provider("diffusers", "ocr")
	studio := provider("studio", "text_to_image")
	status := registry.OperationReadiness(context.Background(), "ocr", true)
	if python.software != 0 || status["diffusers"].Available || len(status) != 2 || !status["scanner"].Available || status["scanner"].Detail != "loaded" {
		t.Fatalf("missing operation diagnostics: %+v", status)
	}
	if scanner.software != 1 || studio.software != 0 || scanner.hardware != 0 || studio.hardware != 0 {
		t.Fatalf("unrelated probe: scanner=%+v studio=%+v", scanner, studio)
	}
}
