package deployments

import (
	"context"
	"fmt"
)

// applySigningConfig applies the provided signing configuration to scenario-to-desktop.
func (o *Orchestrator) applySigningConfig(ctx context.Context, scenarioName string, config map[string]interface{}) error {
	desktopClient, err := NewDesktopPackagerClient(o.log)
	if err != nil {
		return fmt.Errorf("scenario-to-desktop unavailable: %w", err)
	}
	return desktopClient.SetSigningConfig(ctx, scenarioName, config)
}

// checkSigningReadiness checks if signing is configured for the scenario.
func (o *Orchestrator) checkSigningReadiness(ctx context.Context, scenarioName string) []string {
	var warnings []string

	desktopClient, err := NewDesktopPackagerClient(o.log)
	if err != nil {
		o.log("error", map[string]interface{}{
			"msg":   "could not check signing readiness - scenario-to-desktop unavailable",
			"error": err.Error(),
		})
		return []string{fmt.Sprintf("signing readiness unavailable: %v", err)}
	}

	readiness, err := desktopClient.CheckSigningReadiness(ctx, scenarioName)
	if err != nil {
		o.log("error", map[string]interface{}{
			"msg":      "signing readiness check failed",
			"scenario": scenarioName,
			"error":    err.Error(),
		})
		return []string{fmt.Sprintf("signing readiness unavailable: %v", err)}
	}
	if readiness == nil {
		return []string{"signing readiness returned no result"}
	}

	if !readiness.Ready {
		if len(readiness.Issues) > 0 {
			warnings = append(warnings, readiness.Issues...)
		} else {
			warnings = append(warnings, "Code signing not configured - installers will be unsigned")
		}
		for platform, status := range readiness.Platforms {
			if !status.Ready && status.Reason != "" {
				warnings = append(warnings, fmt.Sprintf("%s: %s", platform, status.Reason))
			}
		}
	}

	return warnings
}
