package server

// DOC: docs/reference/api-endpoints.md

import (
	"net/http"
	"net/http/pprof"

	alertsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/alerts/alertsconnect"
	capacityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	devicegraphconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/devicegraph/devicegraphconnect"
	forensicsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/forensics/forensicsconnect"
	healthconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/health/healthconnect"
	investigationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/investigations/investigationsconnect"
	logsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/logs/logsconnect"
	maintenanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/maintenance/maintenanceconnect"
	metricsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics/metricsconnect"
	reportsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/reports/reportsconnect"
	scriptsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/scripts/scriptsconnect"
	settingsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/settings/settingsconnect"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/handlers"
)

func buildRouter(cfg *config.Config, health *handlers.HealthHandler, metrics *handlers.MetricsHandler, investigation *handlers.InvestigationHandler, report *handlers.ReportHandler, settings *handlers.SettingsHandler, maintenance *handlers.MaintenanceHandler, capacity *handlers.CapacityHandler, forensicsH *handlers.ForensicsHandler, logsH *handlers.LogsHandler, diskPressure *handlers.DiskPressureHandler, deviceGraph *handlers.DeviceGraphHandler, alerts *handlers.AlertsHandler, ownerAlerts *handlers.OwnerAlertsHandler, compute *handlers.ComputeHandler) http.Handler {
	r := http.NewServeMux()
	mountHostedAccount(r)
	mountDebugRoutes(cfg, r)
	mountConnectRoutes(r, health, metrics, report, settings, capacity, maintenance, investigation, deviceGraph, alerts, forensicsH, logsH)
	if ownerAlerts != nil {
		ownerAlerts.Register(r)
	}

	// Keep the unprefixed probe literal explicit for lifecycle validators and
	// external supervisors; the versioned route remains an API alias.
	r.HandleFunc("/health", health.Handle)
	r.HandleFunc("GET /api/v1/health", health.Handle)
	r.HandleFunc("GET /api/v1/reports/schedule-runs", report.HandleListWeeklyScheduleRuns)
	r.HandleFunc("GET /api/v1/machines", metrics.HandleGetMachines)
	r.HandleFunc("GET /api/v1/machines/connect", metrics.HandleMachineConnect)
	r.HandleFunc("POST /api/v1/machines/connect/pairing-code", metrics.HandleIssueMachinePairingCode)
	r.HandleFunc("POST /api/v1/machines/connect/requests/{id}/decision", metrics.HandleDecideMachinePairing)
	r.HandleFunc("POST /api/v1/machines/{id}/monitor-access", metrics.HandleGrantMachineMonitorAccess)
	r.HandleFunc("POST /api/v1/machines/{id}/rename", metrics.HandleRenameMachine)
	r.HandleFunc("POST /api/v1/machines/{id}/permissions", metrics.HandleApplyMachinePermissions)
	r.HandleFunc("POST /api/v1/machines/{id}/forget", metrics.HandleForgetMachine)
	r.HandleFunc("GET /api/v1/scenario-links", handlers.HandleScenarioLink)
	if compute != nil {
		r.HandleFunc("GET /api/v1/compute/providers", compute.HandleCatalogue)
		r.HandleFunc("POST /api/v1/compute/preview", compute.HandlePreview)
		r.HandleFunc("GET /api/v1/compute/instances", compute.HandleListInstances)
		r.HandleFunc("POST /api/v1/compute/instances", compute.HandleRequest)
		r.HandleFunc("GET /api/v1/compute/instances/{id}", compute.HandleGetInstance)
		r.HandleFunc("POST /api/v1/compute/instances/{id}/release", compute.HandleRelease)
		r.HandleFunc("POST /api/v1/compute/instances/{id}/renewal", compute.HandleRenewal)
		r.HandleFunc("GET /api/v1/compute/receipts/spend/{key}", compute.HandleSpendReceipt)
		r.HandleFunc("GET /api/v1/compute/receipts/release/{key}", compute.HandleDestroyReceipt)
		r.HandleFunc("GET /api/v1/compute/receipts/renewal/{key}", compute.HandleRenewalReceipt)
	}
	r.HandleFunc("GET /api/v1/metrics/devices", deviceGraph.HandleGetDeviceGraph)
	// Remote machine selection uses the REST query form so the node id can
	// remain a transport concern of the system-monitor API. Local metrics still
	// use the canonical Connect route mounted above.
	r.HandleFunc("GET /api/v1/metrics/current", metrics.HandleGetCurrentMetrics)
	// Explicit GET aliases let the UI carry a Bridge node id in query params.
	// Local reads continue using their canonical typed Connect operations.
	r.HandleFunc("GET /api/v1/metrics/detailed", metrics.HandleGetDetailedMetrics)
	r.HandleFunc("GET /api/v1/metrics/processes", metrics.HandleGetProcessMonitor)
	r.HandleFunc("GET /api/v1/metrics/infrastructure", metrics.HandleGetInfrastructureMonitor)
	r.HandleFunc("GET /api/v1/metrics/disk/details", metrics.HandleGetDiskDetail)
	r.HandleFunc("GET /api/v1/metrics/pressure", metrics.HandleGetPressureSnapshot)
	// Documented in docs/reference/api-endpoints.md and implemented by
	// HandleGetMetricsTimeline, but never mounted — the endpoint 404'd while
	// the handler sat unreachable. The typed Connect route stays canonical.
	r.HandleFunc("GET /api/v1/metrics/timeline", metrics.HandleGetMetricsTimeline)
	r.HandleFunc("GET /api/v1/metrics/disk/read-activity", metrics.HandleGetDiskReadActivity)
	r.HandleFunc("GET /api/v1/forensics/processes", metrics.HandleGetProcessTimeline)
	r.HandleFunc("GET /api/v1/forensics/process-samples", metrics.HandleGetProcessSamples)
	r.HandleFunc("GET /api/v1/forensics/gpu", metrics.HandleGetGPUHistory)
	r.HandleFunc("GET /api/v1/forensics/pressure", metrics.HandleGetPressureHistory)

	// Crash-forensics + logs surfaces (plain JSON; see forensics.go header).
	r.HandleFunc("GET /api/v1/forensics/pstore", forensicsH.Pstore)
	r.HandleFunc("GET /api/v1/forensics/boot-history", forensicsH.BootHistory)
	r.HandleFunc("GET /api/v1/forensics/mce", forensicsH.MCE)
	r.HandleFunc("GET /api/v1/forensics/summary", forensicsH.Summary)
	r.HandleFunc("GET /api/v1/logs", logsH.Logs)
	r.HandleFunc("GET /api/v1/logs/units", logsH.Units)
	r.HandleFunc("GET /api/v1/logs/boots", logsH.Boots)

	// Disk-pressure operator surface: current usage, the configured threshold,
	// and every violation the evaluation loop has recorded.
	r.HandleFunc("GET /api/v1/disk-pressure", diskPressure.Handle)

	// REST aliases used by the dashboard for script discovery and execution.
	// The typed Connect routes above remain the canonical CLI contract.
	r.HandleFunc("GET /api/v1/investigations/scripts", investigation.HandleListScripts)
	r.HandleFunc("GET /api/v1/investigations/scripts/{id}", investigation.HandleGetScript)
	r.HandleFunc("PUT /api/v1/investigations/scripts/{id}", investigation.HandleUpdateScript)
	r.HandleFunc("POST /api/v1/investigations/scripts/{id}/execute", investigation.HandleExecuteScript)
	r.HandleFunc("GET /api/v1/investigations/runs", investigation.HandleListRuns)
	r.HandleFunc("GET /api/v1/investigations/runs/{id}", investigation.HandleGetRun)
	r.HandleFunc("POST /api/v1/investigations/runs/prune", investigation.HandlePruneRuns)

	return r
}

