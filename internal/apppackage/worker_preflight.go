package apppackage

import (
	"context"
	"runtime"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/privilegebroker"
)

// WindowsReleaseWorkerPreflight queries the developer-only prerequisites for
// the native Windows desktop release qualification worker. It never activates
// a feature, downloads anything, starts an OS process other than read-only
// system queries, starts a Sandbox session, elevates, or restarts the host.
func WindowsReleaseWorkerPreflight(ctx context.Context, cli string) (hostreq.WindowsReleaseWorkerPlan, error) {
	if err := ctx.Err(); err != nil {
		return hostreq.WindowsReleaseWorkerPlan{}, err
	}
	facts, err := collectWindowsReleaseWorkerFacts(ctx, cli)
	if err != nil {
		return hostreq.WindowsReleaseWorkerPlan{}, err
	}
	broker := privilegebroker.Inspect()
	facts.BrokerSupported = runtime.GOOS == "windows" && broker.Supported
	facts.BrokerReason = broker.Reason
	return hostreq.EvaluateWindowsReleaseWorkerPlan(facts), nil
}

// parseWindowsSandboxFeatureQuery interprets only the fixed read-only DISM
// feature query. Any refusal, timeout, or unrecognized output stays unknown and
// is never downgraded to missing.
func parseWindowsSandboxFeatureQuery(exitCode int, output string) (hostreq.WindowsSandboxFeatureState, string) {
	if exitCode != 0 {
		if exitCode == 740 {
			return hostreq.WindowsSandboxFeatureUnknown, "the read-only DISM feature query requires elevation; preflight never elevates, so feature state is unknown"
		}
		return hostreq.WindowsSandboxFeatureUnknown, "the read-only DISM feature query did not succeed; feature state is unknown"
	}
	output = strings.ReplaceAll(output, "\x00", "")
	for _, raw := range strings.Split(output, "\n") {
		parts := strings.SplitN(strings.TrimSpace(raw), ":", 2)
		if len(parts) != 2 || !strings.EqualFold(strings.TrimSpace(parts[0]), "state") {
			continue
		}
		switch strings.Join(strings.Fields(strings.ToLower(parts[1])), " ") {
		case "enabled":
			return hostreq.WindowsSandboxFeatureEnabled, ""
		case "disabled":
			return hostreq.WindowsSandboxFeatureDisabled, ""
		case "enable pending":
			return hostreq.WindowsSandboxFeatureEnablePending, ""
		case "disable pending":
			return hostreq.WindowsSandboxFeatureDisablePending, ""
		case "disabled with payload removed":
			return hostreq.WindowsSandboxFeaturePayloadRemoved, ""
		default:
			return hostreq.WindowsSandboxFeatureUnknown, "the read-only DISM query returned an unrecognized feature state; feature state is unknown"
		}
	}
	return hostreq.WindowsSandboxFeatureUnknown, "the read-only DISM query returned no recognized feature state; feature state is unknown"
}
