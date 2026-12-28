import Capacitor
import SwiftUI

@main
struct MobileApp: App {
    var body: some Scene {
        WindowGroup { WebBundle().ignoresSafeArea() }
    }
}

// Capacitor serves the packaged public directory and owns plugin dispatch.
struct WebBundle: UIViewControllerRepresentable {
    func makeUIViewController(context: Context) -> CAPBridgeViewController {
        CAPBridgeViewController()
    }

    func updateUIViewController(_ controller: CAPBridgeViewController, context: Context) {}
}