func mountConnectRoutes(r *http.ServeMux, health *handlers.HealthHandler, metrics *handlers.MetricsHandler, report *handlers.ReportHandler, settings *handlers.SettingsHandler, capacity *handlers.CapacityHandler, maintenance *handlers.MaintenanceHandler, investigation *handlers.InvestigationHandler, deviceGraph *handlers.DeviceGraphHandler, alerts *handlers.AlertsHandler, forensics *handlers.ForensicsHandler, logs *handlers.LogsHandler) {
	healthPath, healthHandler := healthconnect.NewHealthServiceHandler(health)
	r.Handle(healthPath, healthHandler)
	metricsPath, metricsHandler := metricsconnect.NewMetricsServiceHandler(metrics)
	r.Handle(metricsPath, metricsHandler)
	reportsPath, reportsHandler := reportsconnect.NewReportsServiceHandler(report)
	r.Handle(reportsPath, reportsHandler)
	settingsPath, settingsHandler := settingsconnect.NewSettingsServiceHandler(settings)
	r.Handle(settingsPath, settingsHandler)
	capacityPath, capacityHandler := capacityconnect.NewCapacityServiceHandler(capacity)
	r.Handle(capacityPath, capacityHandler)
	maintenancePath, maintenanceHandler := maintenanceconnect.NewMaintenanceServiceHandler(maintenance)
	r.Handle(maintenancePath, maintenanceHandler)
	investigationsPath, investigationsHandler := investigationsconnect.NewInvestigationsServiceHandler(investigation)
	r.Handle(investigationsPath, investigationsHandler)
	scriptsPath, scriptsHandler := scriptsconnect.NewScriptsServiceHandler(investigation)
	r.Handle(scriptsPath, scriptsHandler)
	deviceGraphPath, deviceGraphHandler := devicegraphconnect.NewDeviceGraphServiceHandler(deviceGraph)
	r.Handle(deviceGraphPath, deviceGraphHandler)
	if alerts != nil {
		alertsPath, alertsHandler := alertsconnect.NewAlertsServiceHandler(alerts)
		r.Handle(alertsPath, alertsHandler)
	}
	if logs != nil {
		logsPath, logsHandler := logsconnect.NewLogsServiceHandler(logs)
		r.Handle(logsPath, logsHandler)
	}
	if forensics != nil {
		forensicsPath, forensicsHandler := forensicsconnect.NewForensicsServiceHandler(forensics)
		r.Handle(forensicsPath, forensicsHandler)
	}
}

func mountDebugRoutes(cfg *config.Config, r *http.ServeMux) {
	if cfg == nil || cfg.IsProduction() {
		return
	}

	r.HandleFunc("GET /debug/pprof/", pprof.Index)
	r.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	r.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	r.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	r.HandleFunc("POST /debug/pprof/symbol", pprof.Symbol)
	r.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
}
