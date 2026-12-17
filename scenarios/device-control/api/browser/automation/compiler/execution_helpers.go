package compiler

import basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"

// executionSettingsToContext converts NodeExecutionSettings to a context map.
func executionSettingsToContext(settings *basworkflows.NodeExecutionSettings) map[string]any {
	if settings == nil {
		return nil
	}

	ctx := make(map[string]any)

	if settings.TimeoutMs != nil {
		ctx["timeoutMs"] = int(*settings.TimeoutMs)
	}
	// wait_after_ms is deliberately not carried. Nothing in the executor or the
	// driver has ever applied it, so round-tripping it here only made a setting
	// that does nothing look supported. See NodeExecutionSettings in
	// workflows/definition.proto.
	if settings.ContinueOnError != nil {
		ctx["continueOnError"] = *settings.ContinueOnError
	}

	if settings.Resilience != nil {
		res := make(map[string]any)
		if settings.Resilience.MaxAttempts != nil {
			res["maxAttempts"] = int(*settings.Resilience.MaxAttempts)
		}
		if settings.Resilience.DelayMs != nil {
			res["delayMs"] = int(*settings.Resilience.DelayMs)
		}
		if settings.Resilience.BackoffFactor != nil {
			res["backoffFactor"] = *settings.Resilience.BackoffFactor
		}
		if settings.Resilience.PreconditionSelector != nil {
			res["preconditionSelector"] = *settings.Resilience.PreconditionSelector
		}
		if settings.Resilience.PreconditionTimeoutMs != nil {
			res["preconditionTimeoutMs"] = int(*settings.Resilience.PreconditionTimeoutMs)
		}
		if settings.Resilience.SuccessSelector != nil {
			res["successSelector"] = *settings.Resilience.SuccessSelector
		}
		if settings.Resilience.SuccessTimeoutMs != nil {
			res["successTimeoutMs"] = int(*settings.Resilience.SuccessTimeoutMs)
		}

		if len(res) > 0 {
			ctx["resilience"] = res
		}
	}

	if len(ctx) == 0 {
		return nil
	}
	return ctx
}
