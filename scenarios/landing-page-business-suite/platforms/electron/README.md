# Silent Founder OS desktop client

The Linux x64 AppImage opens [vrooli.com](https://vrooli.com). This is the LPBS external-server desktop profile. The website provides the UI, account session, business data and backend. Users need internet access and the hosted product must be healthy. The installer has no local database, admin credentials or offline workspace. Changes to the live site can change a user's experience without replacing the installer.

## What runs

Electron starts `dist/website.js`, compiled from `src/website.ts`. The main window accepts only the site's exact HTTPS origin and uses a sandboxed renderer without a Node or IPC bridge. Links that leave the site require restarting the step in a browser. The native prompt opens only the reviewed site after confirmation. The original generator's proxy entry and preload files are excluded from the build.

`src/connection.html` ships with the installer. When disconnected, the window explains how to reconnect. It distinguishes an unreachable network, an unavailable service, an untrusted redirect or certificate, and a 15 second connection timeout. Choose **Try again** to reconnect, or press Ctrl+R. The site controls in-app failures once loaded.

## Verification

Use the checked-in lockfile and test without contacting production.

```bash
npm ci
npm run test:website
```

The tests exercise the compiled entry with an in-memory Electron fixture. They cover the packaged entry, sandbox, navigation rules, retry and smoke results. A real `--smoke-test` contacts the production website. Run it only when that contact is intended. It reports success when the trusted page finishes loading. Login, business data and billing still need separate journey checks. An offline window alone never counts as smoke success.

For an isolated launch, use a fresh home, no network, Xvfb and a private IPC namespace. Confirm that a normal launch shows recovery and that smoke exits nonzero. To exercise the actual client without a live service, intercept requests in a test-only Chromium session and serve the pinned UI output under the expected origin. Keep test origins, development ports and session credentials out of the installer.

## Release inputs

Use Deployment Manager's candidate path and a reviewed source commit containing the production cloud manifest, frozen UI and Electron lockfiles, Linux icons, package metadata and both client files above. The candidate owner validates the scenario, production domain, external-server profile and entry before packaging. It records the entry hash and source identity. Changing the origin requires a corresponding review of the production profile, owner validation and client.

The candidate build prepares the UI from the same source and packages the web client through Scenario to Desktop. The managed signing step operates on the finished bytes. A local unsigned build is suitable only for private checks. Production still needs a signed artifact, successful qualification, deployment approval and verification of the live target.
