package studio

import (
	"asset-studio/internal/module"

	studioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio/studio_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "studio_list_identities", Path: studioconnect.StudioServiceListIdentitiesProcedure, Method: "POST", Category: "studio", Summary: "List identities"},
	{ID: "studio_create_identity", Path: studioconnect.StudioServiceCreateIdentityProcedure, Method: "POST", Category: "studio", Summary: "Create identity"},
	{ID: "studio_revise_identity", Path: studioconnect.StudioServiceReviseIdentityProcedure, Method: "POST", Category: "studio", Summary: "Revise identity"},
	{ID: "studio_resolve_spec", Path: studioconnect.StudioServiceResolveSpecProcedure, Method: "POST", Category: "studio", Summary: "Resolve deterministic spec"},
	{ID: "studio_create_render", Path: studioconnect.StudioServiceCreateRenderProcedure, Method: "POST", Category: "studio", Summary: "Create render candidates"},
	{ID: "studio_regenerate_render", Path: studioconnect.StudioServiceRegenerateRenderProcedure, Method: "POST", Category: "studio", Summary: "Regenerate a render from recorded intent"},
	{ID: "studio_analyze_conformance", Path: studioconnect.StudioServiceAnalyzeConformanceProcedure, Method: "POST", Category: "studio", Summary: "Record advisory Image Tools conformance analysis"},
	{ID: "studio_commission_agent", Path: studioconnect.StudioServiceCommissionAgentProcedure, Method: "POST", Category: "studio", Summary: "Commission an untrusted Agent Manager proposal"},
	{ID: "studio_set_campaign_budget", Path: studioconnect.StudioServiceSetCampaignBudgetProcedure, Method: "POST", Category: "studio", Summary: "Set a campaign media budget"},
	{ID: "studio_get_render", Path: studioconnect.StudioServiceGetRenderProcedure, Method: "POST", Category: "studio", Summary: "Inspect durable render receipt and candidates"},
	{ID: "studio_select_candidate", Path: studioconnect.StudioServiceSelectCandidateProcedure, Method: "POST", Category: "studio", Summary: "Select render candidate"},
	{ID: "studio_judge_conformance", Path: studioconnect.StudioServiceJudgeConformanceProcedure, Method: "POST", Category: "studio", Summary: "Record operator conformance verdict"},
	{ID: "studio_release_asset", Path: studioconnect.StudioServiceReleaseAssetProcedure, Method: "POST", Category: "studio", Summary: "Release an asset"},
	{ID: "studio_candidate", Path: studioconnect.StudioServiceGetAssetCandidateProcedure, Method: "POST", Category: "studio", Summary: "Read the exact private candidate and verified content digest"},
	{ID: "studio_withdraw_release", Path: studioconnect.StudioServiceWithdrawReleaseProcedure, Method: "POST", Category: "studio", Summary: "Withdraw a particular asset release"},
	{ID: "studio_get_reference", Path: studioconnect.StudioServiceGetReleasedAssetReferenceProcedure, Method: "POST", Category: "studio", Summary: "Read released asset reference"},
	{ID: "studio_import_canon", Path: studioconnect.StudioServiceImportCanonProcedure, Method: "POST", Category: "studio", Summary: "Import canon identities"},
	{ID: "studio_ingest_external_asset", Path: studioconnect.StudioServiceIngestExternalAssetProcedure, Method: "POST", Category: "studio", Summary: "Admit externally produced bytes with their provenance"},
	{ID: "studio_asset_content", Path: "/api/v1/assets/{id}/content", Method: "GET", Summary: "Stream asset bytes with HTTP Range support", Category: "studio",
		Response: &module.Schema{Type: "binary"}, RESTException: &module.RESTException{
			Reason: module.RESTReasonBrowserSurface,
			Note:   "Browser video/image elements need a URL with Range and HEAD semantics for in-review and released asset bytes. Metadata and release authority remain on Connect-RPC.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "none", Conformance: "none"},
				Response: module.RESTPayload{Transport: "binary", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "text", Conformance: "external_shape"},
			},
		}},
}
