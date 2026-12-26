package nodestate

// Bootstrap and updates must recognize exactly the same managed Mac app.
const (
	BridgeAppName       = "Vrooli Bridge.app"
	BridgeAppManifest   = "Contents/Info.plist"
	BridgeAppExecutable = "Contents/MacOS/" + AgentServiceName
)

// Give macOS a named owner for Local Network permission. The controller
// daemon and the desktop companion have independent identities. The daemon
// never requests screen capture or Accessibility permission.
const BridgeAppInfo = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>vrooli-bridge-agent</string>
<key>CFBundleIdentifier</key><string>` + BridgeAppID + `</string>
<key>CFBundleName</key><string>Vrooli Bridge</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>1.0</string>
<key>CFBundleVersion</key><string>1</string>
<key>LSUIElement</key><true/>
<key>NSLocalNetworkUsageDescription</key><string>Connect this Mac to your paired Vrooli workspace on the local network.</string>
</dict></plist>
`
