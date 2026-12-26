package modules

import (
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"

	agentaccesspb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/agentaccess"
	aipb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/ai"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	capturepb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	consumerdeclarationspb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/consumer_declarations"
	drillspb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/drills"
	measurespb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/measures"
	observabilitypb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/observability"
	projectfilespb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/project_files"
	projectspb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/projects"
	readinesspb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/readiness"
	recordingspb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/recordings"
	scenariospb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/scenarios"
	schemapb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/schema"
	sessionprofilespb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/session_profiles"
)

// Import only the published protocols. A browser process, database and
// agent grant are unnecessary to discover the available procedures.
var browserProtocols = []ProtoFileEntry{
	{Module: "browser/agentaccess", File: agentaccesspb.File_browser_automation_studio_v1_agentaccess_service_proto},
	{Module: "browser/ai", File: aipb.File_browser_automation_studio_v1_ai_ai_proto},
	{Module: "browser/api", File: apipb.File_browser_automation_studio_v1_api_service_proto},
	{Module: "browser/capture", File: capturepb.File_browser_automation_studio_v1_capture_capture_proto},
	{Module: "browser/consumer_declarations", File: consumerdeclarationspb.File_browser_automation_studio_v1_consumer_declarations_consumer_declarations_proto},
	{Module: "browser/drills", File: drillspb.File_browser_automation_studio_v1_drills_drills_proto},
	{Module: "browser/measures", File: measurespb.File_browser_automation_studio_v1_measures_measures_proto},
	{Module: "browser/observability", File: observabilitypb.File_browser_automation_studio_v1_observability_observability_proto},
	{Module: "browser/project_files", File: projectfilespb.File_browser_automation_studio_v1_project_files_project_files_proto},
	{Module: "browser/projects", File: projectspb.File_browser_automation_studio_v1_projects_project_proto},
	{Module: "browser/readiness", File: readinesspb.File_browser_automation_studio_v1_readiness_readiness_proto},
	{Module: "browser/recordings", File: recordingspb.File_browser_automation_studio_v1_recordings_recordings_proto},
	{Module: "browser/scenarios", File: scenariospb.File_browser_automation_studio_v1_scenarios_scenarios_proto},
	{Module: "browser/schema", File: schemapb.File_browser_automation_studio_v1_schema_schema_proto},
	{Module: "browser/session_profiles", File: sessionprofilespb.File_browser_automation_studio_v1_session_profiles_session_profiles_proto},
}

// A service descriptor owns its methods. Separate services declared in the
// same file must each keep a distinct procedure path and stable ID.
func browserEndpoints() []module.EndpointDescriptor {
	var endpoints []module.EndpointDescriptor
	for _, domain := range browserProtocols {
		services := domain.File.Services()
		for i := 0; i < services.Len(); i++ {
			service := services.Get(i)
			methods := service.Methods()
			for j := 0; j < methods.Len(); j++ {
				method := string(methods.Get(j).Name())
				endpoints = append(endpoints, module.EndpointDescriptor{
					ID:     "browser_" + strings.TrimSuffix(string(service.Name()), "Service") + "_" + method,
					Path:   "/" + string(service.FullName()) + "/" + method,
					Method: "POST", Summary: method, Category: domain.Module,
				})
			}
		}
	}
	return endpoints
}
