// Package modules is the single registration point for the scenario's
// migrated API modules' static metadata. Both api/main.go (eventually)
// and api/cmd/gen-endpoints/main.go import this package to enumerate
// migrated domains uniformly.
//
// Web Console is mid-migration to the proto + Connect-RPC contract.
// During the migration window, only domains that have been moved out of
// the flat api/ package and into handlers/<domain>/ appear here. The
// remaining HandleFunc routes in main.go are not registered through
// this registry; they continue to work but are not validated by
// cmd/gen-endpoints.
//
// Adding a migrated domain: add one line to AllEndpoints below for the
// domain's exported Endpoints slice. When the domain owns a proto
// service (i.e. it is a true Connect-RPC domain rather than a tagged
// REST exception), also add an entry to AllProtoFiles so the parity
// test catches missing handler registrations.
package modules

import (
	"github.com/vrooli/api-core/database"

	"web-console/internal/module"
	"web-console/internal/workspaceactor"

	aiH "web-console/handlers/ai"
	audioAdminH "web-console/handlers/audio_admin"
	audioRuntimeH "web-console/handlers/audio_runtime"
	capabilitiesH "web-console/handlers/capabilities"
	codingBackupH "web-console/handlers/codingbackup"
	continuityH "web-console/handlers/continuity"
	conversationH "web-console/handlers/conversation"
	devicesH "web-console/handlers/devices"
	eventsH "web-console/handlers/events"
	filePreviewH "web-console/handlers/file_preview"
	groupTemplatesH "web-console/handlers/grouptemplates"
	handoffRulesH "web-console/handlers/handoffrules"
	healthH "web-console/handlers/health"
	hooksH "web-console/handlers/hooks"
	machinesH "web-console/handlers/machines"
	metricsH "web-console/handlers/metrics"
	sessionsH "web-console/handlers/sessions"
	settingsH "web-console/handlers/settings"
	shortcutsH "web-console/handlers/shortcuts"
	snippetsH "web-console/handlers/snippets"
	targetsH "web-console/handlers/targets"
	terminalH "web-console/handlers/terminal"
	usageModeH "web-console/handlers/usagemode"
	workspaceH "web-console/handlers/workspace"
)

// AllEndpoints returns every migrated domain's static endpoint
// descriptors in a stable order (system endpoints first, then domains
// alphabetically). The stable order is what makes the diff-exit-code
// CI check on .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, aiH.Endpoints...)
	out = append(out, audioAdminH.Endpoints...)
	out = append(out, audioRuntimeH.Endpoints...)
	out = append(out, capabilitiesH.Endpoints...)
	out = append(out, codingBackupH.Endpoints...)
	out = append(out, conversationH.Endpoints...)
	out = append(out, continuityH.Endpoints...)
	out = append(out, devicesH.Endpoints...)
	out = append(out, eventsH.Endpoints...)
	out = append(out, filePreviewH.Endpoints...)
	out = append(out, groupTemplatesH.Endpoints...)
	out = append(out, handoffRulesH.Endpoints...)
	out = append(out, hooksH.Endpoints...)
	out = append(out, machinesH.Endpoints...)
	out = append(out, metricsH.Endpoints...)
	out = append(out, sessionsH.Endpoints...)
	out = append(out, settingsH.Endpoints...)
	out = append(out, snippetsH.Endpoints...)
	out = append(out, shortcutsH.Endpoints...)
	out = append(out, targetsH.Endpoints...)
	out = append(out, terminalH.Endpoints...)
	out = append(out, usageModeH.Endpoints...)
	out = append(out, workspaceH.Endpoints...)
	return out
}

// AllSchemas returns domain-owned schema providers in stable order.
func AllSchemas() []database.SchemaProvider {
	return []database.SchemaProvider{
		database.SchemaProviderFunc(snippetsH.Schema),
		database.SchemaProviderFunc(workspaceactor.Schema),
	}
}
