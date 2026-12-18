package lifecycle

func undefinedPhaseResult(scenarioName, phaseName string) PhaseResult {
	return PhaseResult{
		Scenario: scenarioName,
		Phase:    phaseName,
		Status:   PhaseExecutionUndefined,
	}
}
