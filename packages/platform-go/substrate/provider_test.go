package substrate

import (
	"context"
	"testing"
)

type fakeProvider struct {
	kind    SubstrateKind
	unready bool
}

func (f fakeProvider) Kind() SubstrateKind { return f.kind }

func (f fakeProvider) Describe(context.Context) ProviderDeclaration {
	declaration := ProviderDeclaration{Kind: f.kind, Provider: "fake", Installed: true}
	if f.unready {
		declaration.Installed = false
		declaration.Reason = "fake provider is unready"
	}
	return declaration
}

func (f fakeProvider) Launch(context.Context, GuestRequest) (Guest, error) {
	return Guest{Kind: f.kind, Serial: "fake-1"}, nil
}

func TestProviderRegistryIsIdempotentAndQueryable(t *testing.T) {
	kind := SubstrateKind("test-substrate")
	provider := fakeProvider{kind: kind}
	RegisterProvider(provider)
	RegisterProvider(provider) // a second registration of the same value is ignored
	if got := len(ProvidersFor(kind)); got != 1 {
		t.Fatalf("ProvidersFor(%q) = %d, want 1", kind, got)
	}
	guest, err := ProvidersFor(kind)[0].Launch(context.Background(), GuestRequest{Kind: kind})
	if err != nil || guest.Serial != "fake-1" {
		t.Fatalf("launch through the registry: guest=%+v err=%v", guest, err)
	}
}

func TestBuildReportIncludesRegisteredProvider(t *testing.T) {
	kind := SubstrateKind("report-substrate")
	RegisterProvider(fakeProvider{kind: kind})
	report := BuildReport(context.Background())
	found := false
	for _, declaration := range report.Providers {
		if declaration.Kind == kind {
			found = true
		}
	}
	if !found {
		t.Fatalf("registered provider missing from report: %+v", report.Providers)
	}
}
