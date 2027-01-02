# Deliver Web Console

Use [Deployment Manager](../../../deployment-manager/docs/release-planner.md) to choose a version, prepare packages, test them and review a release. Web Console supplies the application and its qualification checks. Its settings manage the user’s workspace. Changes to the public website and staging server belong to the Landing Page Business Suite deployment in Deployment Manager.

## Choose a target

| Goal | Where to start | Evidence to collect |
| --- | --- | --- |
| Run a private workspace on a host | [Local quickstart](../QUICKSTART.md) | Authenticated terminal session, reconnect and the host’s capabilities |
| Try a Linux x64 download | Deploy → Desktop → Web Console | Installer digest, isolated startup, device checks and suite results |
| Prepare a mobile preview | Select Android or iOS in the device plan | Android debug APK and AAB receipt, or an iOS project for an Apple signing host |
| Update the public landing page | Deploy → Landing page | The selected server, deployment receipt, public health and customer checks |
| Qualify an existing cloud archive | Use the original cloud profile and [archive check](../../scripts/qualify_cloud.py) | The exact tar archive and its qualification results |

The legacy cloud profile remains available to existing consumers. Its archive and a desktop installer have separate release histories. Use separate production and staging server records for the website.

## Check a private desktop build

1. Set the version and select the target devices. Start the build and retain its link. The package includes local changes. Record the source revision and any changes before comparing it with a release candidate.
2. Follow the platform and Test Genie tracks separately. Scenario to Desktop invokes the [UI build script](../../ui/package.json) named `build:desktop` before exporting assets. If the renderer looks stale, compare the SHA-256 of `ui/dist/index.html` after that build with its manifest entry. Check the selected job and source before rebuilding.
3. Follow [Try a private Linux installer](../../../deployment-manager/docs/workflows/desktop-deployment.md#try-a-private-linux-installer). **Check offline launch** requires Bubblewrap and Xvfb. The [qualifier](../../scripts/qualify_desktop.py) verifies extracted UI paths, sizes and digests against the package manifest. Treat a mismatch as a failed package. Rebuild from the intended source and repeat the check with the new digest.
4. Confirm terminal startup, session recovery and any required connected services on the target. Check Agent Manager for agent runs, Device Control for shared tabs and cloudflared for tunnels when applicable. A successful offline launch leaves those connections untested. Supporting UI assertions run against the checkout.

## Decide whether to release

Review the [platform declarations](../../.vrooli/service.json) and collect native evidence before making a support claim. Linux supports the PTY and persistent tmux paths. macOS needs host testing. Windows uses ConPTY and has no persistent tmux path.

Android requires Deployment Manager’s service grant to the Android builder. A debug pair is for testing. iOS requires a suitable Apple host, signing identity and export before device installation. Keep developer accounts, signing credentials, fees and submission approvals with their owners.

For a public download, select the intended architectures, review outstanding checks and require a signed candidate from the intended commit with independent approval. Follow the [commercial release and recovery procedure](../../../deployment-manager/docs/workflows/commercial-release.md). Verify the public download, installation, sign-in and purchase journey separately using approved test accounts and test payments.
