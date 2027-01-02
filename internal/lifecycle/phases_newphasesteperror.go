package lifecycle

func newPhaseStepError(scenarioName, phaseName, stepName, logPath string, err error) error {
	return &PhaseStepError{
		Scenario: scenarioName,
		Phase:    phaseName,
		Step:     stepName,
		LogPath:  logPath,
		Exit:     extractExitCode(err),
		Err:      err,
	}
}
