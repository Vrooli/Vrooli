# Use Web Console on a phone

Open Settings → Use on your phone on the computer running Web Console. Use an existing protected HTTPS address first. On a private network the phone must already trust the certificate and reach the address. Otherwise follow the Tunnel Manager link to configure your domain and Cloudflare Access. Restrict access to the intended accounts before sharing. A configured Access application alone cannot tell you who its policies admit.

Scan the QR code, sign in on your phone, and use the installation guide. The code contains the origin only. Keep the computer awake. A temporary one-hour route can be stopped early from Settings. Saving a new domain alone does not enable that route.

## If a Home Screen icon opens a browser

On iPhone, open the final app address in Safari after sign-in. Choose Share → Add to Home Screen and leave Open as Web App enabled if shown. Launch from the new icon. A previously saved browser shortcut may need replacing. Check whether the address bar appears only during sign-in or persists inside the app.

Keep the status bar style at default. Translucent mode can blur navigation even with safe-area padding. Keep both capability tags enabled. A protected local manifest needs crossorigin="use-credentials" so the gateway receives the session cookie. Check that the authenticated manifest response is JSON and the final app URL remains inside its scope. Brand Manager checks the source files. It cannot inspect the saved icon or the phone's installation choices.

## Packaging

For Android and iOS web projects set the build request's distribution parameter to google-play or apple-store respectively, or explicitly to sideload for direct delivery. Omission selects the platform store. Generate separate projects for each destination. APK and AAB from a single project share a policy. Keep the vrooli-distribution meta marker in the web entry point. The generators stamp the copied entry point. Desktop uses the bundle distribution and preload bridge.

Store builds omit the phone setup and web checkout controls. Store management links open the provider's subscription settings. They do not initiate native purchases. Direct builds can compare plans in Settings and complete checkout on the website. UI policy never grants API permissions.

### Desktop build checks

Use the generated profile ID (usually `profile-…`) returned by Deployment Manager, rather than the scenario slug or profile name. Use `deployment-manager deploy-desktop --commit <sha> --profile <profile-id> --distribution direct --dry-run` to preview the profile. The command-local dry run still requires deployment authority and checks release approvals for the supplied commit. Profile listing separately requires a reader identity. Direct Web Console packaging requires the analyzer to include both Tunnel Manager services. For other profiles that declare the same embedded dependency, add `--bundle-tunnel-manager` to require both services. This flag verifies the dependency and does not edit the scenario.

For a Microsoft Store build, use `--distribution microsoft-store --platforms win`. For a Mac App Store build, use `--distribution apple-store --platforms mac`. The distribution option controls bundled features. It does not sign, submit, or purchase anything. Check the generated bundle manifest and preload channel before signing.

Run `go test . -run '^TestPhone'` in scenarios/web-console/api to replay desktop discovery without the development CLI and exercise the temporary access lifecycle. The fixture uses local ports and synthetic account data.
