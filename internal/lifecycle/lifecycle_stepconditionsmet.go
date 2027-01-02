package lifecycle

import (
	"github.com/vrooli/vrooli/internal/scenario"
)

func stepConditionsMet(item scenario.Scenario, condition *scenario.Condition, env map[string]string) (bool, string, error) {
	return stepConditionsMetWithDeps(item, condition, env, defaultHostProbeDeps())
}
