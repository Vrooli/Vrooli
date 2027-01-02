package server

// DOC: docs/reference/configuration.md#without-signing-in

import (
	"net/http"

	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/alerts/alertsconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/devicegraph/devicegraphconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/forensics/forensicsconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/health/healthconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/investigations/investigationsconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/logs/logsconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/maintenance/maintenanceconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics/metricsconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/reports/reportsconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/scripts/scriptsconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/settings/settingsconnect"
)

// shows is what a read can give away.
type shows int

const (
	// content is text, names, paths or settings of the person: from outside the
	// home it needs a sign-in. A read that is not in the table counts as this.
	content shows = iota
	// reading is a plain figure about the processor, memory, disks, network or
	// health. It draws a phone's dashboard before anybody signed in.
	reading
)

// reads says of every read which of the two it is. Planning has a rule of its
// own, and so has everything that asks another app. A path with a name in it
// is listed but never matches, so it can only be content.
var reads = map[string]shows{
	"/api/v1/scenario-links":                                       reading,
	"/api/v1/disk-pressure":                                        reading,
	"/api/v1/metrics/current":                                      reading,
	"/api/v1/metrics/detailed":                                     reading,
	"/api/v1/metrics/infrastructure":                               reading,
	"/api/v1/metrics/pressure":                                     reading,
	"/api/v1/metrics/timeline":                                     reading,
	healthconnect.HealthServiceHealthProcedure:                     reading,
	metricsconnect.MetricsServiceGetCurrentMetricsProcedure:        reading,
	metricsconnect.MetricsServiceGetDetailedMetricsProcedure:       reading,
	metricsconnect.MetricsServiceGetMetricsTimelineProcedure:       reading,
	metricsconnect.MetricsServiceGetInfrastructureMonitorProcedure: reading,

	// Which programs run, who they talk to, and names of folders and files.
	"/api/v1/metrics/processes":                                content,
	"/api/v1/metrics/disk/details":                             content,
	"/api/v1/metrics/disk/read-activity":                       content,
	metricsconnect.MetricsServiceGetProcessMonitorProcedure:    content,
	metricsconnect.MetricsServiceGetProcessTimelineProcedure:   content,
	metricsconnect.MetricsServiceGetNetworkDiagnosticProcedure: content,
	metricsconnect.MetricsServiceGetDiskDetailProcedure:        content,
	metricsconnect.MetricsServiceGetDiskReadActivityProcedure:  content,

	// The parts of a computer, by name, and the computers the person has. The
	// words that confirm a new one are among them.
	"/api/v1/metrics/devices":  content,
	"/api/v1/machines":         content,
	"/api/v1/machines/connect": content,
	devicegraphconnect.DeviceGraphServiceGetDeviceGraphProcedure: content,

	// Alerts name who acknowledged them.
	"/api/v1/alerts/{id}/notification-outbox":      content,
	alertsconnect.AlertsServiceListAlertsProcedure: content,

	"/api/v1/logs":                               content,
	"/api/v1/logs/units":                         content,
	"/api/v1/logs/boots":                         content,
	logsconnect.LogsServiceQueryLogsProcedure:    content,
	logsconnect.LogsServiceListLogUnitsProcedure: content,
	logsconnect.LogsServiceListLogBootsProcedure: content,

	"/api/v1/forensics/processes":                                 content,
	"/api/v1/forensics/process-samples":                           content,
	"/api/v1/forensics/process-cpu-replay":                        content,
	"/api/v1/forensics/gpu":                                       content,
	"/api/v1/forensics/pressure":                                  content,
	"/api/v1/forensics/pstore":                                    content,
	"/api/v1/forensics/boot-history":                              content,
	"/api/v1/forensics/mce":                                       content,
	"/api/v1/forensics/summary":                                   content,
	forensicsconnect.ForensicsServiceGetForensicsSummaryProcedure: content,
	forensicsconnect.ForensicsServiceGetPstoreProcedure:           content,
	forensicsconnect.ForensicsServiceGetBootHistoryProcedure:      content,
	forensicsconnect.ForensicsServiceGetMCEProcedure:              content,

	"/api/v1/reports/schedule-runs":                   content,
	reportsconnect.ReportsServiceListReportsProcedure: content,
	reportsconnect.ReportsServiceGetReportProcedure:   content,

	"/api/v1/investigations/scripts":                                           content,
	"/api/v1/investigations/scripts/{id}":                                      content,
	"/api/v1/investigations/runs":                                              content,
	"/api/v1/investigations/runs/{id}":                                         content,
	investigationsconnect.InvestigationsServiceGetInvestigationProcedure:       content,
	investigationsconnect.InvestigationsServiceGetLatestInvestigationProcedure: content,
	investigationsconnect.InvestigationsServiceListInvestigationsProcedure:     content,
	investigationsconnect.InvestigationsServiceGetCooldownStatusProcedure:      content,
	investigationsconnect.InvestigationsServiceGetTriggersProcedure:            content,
	scriptsconnect.ScriptsServiceListScriptsProcedure:                          content,
	scriptsconnect.ScriptsServiceGetScriptProcedure:                            content,
	scriptsconnect.ScriptsServiceListRunsProcedure:                             content,
	scriptsconnect.ScriptsServiceGetRunProcedure:                               content,

	settingsconnect.SettingsServiceGetSettingsProcedure:                    content,
	settingsconnect.SettingsServiceGetMaintenanceStateProcedure:            content,
	maintenanceconnect.MaintenanceServiceMetricsRetentionPreviewProcedure:  content,
	maintenanceconnect.MaintenanceServiceMetricsCompactionPreviewProcedure: content,

	// What runs, for whom, and the commands that wait.
	capacityconnect.CapacityServiceGetCapacityOverviewProcedure:   content,
	capacityconnect.CapacityServiceListCapacityClaimsProcedure:    content,
	capacityconnect.CapacityServiceReconcileCapacityProcedure:     content,
	capacityconnect.CapacityServiceCheckRemoteJobFitProcedure:     content,
	capacityconnect.CapacityServiceCheckJobFitProcedure:           content,
	capacityconnect.CapacityServiceGetCapacityUsageProcedure:      content,
	capacityconnect.CapacityServiceGetCapacityQueueProcedure:      content,
	capacityconnect.CapacityServiceGetCapacityFootprintsProcedure: content,
	capacityconnect.CapacityServiceGetCapacityConsumersProcedure:  content,
	capacityconnect.CapacityServiceGetCapacityPolicyProcedure:     content,

	"/debug/pprof/":        content,
	"/debug/pprof/cmdline": content,
	"/debug/pprof/profile": content,
	"/debug/pprof/symbol":  content,
	"/debug/pprof/trace":   content,
}

// isReading says whether a request can only show a plain reading.
func isReading(route apiAuthRoute, r *http.Request) bool {
	return route.effect == authEffectRead && reads[r.URL.Path] == reading
}
