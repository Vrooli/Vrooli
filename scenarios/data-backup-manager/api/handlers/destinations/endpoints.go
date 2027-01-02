package destinations

import (
	"data-backup-manager/internal/modulecontract"

	destinationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations/destinations_v1connect"
)

// Endpoints is the machine-readable description of the destinations module's
// public surface. Connect-RPC method paths reference the generated *Procedure
// constants, so adding or renaming an RPC in destinations.proto breaks this
// file at compile time.
var Endpoints = []modulecontract.EndpointDescriptor{
	modulecontract.ConnectEndpoint(
		"destinations_create", destinationsconnect.DestinationsServiceCreateDestinationProcedure, "Create a backup destination", "Provisions a new encrypted Kopia repository on a filesystem, SFTP host, or S3-compatible endpoint. Repository credentials are resolved by resource-kopia from the credential authority. A filesystem destination must not point under the protected root.", "destinations",
		destinationCreateRequestSchema, destinationCreateResponseSchema, destinationCreateErrors, destinationCreateExamples,
	),
	modulecontract.ConnectEndpoint(
		"destinations_import_existing", destinationsconnect.DestinationsServiceImportExistingDestinationProcedure, "Import an existing destination", "Validates non-secret catalog metadata, reconnects to an existing encrypted Kopia repository, and proves the expected snapshots are present. Filesystem bundles also require stable device identity and a repository marker anchor. This operation never creates or overwrites repository data.", "destinations",
		&modulecontract.Schema{Type: "object", Properties: map[string]string{"destination_id": "string (required)", "name": "string (required)", "backend_kind": "BackendKind (required)", "location": "string (required)", "created_at": "RFC3339 (required)", "expected_snapshot_ids": "array<string> (required)"}},
		destinationCreateResponseSchema,
		[]modulecontract.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Descriptor, bundle, volume identity, credentials, or expected snapshot validation failed"}, {Status: 500, Code: "internal", Description: "Repository connection or catalog persistence failed"}},
		[]modulecontract.Example{{Name: "Attach an existing filesystem bundle", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/ImportExistingDestination -H 'Content-Type: application/json' -d '{\"destinationId\":\"dst-1\",\"name\":\"nightly-local\",\"backendKind\":1,\"location\":\"/mnt/backup/vrooli-backups/nightly-local\",\"createdAt\":\"2026-01-01T00:00:00Z\",\"expectedSnapshotIds\":[\"snap-1\"]}'"}},
	),
	modulecontract.ConnectEndpoint(
		"destinations_target_snapshots", destinationsconnect.DestinationsServiceListTargetSnapshotsProcedure, "List target snapshots", "Lists immutable Kopia snapshots for an exact stable DBM owner/name identity, newest first. Any repository listing, identity or timestamp ambiguity fails closed.", "destinations",
		&modulecontract.Schema{Type: "object", Properties: map[string]string{"destination_id": "string (required)", "owner": "string (required)", "name": "string (required)"}},
		&modulecontract.Schema{Type: "object", Properties: map[string]string{"snapshots": "array<TargetSnapshot> (newest first)"}},
		[]modulecontract.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Destination and stable target identity are required"}, {Status: 500, Code: "internal", Description: "Repository history could not be enumerated or validated"}},
		[]modulecontract.Example{{Name: "List recovery target history", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/ListTargetSnapshots -H 'Content-Type: application/json' -d '{\"destinationId\":\"dst-1\",\"owner\":\"treasury\",\"name\":\"treasury-wallet-recovery-wallet-1\"}'"}},
	),
	{
		ID:          "destinations_get",
		Path:        destinationsconnect.DestinationsServiceGetDestinationProcedure,
		Method:      "POST",
		Summary:     "Get a destination by id",
		Description: "Returns the destination matching the request id.",
		Category:    "destinations",
		Request: &modulecontract.Schema{
			Type:       "object",
			Properties: map[string]string{"id": "string (required)"},
		},
		Response: &modulecontract.Schema{
			Type:       "object",
			Properties: map[string]string{"destination": "Destination"},
		},
		Errors: []modulecontract.ErrorDesc{
			{Status: 404, Code: "not_found", Description: "No destination with that id exists"},
			{Status: 500, Code: "internal", Description: "Repository read failure"},
		},
		Examples: []modulecontract.Example{
			{Name: "Get a destination", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/GetDestination -H 'Content-Type: application/json' -d '{\"id\":\"dst-1\"}'"},
		},
	},
	{
		ID:          "destinations_list",
		Path:        destinationsconnect.DestinationsServiceListDestinationsProcedure,
		Method:      "POST",
		Summary:     "List backup destinations",
		Description: "Lists registered destinations ordered by name with cursor pagination.",
		Category:    "destinations",
		Request: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"page_size":  "int32",
				"page_token": "string",
			},
		},
		Response: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"destinations":    "array<Destination>",
				"next_page_token": "string",
			},
		},
		Errors: []modulecontract.ErrorDesc{
			{Status: 500, Code: "internal", Description: "Repository read failure"},
		},
		Examples: []modulecontract.Example{
			{Name: "List all destinations", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/ListDestinations -H 'Content-Type: application/json' -d '{}'"},
		},
	},
	{
		ID:          "destinations_update",
		Path:        destinationsconnect.DestinationsServiceUpdateDestinationProcedure,
		Method:      "POST",
		Summary:     "Update a destination's cap settings",
		Description: "Updates cap_bytes and/or cap_policy for the given destination. Other fields are immutable after creation.",
		Category:    "destinations",
		Request: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"id":         "string (required)",
				"cap_bytes":  "int64 (0 = no cap)",
				"cap_policy": "CapPolicy",
			},
		},
		Response: &modulecontract.Schema{
			Type:       "object",
			Properties: map[string]string{"destination": "Destination"},
		},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing id"},
			{Status: 404, Code: "not_found", Description: "No destination with that id exists"},
			{Status: 500, Code: "internal", Description: "Repository write failure"},
		},
		Examples: []modulecontract.Example{
			{Name: "Set a 10 GiB cap", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/UpdateDestination -H 'Content-Type: application/json' -d '{\"id\":\"dst-1\",\"capBytes\":10737418240}'"},
		},
	},
	{
		ID:          "destinations_bind_recovery_identity",
		Path:        destinationsconnect.DestinationsServiceBindDestinationRecoveryIdentityProcedure,
		Method:      "POST",
		Summary:     "Bind a destination to an observed recovery volume",
		Description: "Re-observes a stable UUID or serial through the host inventory and persists the stable identity and relative path. An optional location relocates the existing catalog entry to a pre-copied filesystem bundle after verifying the repository identity and encrypted snapshot history.",
		Category:    "destinations",
		Request: &modulecontract.Schema{Type: "object", Properties: map[string]string{
			"id": "string (required)", "identity": "DestinationDeviceIdentity (stable UUID or serial and intended mountpoint required)", "location": "string (optional pre-copied bundle root)",
		}},
		Response: &modulecontract.Schema{Type: "object", Properties: map[string]string{"destination": "Destination"}},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Identity is not stable or the mount root is invalid"},
			{Status: 412, Code: "failed_precondition", Description: "The observed device did not match the requested stable identity"},
			{Status: 500, Code: "internal", Description: "Repository write failure"},
		},
		Examples: []modulecontract.Example{{Name: "Bind an existing backup drive", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/BindDestinationRecoveryIdentity -H 'Content-Type: application/json' -d '{\"id\":\"dst-1\",\"identity\":{\"uuid\":\"volume-uuid\",\"serial\":\"disk-serial\",\"filesystem\":\"ntfs\",\"mountpoint\":\"/media/user/Elements\"}}'"}},
	},
	{
		ID:          "destinations_delete",
		Path:        destinationsconnect.DestinationsServiceDeleteDestinationProcedure,
		Method:      "POST",
		Summary:     "Delete a destination",
		Description: "Removes the destination catalog row. When delete_repository is explicitly set, also removes local resource-kopia metadata and credential-authority refs for the repository.",
		Category:    "destinations",
		Request: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"id":                "string (required)",
				"delete_repository": "bool (also remove local resource-kopia metadata and credential-authority refs)",
			},
		},
		Response: &modulecontract.Schema{
			Type:       "object",
			Properties: map[string]string{"removed": "boolean"},
		},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing id"},
			{Status: 500, Code: "internal", Description: "Repository delete failure"},
		},
		Examples: []modulecontract.Example{
			{Name: "Delete a destination", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/DeleteDestination -H 'Content-Type: application/json' -d '{\"id\":\"dst-1\"}'"},
		},
	},
	{
		ID:          "destinations_get_usage",
		Path:        destinationsconnect.DestinationsServiceGetDestinationUsageProcedure,
		Method:      "POST",
		Summary:     "Get destination usage",
		Description: "Returns current usage bytes, cap, usage state (WITHIN/NEAR/OVER), and cap policy for the given destination.",
		Category:    "destinations",
		Request: &modulecontract.Schema{
			Type:       "object",
			Properties: map[string]string{"id": "string (required)"},
		},
		Response: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"usage_bytes": "int64",
				"cap_bytes":   "int64",
				"usage_state": "UsageState",
				"cap_policy":  "CapPolicy",
			},
		},
		Errors: []modulecontract.ErrorDesc{
			{Status: 404, Code: "not_found", Description: "No destination with that id exists"},
			{Status: 500, Code: "internal", Description: "Engine stats failure"},
		},
		Examples: []modulecontract.Example{
			{Name: "Get destination usage", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/GetDestinationUsage -H 'Content-Type: application/json' -d '{\"id\":\"dst-1\"}'"},
		},
	},
	{
		ID:          "destinations_analyze",
		Path:        destinationsconnect.DestinationsServiceAnalyzeDestinationProcedure,
		Method:      "POST",
		Summary:     "Analyze destination readiness",
		Description: "Inspects a mounted filesystem location read-only and returns structured readiness checks, device identity, filesystem suitability, content warnings, and a recommended backup subdirectory.",
		Category:    "destinations",
		Request: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"location":                "string (required)",
				"proposed_subdir":         "string (optional)",
				"selected_target_bytes":   "int64 (optional)",
				"retention_copies":        "int32 (optional)",
				"cross_platform_required": "boolean",
			},
		},
		Response: &modulecontract.Schema{
			Type:       "object",
			Properties: map[string]string{"report": "DestinationReadinessReport"},
		},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing location or location is not under a mounted volume"},
			{Status: 500, Code: "internal", Description: "Read-only inspection failure"},
		},
		Examples: []modulecontract.Example{
			{Name: "Analyze a mounted USB drive", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/AnalyzeDestination -H 'Content-Type: application/json' -d '{\"location\":\"/media/user/USB\"}'"},
		},
	},
	{
		ID:          "destinations_prepare_plan",
		Path:        destinationsconnect.DestinationsServicePlanDestinationPreparationProcedure,
		Method:      "POST",
		Summary:     "Plan destination preparation",
		Description: "Creates a non-mutating preparation plan bound to the observed device identity. The plan includes the exact confirmation phrase and whether the action is supported by this platform.",
		Category:    "destinations",
		Request: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"location":           "string (required)",
				"action":             "PreparationAction (required)",
				"desired_subdir":     "string",
				"desired_label":      "string",
				"desired_filesystem": "string",
				"expected_identity":  "DestinationDeviceIdentity",
			},
		},
		Response: &modulecontract.Schema{
			Type:       "object",
			Properties: map[string]string{"plan": "DestinationPreparationPlan"},
		},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing location/action or invalid subdirectory"},
			{Status: 412, Code: "failed_precondition", Description: "Device identity mismatch or protected-path overlap"},
			{Status: 500, Code: "internal", Description: "Read-only inspection failure"},
		},
		Examples: []modulecontract.Example{
			{Name: "Plan a backup subdirectory", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/PlanDestinationPreparation -H 'Content-Type: application/json' -d '{\"location\":\"/media/user/USB\",\"action\":\"PREPARATION_ACTION_CREATE_SUBDIR\",\"desiredSubdir\":\"vrooli-backups\"}'"},
		},
	},
	{
		ID:          "destinations_prepare_execute",
		Path:        destinationsconnect.DestinationsServiceExecuteDestinationPreparationProcedure,
		Method:      "POST",
		Summary:     "Execute destination preparation",
		Description: "Runs or dry-runs a preparation plan only after confirmation and identity guards pass. Destructive actions additionally require an explicit data-loss acknowledgement.",
		Category:    "destinations",
		Request: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"plan":                  "DestinationPreparationPlan (required)",
				"confirmation":          "string",
				"dry_run":               "boolean",
				"acknowledge_data_loss": "boolean",
			},
		},
		Response: &modulecontract.Schema{
			Type: "object",
			Properties: map[string]string{
				"dry_run":            "boolean",
				"action":             "PreparationAction",
				"location":           "string",
				"post_action_report": "DestinationReadinessReport",
			},
		},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing plan"},
			{Status: 412, Code: "failed_precondition", Description: "Unsupported action, missing confirmation, data-loss acknowledgement missing, or device identity changed"},
			{Status: 500, Code: "internal", Description: "Preparation execution failure"},
		},
		Examples: []modulecontract.Example{
			{Name: "Dry-run a preparation plan", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/ExecuteDestinationPreparation -H 'Content-Type: application/json' -d '{\"plan\":{\"id\":\"plan-id\"},\"dryRun\":true}'"},
		},
	},
	{
		ID:          "destinations_recovery_start",
		Path:        destinationsconnect.DestinationsServiceStartVolumeRecoveryProcedure,
		Method:      "POST",
		Summary:     "Start a durable volume recovery journal",
		Description: "Persists an identity-bound, ordered recovery sequence without changing host state.",
		Category:    "destinations",
		Request: &modulecontract.Schema{Type: "object", Properties: map[string]string{
			"location": "string (required)", "identity": "DestinationDeviceIdentity (required)", "plans": "array<DestinationPreparationPlan> (required)",
		}},
		Response: &modulecontract.Schema{Type: "object", Properties: map[string]string{"journal": "VolumeRecoveryJournal"}},
		Errors:   []modulecontract.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Invalid location, identity, or recovery step"}, {Status: 500, Code: "internal", Description: "Journal persistence failure"}},
	},
	{
		ID:          "destinations_recovery_get",
		Path:        destinationsconnect.DestinationsServiceGetVolumeRecoveryProcedure,
		Method:      "POST",
		Summary:     "Inspect a volume recovery journal",
		Description: "Reads the durable recovery cursor and per-step outcomes without changing host state.",
		Category:    "destinations",
		Request:     &modulecontract.Schema{Type: "object", Properties: map[string]string{"id": "string (required)"}},
		Response:    &modulecontract.Schema{Type: "object", Properties: map[string]string{"journal": "VolumeRecoveryJournal"}},
		Errors:      []modulecontract.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Missing journal id"}, {Status: 404, Code: "not_found", Description: "Recovery journal not found"}},
	},
	{
		ID:          "destinations_recovery_resume",
		Path:        destinationsconnect.DestinationsServiceResumeVolumeRecoveryProcedure,
		Method:      "POST",
		Summary:     "Dry-run or resume a volume recovery journal",
		Description: "Resumes at the first incomplete step; dry-run is the default and real execution still confirms each plan and repairs only with acknowledgement.",
		Category:    "destinations",
		Request: &modulecontract.Schema{Type: "object", Properties: map[string]string{
			"id": "string (required)", "confirmations": "map<int32,string>", "acknowledge_data_loss": "boolean", "dry_run": "boolean",
		}},
		Response: &modulecontract.Schema{Type: "object", Properties: map[string]string{"journal": "VolumeRecoveryJournal"}},
		Errors:   []modulecontract.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Missing journal id or malformed confirmation"}, {Status: 412, Code: "failed_precondition", Description: "Step refused or device identity changed"}, {Status: 500, Code: "internal", Description: "Recovery persistence failure"}},
	},
}

var (
	destinationCreateRequestSchema = &modulecontract.Schema{
		Type: "object",
		Properties: map[string]string{
			"name":         "string (required)",
			"backend_kind": "BackendKind (required, non-unspecified)",
			"location":     "string (required)",
			"cap_bytes":    "int64 (optional, 0 = no cap)",
			"cap_policy":   "CapPolicy (optional, defaults to ALERT_BLOCK)",
		},
	}
	destinationCreateResponseSchema = &modulecontract.Schema{Type: "object", Properties: map[string]string{"destination": "Destination"}}
	destinationCreateErrors         = []modulecontract.ErrorDesc{
		{Status: 400, Code: "invalid_argument", Description: "Missing name/location, unspecified backend, or separate-root violation"},
		{Status: 500, Code: "internal", Description: "Repository creation failure"},
	}
	destinationCreateExamples = []modulecontract.Example{
		{Name: "Create a filesystem destination", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.destinations.DestinationsService/CreateDestination -H 'Content-Type: application/json' -d '{\"name\":\"local-backup\",\"backendKind\":\"BACKEND_KIND_FILESYSTEM\",\"location\":\"/mnt/backup\"}'"},
	}
)
