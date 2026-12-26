# Prepare and check a phone build

Choose the app in Nashira and open Google Play or the App Store. Review the listing, seller answers, signing requirements and outstanding deadlines. Save a draft before requesting a package. A generated project, a signed package, a device test and a public store listing are separate milestones.

## Android physical device

[Scenario to Android](../../../scenario-to-android/docs/QUICKSTART.md) owns APK and AAB creation. Use its artifact reference and the full source commit from the same build. A local filename is insufficient. Set `APP` to the scenario slug and check available validation devices.

```bash
scenario-to-android android matrix-catalog --scenario "$APP"
```

Once the device is available for temporary installation, request validation. Use the deployment profile ID for the same scenario.

```bash
deployment-manager android-validate --profile "$PROFILE_ID" --commit "$COMMIT" --artifact-ref "$ARTIFACT_REF"
```

The producer can select a single available physical target. When more than one is available, add `--target` with the intended device ID. An unavailable pinned device stops validation before matrix creation. The journey installs temporarily, runs its checks and cleans up the test installation.

The CLI checks the run, profile, scenario, matrix, commit, device, artifact reference and digest on each poll. It requires a confirmed receipt, a completed run and a passing gate. A status response without `receipt_confirmed` requires an updated Deployment Manager API. A timeout leaves the server-owned run intact. Inspect the returned run ID before considering another attempt.

```bash
scenario-to-android android matrix-get "$RUN_ID" --json
```

## iOS on a Mac

[Scenario to iOS](../../../scenario-to-ios/docs/QUICKSTART.md) prepares the project and owns the native build on a macOS bridge. Inspect the build environment and the intended distribution channel separately.

```bash
scenario-to-ios ios targets --json
scenario-to-ios ios readiness --json
scenario-to-ios ios distribution --json
```

Verify the bundle identifier, version, signing team and provisioning profile against the selected channel. Keep signing credentials in their owner service. A generated project on Linux leaves compilation and device verification outstanding. TestFlight and public App Store distribution require separate evidence.

## Before marking the shop open

Record independent installation and update through the intended channel using the [receipt guide](../guides/device-receipts.md). For a paid app, verify the correct account receives its entitlement and that a test refund changes access as expected. Keep test events separate from settlement. Require a fresh human publication decision for the exact reviewed build. A device matrix alone cannot confirm store approval or availability.
