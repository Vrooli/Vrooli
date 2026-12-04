package strategy

// verifyDeclaredInterfaces catches a class of capability lies that the
// executor would otherwise discover only after a caller selected the route.
// It is structural only: it must not call an operation or probe a target.
func verifyDeclaredInterfaces(s Strategy, d Declaration) []string {
	available := func(name string) bool { return d.Capabilities[name].Status == StatusAvailable }
	var failures []string
	if available(CapAppLifecycle) {
		if _, ok := s.(AppLifecycle); !ok {
			failures = append(failures, "app-lifecycle: declared capability without AppLifecycle")
		}
	}
	if available(CapPermissions) {
		if _, ok := s.(AppLifecycle); !ok {
			failures = append(failures, "permissions: declared capability without AppLifecycle")
		}
	}
	if available(CapSemanticTree) {
		_, observer := s.(SemanticObserver)
		_, resolver := s.(SemanticResolver)
		if !observer && !resolver {
			failures = append(failures, "semantic-tree: declared capability without SemanticObserver or SemanticResolver")
		}
	}
	if available(CapDeviceRestart) {
		if _, ok := s.(DeviceRestarter); !ok {
			failures = append(failures, "device-restart: declared capability without DeviceRestarter")
		}
	}
	if available(CapWirelessDebugging) {
		if _, ok := s.(WirelessDebuggingController); !ok {
			failures = append(failures, "wireless-debugging: declared capability without WirelessDebuggingController")
		}
	}
	if available(CapWebViewAttach) {
		_, transactional := s.(WebViewTransactionalAttacher)
		_, legacy := s.(WebViewAttacher)
		if !transactional && !legacy {
			failures = append(failures, "webview-attach: declared capability without a WebView attacher")
		}
	}
	if available(CapScreenRecording) || available(CapNativeRecording) {
		if _, ok := s.(SessionRecorder); !ok {
			failures = append(failures, "screen-recording: declared capability without SessionRecorder")
		}
	}
	if available(CapRecordingAudio) {
		if _, ok := s.(AudioSessionRecorder); !ok {
			failures = append(failures, "recording-audio: declared capability without AudioSessionRecorder")
		}
	}
	if available(CapControllerState) {
		if _, ok := s.(StatefulController); !ok {
			failures = append(failures, "controller-state: declared capability without StatefulController")
		}
	}
	if available(CapReverseTCP) {
		if _, ok := s.(ReverseTCPForwarder); !ok {
			failures = append(failures, "reverse-tcp: declared capability without ReverseTCPForwarder")
		}
		if _, ok := s.(ReverseTCPRemover); !ok {
			failures = append(failures, "reverse-tcp: declared capability without ReverseTCPRemover")
		}
	}
	if available(CapDeviceLogs) {
		if _, ok := s.(ApplicationLogReader); !ok {
			failures = append(failures, "device-logs: declared capability without ApplicationLogReader")
		}
	}
	return failures
}
