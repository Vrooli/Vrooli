package api

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/maintenance"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	handlersSystemWarning = "warning"
)

func (a *App) ListResources(w http.ResponseWriter, r *http.Request) {
	report, err := a.Resources.LastKnownStatuses(r.Context())
	if err != nil {
		a.logError("Resource list request failed", err, logx.AttrOperation, "list_resources")
		respondError(w, newAPIError(http.StatusInternalServerError, "resource_list_failed", "failed to list resources", err))
		return
	}
	payload := map[string]any{"resources": report.Items}
	if len(report.Failures) > 0 {
		payload["discovery_failures"] = report.Failures
	}
	a.logInfo("Resource list request completed", "count", len(report.Items), "discovery_failures", len(report.Failures))
	respondSuccess(w, http.StatusOK, payload)
}

func (a *App) HandleLifecycle(w http.ResponseWriter, r *http.Request) {
	action := mux.Vars(r)["action"]
	if err := a.Project.RunProjectPhase(action, nil); err != nil {
		a.logError("Project lifecycle request failed", err, logx.AttrAction, action)
		respondError(w, err)
		return
	}
	a.logInfo("Project lifecycle request completed", logx.AttrAction, action)
	respondSuccess(w, http.StatusOK, lifecycleActionData{Action: action, Message: "completed"})
}

func (a *App) ProcessMetricsHandler(w http.ResponseWriter, r *http.Request) {
	metrics := a.getEnhancedProcessMetrics()
	metrics["status"] = scenarioruntime.HealthStatusHealthy
	if zombies, ok := metrics["zombie_processes"].(int); ok && zombies > 5 {
		metrics["status"] = handlersSystemWarning
	}
	if orphans, ok := metrics["orphan_processes"].(int); ok && orphans > 3 {
		metrics["status"] = handlersSystemWarning
	}
	a.logInfo("Process metrics request completed", logx.AttrStatus, metrics["status"])
	respondSuccess(w, http.StatusOK, metrics)
}

// HealthCheck says whether this API can serve. What other programs on the
// computer leave behind (dead children, processes without an owner) makes it
// "degraded" at most: callers read 503 as "the control plane is gone", and stop
// and start it. 503 means that it cannot do its work: its own folder is gone.
func (a *App) HealthCheck(w http.ResponseWriter, r *http.Request) {
	healthSnapshot := a.collectProcessHealthSnapshot()
	overallStatus, status := scenarioruntime.HealthStatusHealthy, http.StatusOK
	switch healthSnapshot.OverallStatus {
	case scenarioruntime.HealthStatusHealthy, maintenance.ProcessHealthNormal:
	default:
		overallStatus = "degraded"
	}
	// It still answers: starting the same program again would read no more.
	records := "ok"
	if err := a.checkRecords(r.Context()); err != nil {
		overallStatus, records = "degraded", err.Error()
	}
	if _, err := os.Stat(a.Root); err != nil {
		overallStatus, status = "unhealthy", http.StatusServiceUnavailable
	}
	if overallStatus != scenarioruntime.HealthStatusHealthy {
		a.logWarn("Health check degraded", logx.AttrStatus, overallStatus, "http_status", status, "records", records,
			"zombie_count", healthSnapshot.ZombieCount, "zombie_status", healthSnapshot.ZombieStatus,
			"orphan_count", healthSnapshot.OrphanCount, "orphan_status", healthSnapshot.OrphanStatus)
	}
	respondJSON(w, status, map[string]interface{}{
		"status":      overallStatus,
		"version":     "1.0.0",
		"vrooli_root": a.Root,
		"apps_dir":    a.AppsDir,
		"records":     records,
		"system": map[string]interface{}{
			"zombie_processes": healthSnapshot.ZombieCount,
			"zombie_status":    healthSnapshot.ZombieStatus,
			"orphan_processes": healthSnapshot.OrphanCount,
			"orphan_status":    healthSnapshot.OrphanStatus,
			"process_health":   healthSnapshot.OverallStatus,
		},
	})
}

// checkRecords is about the file, not about who asks: a caller that goes away
// must not make it look unreadable.
func (a *App) checkRecords(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return scenarioruntime.CheckReadable(ctx, a.Home)
}
