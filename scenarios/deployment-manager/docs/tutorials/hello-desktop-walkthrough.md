# Build Hello Desktop for Linux

Use [Hello Desktop](../../../hello-desktop/README.md) to follow a small app from its deployment profile to a local Linux package. Run the commands from the Vrooli checkout containing the intended commit. This walkthrough stops before publication.

## Select the profile

Inspect the existing profiles first. Reuse a desktop profile for `hello-desktop` if one exists.

```bash
deployment-manager status
deployment-manager profiles list
```

If you need a profile, create it once.

```bash
deployment-manager profiles create hello-profile hello-desktop --tier 2 --json
```

Set `PROFILE_ID` in your shell to the returned identifier. The profile name and identifier can differ. Check the scenario and tier before continuing.

```bash
deployment-manager profiles show "$PROFILE_ID"
deployment-manager secrets plan --scenario hello-desktop
```

## Review the proposed build

```bash
COMMIT=$(git rev-parse HEAD)
deployment-manager deploy-desktop --commit "$COMMIT" --profile "$PROFILE_ID" --platforms linux --dry-run
```

Check the commit, platform and required resources. Address a missing prerequisite in the owning scenario. Rerun the preview if the commit or profile changes. Keep the same shell for the build so the reviewed commit stays fixed.

## Build and exercise the installer

The following operation writes build artifacts. Run it when you are ready to build.

```bash
deployment-manager deploy-desktop --commit "$COMMIT" --profile "$PROFILE_ID" --platforms linux --timeout 20m
```

Use the artifact location returned by the pipeline. Confirm the file exists, its format matches the chosen platform and its digest matches the release evidence. A wrapper or manifest alone cannot be installed.

On a clean Linux guest, launch the packaged app without the development server. Check its icon and primary interaction, close it and open it again. Record any permission prompts and runtime dependencies. When testing an update, keep the original installation and check that saved state survives. Record the result using the [device receipt guide](../guides/device-receipts.md).

## Diagnose a failure

- If the profile is missing, list the profiles again and use the identifier for the same app and tier.
- If the preview fails, review the [desktop workflow](../workflows/desktop-deployment.md) and the scenario's dependency graph.
- If the build succeeds but the app cannot launch, capture the earliest failed step and the platform warning. Check the [packager guide](../../../scenario-to-desktop/docs/QUICKSTART.md) for the runtime and installer stages.
- Use the [release evidence contract](../guides/evidence-contract.md) before requesting approval. A Linux result covers only the tested Linux artifact.
