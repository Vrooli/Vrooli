package control

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

var routeCaptureFlags = []cliapp.Flag{
	{Name: "route-decision", Description: "benchmark route decision_id to bind and capture automatically"},
	{Name: "route-metric", Description: "observed benchmark primary metric for a route-bound run"},
	{Name: "route-note", Description: "bounded note stored with the automatic route outcome"},
}

func parseRouteCapture(ctx cliapp.RunContext) (map[string]any, error) {
	decision := strings.TrimSpace(ctx.Flag("route-decision"))
	metricRaw := strings.TrimSpace(ctx.Flag("route-metric"))
	note := strings.TrimSpace(ctx.Flag("route-note"))
	if decision == "" {
		if metricRaw != "" || note != "" {
			return nil, fmt.Errorf("--route-decision is required with --route-metric or --route-note")
		}
		return nil, nil
	}
	route := map[string]any{"decision_id": decision}
	if metricRaw != "" {
		metric, err := strconv.ParseFloat(metricRaw, 64)
		if err != nil || math.IsNaN(metric) || math.IsInf(metric, 0) {
			return nil, fmt.Errorf("--route-metric must be a finite number")
		}
		route["metric"] = metric
	}
	if note != "" {
		route["note"] = note
	}
	return route, nil
}
