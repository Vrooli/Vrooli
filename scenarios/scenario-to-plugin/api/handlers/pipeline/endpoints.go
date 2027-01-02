package pipeline

import (
	"scenario-to-plugin/internal/module"

	"github.com/vrooli/api-core/endpoints"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "preparation_read", Path: preparationPath, Method: "GET", Summary: "Check the named scenario’s plugin prerequisites and public destination for a profile.", Category: "distribution",
		Description: "With download and sha256, return the matching private service-client archive.", Request: &module.Schema{Type: "PreparationQuery", Properties: map[string]string{"profile": "string", "download": "string", "sha256": "string"}}, Response: &module.Schema{Type: "Preparation", Properties: map[string]string{"scenario": "string", "eligible": "boolean", "blocker": "string", "coordinate": "string", "provenance_configured": "boolean"}},
		RESTException: endpoints.BrowserRESTException("Nashira reads a sanitized preparation view without receiving credentials, paths or installer logs.")},
	{ID: "preparation_run", Path: preparationPath, Method: "POST", Summary: "Compose, verify or qualify an exact plugin without publishing.", Category: "distribution",
		Request: &module.Schema{Type: "PreparationRequest", Properties: map[string]string{"action": "string", "package_id": "string", "source_revision": "string", "digest": "string", "coordinate": "string"}}, Response: &module.Schema{Type: "Preparation", Properties: map[string]string{"scenario": "string", "candidate": "object", "blocker": "string"}},
		RESTException: endpoints.BrowserRESTException("Nashira checks an immutable package with no caller-supplied filesystem paths.")},
	{ID: "declaration_get", Path: "/vrooli.scenario_to_plugin.v1.declaration.DeclarationService/GetDeclaration", Method: "POST", Summary: "Read a governed plugin declaration."},
	{ID: "declaration_readiness", Path: "/vrooli.scenario_to_plugin.v1.declaration.DeclarationService/ListReadiness", Method: "POST", Summary: "Report named publish blockers."},
	{ID: "composition_compose", Path: "/vrooli.scenario_to_plugin.v1.composition.CompositionService/Compose", Method: "POST", Summary: "Compose an Agent Plugin tree."},
	{ID: "composition_get", Path: "/vrooli.scenario_to_plugin.v1.composition.CompositionService/GetPackage", Method: "POST", Summary: "Read a package record."},
	{
		ID: "distribution_report", Path: "/api/v1/distributability", Method: "POST",
		Summary:       "Report skills distributable to a target CLI surface.",
		Category:      "distribution",
		Description:   "Compare scenario skills with a target CLI manifest.",
		Request:       &module.Schema{Type: "DistributionCheck", Properties: map[string]string{"scenario": "string", "targetCliManifest": "string"}},
		Response:      &module.Schema{Type: "DistributabilityReport", Properties: map[string]string{"scenario": "string", "target": "string", "skills": "array"}},
		RESTException: endpoints.BrowserRESTException("Preserve the existing distribution check JSON contract with targetCliManifest and per-skill missingCommands."),
	},
	{
		ID: "publication_read", Path: publicationPath, Method: "GET",
		Summary:       "Verify the current OCI channel against a saved package publication.",
		Category:      "distribution",
		Description:   "Supply one channel query parameter. A missing or replaced tag returns listed=false. Missing local publication history returns 404.",
		Request:       &module.Schema{Type: "PublicationQuery", Properties: map[string]string{"channel": "string"}},
		Response:      &module.Schema{Type: "Publication", Properties: map[string]string{"package_id": "string", "scenario": "string", "source_revision": "string", "digest": "string", "channel": "string", "coordinate": "string", "listed": "boolean"}},
		RESTException: endpoints.BrowserRESTException("Deployment Manager distinguishes missing history, registry failures and changed tags using HTTP status and the listed field."),
	},
	{
		ID: "publication_publish", Path: publicationPath, Method: "POST",
		Summary:       "Publish an exact package to the configured OCI channel after governance approval.",
		Category:      "distribution",
		Description:   "All six fields are required. Check published and refusal even on HTTP 200.",
		Request:       &module.Schema{Type: "PublicationRequest", Properties: map[string]string{"profile_id": "string", "scenario": "string", "source_revision": "string", "digest": "string", "channel": "string", "coordinate": "string"}},
		Response:      &module.Schema{Type: "PublishResponse", Properties: map[string]string{"published": "boolean", "coordinate": "string", "digest": "string", "confirmation_reference": "string", "refusal": "string"}},
		RESTException: endpoints.BrowserRESTException("Deployment Manager binds the package URL to the approved profile, scenario, source revision, digest, channel and coordinate before Publish."),
	},
	{ID: "conformance_check", Path: "/vrooli.scenario_to_plugin.v1.conformance.ConformanceService/Check", Method: "POST", Summary: "Run fail-closed conformance."},
	{ID: "conformance_history", Path: "/vrooli.scenario_to_plugin.v1.conformance.ConformanceService/GetHistory", Method: "POST", Summary: "Read bounded package conformance history."},
	{ID: "attestation_attest", Path: "/vrooli.scenario_to_plugin.v1.attestation.AttestationService/Attest", Method: "POST", Summary: "Create digest-bound attestations."},
	{ID: "rehearsal_run", Path: "/vrooli.scenario_to_plugin.v1.rehearsal.RehearsalService/Run", Method: "POST", Summary: "Rehearse installation in a clean room."},
	{ID: "distribution_publish", Path: "/vrooli.scenario_to_plugin.v1.distribution.DistributionService/Publish", Method: "POST", Summary: "Publish after governance approval."},
	{ID: "distribution_revoke", Path: "/vrooli.scenario_to_plugin.v1.distribution.DistributionService/Revoke", Method: "POST", Summary: "Revoke recorded publications."},
}
