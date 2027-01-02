package pipeline

import (
	"reflect"
	"testing"

	"scenario-to-desktop-api/generation"

	"connectrpc.com/connect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
	"google.golang.org/protobuf/proto"
)

type extensionAnalyzer struct {
	generation.ScenarioAnalyzer
	extension *generation.NativeExtension
}

func (a extensionAnalyzer) CreateDesktopConfigFromMetadata(meta *generation.ScenarioMetadata, _ string) (*generation.DesktopConfig, error) {
	return &generation.DesktopConfig{
		AppName: meta.Name, Framework: "electron", Platforms: []string{"linux"}, NativeExtension: a.extension,
	}, nil
}

func TestNativeExtensionCrossesBothDesktopServices(t *testing.T) {
	ctx := t.Context()
	selection := &generation.NativeExtension{
		Version: 3, Module: "presentation", ActivationShortcut: "CommandOrControl+Shift+Space",
		Permissions: []string{"window.presentation", "global-shortcut", "desktop.context"},
		Platforms:   []string{"linux"}, HelperProviders: []generation.HelperProvider{{Owner: "device-control", Capability: "desktop.session"}},
	}
	synthesis := generation.NewConnectService(extensionAnalyzer{extension: selection})
	config, err := synthesis.CreateDesktopConfig(ctx, connect.NewRequest(&domainv1.CreateDesktopConfigRequest{
		Metadata: &sharedv1.ScenarioMetadata{Name: "desktop-demo"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	// A generated desktop config can be handed directly to Run. Both
	// procedures must agree on the domain type and all its settings.
	request := &pipelinev1.PipelineRunRequest{Config: &pipelinev1.PipelineConfig{
		ScenarioName: "desktop-demo", Framework: config.Msg.Framework, Platforms: config.Msg.Platforms,
		NativeExtension: config.Msg.NativeExtension,
	}}
	capture := &mockOrchestrator{runResult: &Status{PipelineID: "test"}}
	service := NewConnectService(NewHandler(WithOrchestrator(capture)))
	if _, err := service.Run(ctx, connect.NewRequest(request)); err != nil {
		t.Fatal(err)
	}
	if capture.runConfig == nil || !reflect.DeepEqual(capture.runConfig.NativeExtension, selection) {
		t.Fatalf("selection changed before admission: %+v", capture.runConfig)
	}
	out := configToProto(capture.runConfig).NativeExtension
	if !proto.Equal(out, config.Msg.NativeExtension) {
		t.Fatal("pipeline status changed the extension")
	}
	config.Msg.NativeExtension.Permissions[0] = "unknown"
	out.Platforms[0] = "unknown"
	if selection.Permissions[0] != "window.presentation" || capture.runConfig.NativeExtension.Platforms[0] != "linux" {
		t.Fatal("editing a response changed the original or admitted extension")
	}
	capture.runConfig = nil
	if _, err := service.Run(ctx, connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeInvalidArgument || capture.runConfig != nil {
		t.Fatalf("unreviewed permissions reached the orchestrator: %v", err)
	}
}
