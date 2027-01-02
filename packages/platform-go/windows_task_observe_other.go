//go:build !windows

package platform

// ObserveWindowsTask is unavailable outside Windows.
func ObserveWindowsTask(string, string) (WindowsTaskObservation, error) {
	return WindowsTaskObservation{}, ErrUnsupported
}
