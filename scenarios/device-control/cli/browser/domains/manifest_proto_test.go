package domains

import (
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/ai"
	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	recordingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/recordings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func TestManifestCoversProtoServices(t *testing.T) {
	manifest, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}

	// These have custom handlers or flat commands. Everything else binds
	// through the same descriptors used by the executable.
	customServices := []protoreflect.ServiceDescriptor{
		aiv1.File_browser_automation_studio_v1_ai_ai_proto.Services().ByName("AIService"),
		capturev1.File_browser_automation_studio_v1_capture_capture_proto.Services().ByName("CaptureService"),
		apiv1.File_browser_automation_studio_v1_api_service_proto.Services().ByName("ExecutionsService"),
		apiv1.File_browser_automation_studio_v1_api_service_proto.Services().ByName("WorkflowsService"),
		recordingsv1.File_browser_automation_studio_v1_recordings_recordings_proto.Services().ByName("RecordingsService"),
	}
	for _, service := range append(customServices, services...) {
		if service == nil {
			t.Fatal("missing service descriptor")
		}
		t.Run(string(service.Name()), func(t *testing.T) {
			cliapp.RequireProtoServiceCoverage(t, manifest, service.ParentFile(), string(service.Name()))
		})
	}
}
