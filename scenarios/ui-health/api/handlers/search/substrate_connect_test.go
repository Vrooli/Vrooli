package search

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	searchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search"
	searchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search/search_v1connect"
	"ui-health/internal/module"
)

func TestUISubstrateConnectHandlerReturnsScopedPositiveAndNegativeEvidence(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "scenarios", "sample-ui", "ui", "src", "hooks", "useEscapeKey.ts")
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`export function useEscapeKey() { return KeyboardEvent.key === "Escape"; }`), 0644); err != nil {
		t.Fatal(err)
	}
	h := NewUISubstrateConnectHandler(root)
	positive, err := h.SearchUISubstrate(context.Background(), connect.NewRequest(&searchv1.SearchUISubstrateRequest{Query: "hook Escape keyboard useEscapeKey", Scenario: "sample-ui", Limit: 5}))
	if err != nil {
		t.Fatal(err)
	}
	if len(positive.Msg.GetResults()) != 1 || positive.Msg.GetResults()[0].GetId() != "sample-ui:substrate:ui/src/hooks/useEscapeKey.ts" || len(positive.Msg.GetResults()[0].GetEvidence()) != 1 {
		t.Fatalf("missing scoped source result: %+v", positive.Msg)
	}
	negative, err := h.SearchUISubstrate(context.Background(), connect.NewRequest(&searchv1.SearchUISubstrateRequest{Query: "underwater chlorophyll invoice", Scenario: "sample-ui", Limit: 5}))
	if err != nil {
		t.Fatal(err)
	}
	if len(negative.Msg.GetResults()) != 0 || len(negative.Msg.GetDegradations()) == 0 {
		t.Fatalf("negative query should degrade without a strong hit: %+v", negative.Msg)
	}
}

func TestUISubstrateEndpointDescriptorDocumentsScopeAndServingContract(t *testing.T) {
	var descriptor *module.EndpointDescriptor
	for i := range Endpoints {
		if Endpoints[i].ID == "search_ui_substrate" {
			descriptor = &Endpoints[i]
			break
		}
	}
	if descriptor == nil || descriptor.Path != searchconnect.UISubstrateServiceSearchUISubstrateProcedure || descriptor.Method != "POST" {
		t.Fatalf("substrate endpoint descriptor missing or path-mismatched: %#v", descriptor)
	}
	if !strings.Contains(descriptor.Description, "importer path/line/full-file SHA-256") || !strings.Contains(descriptor.Description, "PARTIAL") {
		t.Fatalf("descriptor omits evidence or incomplete-state contract: %q", descriptor.Description)
	}
	if descriptor.Request.Properties["scenario"] == "" || len(descriptor.Errors) != 2 || len(descriptor.Examples) != 1 || !strings.Contains(descriptor.Examples[0].Curl, descriptor.Path) {
		t.Fatalf("descriptor is not sufficient to call the scoped API: %#v", descriptor)
	}
}
