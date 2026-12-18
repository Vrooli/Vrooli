package strategy

// Adapter requirements are shared by the declarative capability report and
// individual flow operations. Checking a method set never calls the device.
func implements[T any](s Strategy) bool {
	_, ok := s.(T)
	return ok
}

type capabilityContract struct {
	capability string
	required   string
	supports   func(Strategy) bool
	proof      string
}

var contracts = []capabilityContract{
	{CapInput, "InputActuator", implements[InputActuator], "actuate-interface"},
	{CapScreenshot, "Observer", implements[Observer], "observe-interface"},
	{CapAppLifecycle, "AppLifecycle", implements[AppLifecycle], ""},
	{CapPermissions, "AppLifecycle", implements[AppLifecycle], ""},
	{CapClipboard, "InputActuator", implements[InputActuator], ""},
	{CapNetworkControl, "InputActuator", implements[InputActuator], ""},
	{CapOrientation, "InputActuator, StateReader and StateRestorer", func(s Strategy) bool {
		return implements[InputActuator](s) && implements[StateReader](s) && implements[StateRestorer](s)
	}, ""},
	{CapScreenControl, "ScreenController or InputActuator, and StateReader", func(s Strategy) bool {
		return implements[StateReader](s) && (implements[ScreenController](s) || implements[InputActuator](s))
	}, ""},
	{CapSemanticTree, "SemanticObserver or SemanticResolver", func(s Strategy) bool { return implements[SemanticObserver](s) || implements[SemanticResolver](s) }, ""},
	{CapDeviceRestart, "DeviceRestarter", implements[DeviceRestarter], ""},
	{CapWirelessDebugging, "WirelessDebuggingController", implements[WirelessDebuggingController], ""},
	{CapWebViewAttach, "WebViewController", implements[WebViewController], ""},
	{CapScreenRecording, "SessionRecorder", implements[SessionRecorder], ""},
	{CapNativeRecording, "SessionRecorder", implements[SessionRecorder], ""},
	{CapRecordingAudio, "AudioSessionRecorder", implements[AudioSessionRecorder], ""},
	{CapControllerState, "StatefulController and ControllerProfileProvider", func(s Strategy) bool {
		return implements[StatefulController](s) && implements[ControllerProfileProvider](s)
	}, ""},
	{CapReverseTCP, "ReverseTCPForwarder and ReverseTCPRemover", func(s Strategy) bool { return implements[ReverseTCPForwarder](s) && implements[ReverseTCPRemover](s) }, ""},
	{CapDeviceLogs, "ApplicationLogReader or InputActuator", func(s Strategy) bool { return implements[ApplicationLogReader](s) || implements[InputActuator](s) }, ""},
	{CapProperty, "PropertyActuator", implements[PropertyActuator], "property"},
	{CapSensor, "SensorReader", implements[SensorReader], "sensor"},
	{CapMedia, "MediaController", implements[MediaController], "media"},
	{CapPairing, "Pairer", implements[Pairer], "pairing"},
}

var contractFor = func() map[string]capabilityContract {
	result := make(map[string]capabilityContract, len(contracts))
	for _, contract := range contracts {
		result[contract.capability] = contract
	}
	return result
}()
