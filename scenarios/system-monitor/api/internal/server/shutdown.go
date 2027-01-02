package server

import (
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services"
)

func waitForShutdown(monitorSvc *services.MonitorService, investigationSvc *services.InvestigationService, retention *services.RetentionScheduler, thresholds *services.ThresholdScheduler, weeklyReports *services.WeeklyReportScheduler, alertEvaluator *services.AlertEvaluator, alertSvc *services.AlertService, srv *http.Server, repo io.Closer, logger logx.Logger) {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down server...")

	if retention != nil {
		retention.Stop()
	}
	if thresholds != nil {
		thresholds.Stop()
	}
	if weeklyReports != nil {
		weeklyReports.Stop()
	}
	if alertEvaluator != nil {
		alertEvaluator.Stop()
	}
	if alertSvc != nil {
		alertSvc.StopNotificationOutbox()
	}
	investigationSvc.Shutdown()
	monitorSvc.Stop()

	if err := srv.Close(); err != nil {
		logger.Error("Error closing server", "error", err)
	}

	if repo != nil {
		if err := repo.Close(); err != nil {
			logger.Error("Error closing repository", "error", err)
		}
	}

	logger.Info("Server shutdown complete")
}
