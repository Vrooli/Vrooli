# Use Web Console on a phone

On the host computer, open **Settings → Remote access** or expand **Remote access** in **Settings → Integrations**. Existing links to `/settings/phone` still work. Keep this computer awake.

1. Choose **Connect my phone**. Connect your Cloudflare account in Tunnel Manager and save a domain you own. Saving creates a disabled address on this computer’s Web Console port.
2. Create a self-hosted Cloudflare Access application for that exact address. Restrict it to the intended accounts. Leave the route off while you check protection.
3. Review the reported rules before confirming. A group rule may allow several people. Verify its membership in Cloudflare. Anyone admitted can run commands and access files with the permissions Web Console grants them.
4. Choose one hour, eight hours, a day, a custom local time or **Never ends**. The last choice stays on until you stop it. Choose **Open protected website** or **Allow until I stop access** to start.
5. Turn Wi-Fi off on the phone, scan the code, sign in and check your work. The QR contains only the verified HTTPS origin. To use an existing private HTTPS address on Wi-Fi, enter it directly on a phone that trusts its certificate.
6. Use **Edit expiry** to change the deadline or **Stop access → Stop now** to close the route. If cleanup is pending, treat the address as reachable until removal is confirmed. Retry cleanup from this computer.

### When Web Console changes ports

After a desktop restart, choose **Connect my phone**. If the saved port differs from the current one, review both numbers and the address. Choose **Update saved port** to save the new destination. This keeps access off. Check the policy again before enabling. If the address or port changes while you review it, refresh and review the new details. Active or closing sessions must finish first.

### How sharing is checked

The same-origin `/api/v1/phone-access` adapter requires a verified local human. It checks the scenario, live UI port, HTTPS address, Access binding and audited policy. An enable or edit must match the reviewed settings. The QR also requires a matching owned lease and an outside sign-in check. A failed check hides the QR. If the active lease changes during an expiry edit or stop confirmation, reopen the action for the new lease. Closing an owned lease stays available even when the protection check fails. For a route controlled elsewhere, use Tunnel Manager.

### When the phone cannot open a terminal

A successful Cloudflare login alone does not grant control of this computer. The verified Cloudflare subject must already have a [Web Console owner binding](../../../../docs/concepts/AUTHORIZATION.md) with `web-console:write`. This is a deployment decision. The address wizard cannot grant it. A missing or expired proof, wrong Access audience, changed UI port or unavailable manager prevents remote attachment.

Web Console checks the live grant before accepting Cloudflare WebSockets and the conversation event stream. It tracks the viewer independently from the terminal. **Stop now** disconnects the viewers for that lease, including when provider cleanup fails. Their connections cannot reopen using the stopped lease. Expiry closes the streams at the earlier of the known lease and identity deadlines. A stop in Tunnel Manager is detected on the next grant check, normally within two seconds. A manager check has a two-second timeout and fails closed. These checks leave the running terminal, local connections and other applications alone. Commands already started on the host can continue.

Direct desktop releases still embed Tunnel Manager. The optional installation and restart journey, other providers and login startup controls are outside this release. An ingress check cannot attest that a phone signed in or that a Cloudflare group contains only one person.

## If a Home Screen icon opens a browser

On iPhone, open the final app address in Safari after sign-in. Choose Share → Add to Home Screen and leave Open as Web App enabled if shown. Launch from the new icon. A previously saved browser shortcut may need replacing. Check whether the address bar appears only during sign-in or persists inside the app.

Keep the status bar style at default. Translucent mode can blur navigation even with safe-area padding. Keep both capability tags enabled. A protected local manifest needs crossorigin="use-credentials" so the gateway receives the session cookie. Check that the authenticated manifest response is JSON and the final app URL remains inside its scope. Brand Manager checks the source files. It cannot inspect the saved icon or the phone's installation choices.

## Packaging

For Android and iOS web projects set the build request's distribution parameter to google-play or apple-store respectively, or explicitly to sideload for direct delivery. Omission selects the platform store. Generate separate projects for each destination. APK and AAB from a single project share a policy. Keep the vrooli-distribution meta marker in the web entry point. The generators stamp the copied entry point. Desktop uses the bundle distribution and preload bridge.

Store builds omit the phone setup and web checkout controls. Store management links open the provider's subscription settings. They do not initiate native purchases. Direct builds can compare plans in Settings and complete checkout on the website. UI policy never grants API permissions.

### Desktop build checks

Use the generated profile ID (usually `profile-…`) returned by Deployment Manager, rather than the scenario slug or profile name. Use `deployment-manager deploy-desktop --commit <sha> --profile <profile-id> --distribution direct --dry-run` to preview the profile. The command-local dry run still requires deployment authority and checks release approvals for the supplied commit. Profile listing separately requires a reader identity. Direct Web Console packaging requires the analyzer to include both Tunnel Manager services. For other profiles that declare the same embedded dependency, add `--bundle-tunnel-manager` to require both services. This flag verifies the dependency and does not edit the scenario.

For a Microsoft Store build, use `--distribution microsoft-store --platforms win`. For a Mac App Store build, use `--distribution apple-store --platforms mac`. The distribution option controls bundled features. It does not sign, submit, or purchase anything. Check the generated bundle manifest and preload channel before signing.

Run `go test . -run '^TestPhone'` in scenarios/web-console/api to replay desktop discovery without the development CLI and exercise the temporary access lifecycle. The tests use local ports, synthetic provider identities and real WebSocket and event-stream connections. They cover allowed reconnect, an unbound account, an expired lease, local and manager stop, failed cleanup and continued local terminal use.
