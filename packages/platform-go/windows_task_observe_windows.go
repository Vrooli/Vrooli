//go:build windows

package platform

// ObserveWindowsTask reports a named Task Scheduler task's registration,
// enabled, running, and definition-match state. A missing task is not an error.
func ObserveWindowsTask(name, expectedDefinition string) (WindowsTaskObservation, error) {
	snapshot, err := WindowsTaskStatus(name)
	if err != nil {
		if taskNativeErrorMissing(err) {
			return WindowsTaskObservation{}, nil
		}
		return WindowsTaskObservation{}, err
	}
	observation := WindowsTaskObservation{
		Registered: true,
		Enabled:    snapshot.Enabled,
		Running:    snapshot.State == windowsTaskRunning,
	}
	if expectedDefinition != "" {
		if expected, expectedErr := parseWindowsTaskDefinition(expectedDefinition); expectedErr == nil {
			if observed, observedErr := parseWindowsTaskDefinition(snapshot.XML); observedErr == nil {
				observation.DefinitionMatches = windowsTaskDefinitionsMatch(observed, expected)
			}
		}
	}
	return observation, nil
}
