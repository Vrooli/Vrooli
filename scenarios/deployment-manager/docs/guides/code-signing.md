# Desktop signing for a reviewed build

[Scenario to Desktop](../../../scenario-to-desktop/docs/guides/code-signing.md) owns signing configuration, certificate discovery and signing execution. Use the owner guide for the platform procedure. Deployment Manager binds the resulting file to a release decision.

## Check before building

Set `APP` to the scenario slug. These checks read the packager’s current configuration and readiness.

```bash
scenario-to-desktop signing validate "$APP"
scenario-to-desktop signing ready "$APP"
```

Check the publisher, distribution channel, certificate expiry and platform tool availability. If the owner reports a missing key, use the approved credential provisioning workflow. Keep private keys, passphrases and signing material out of command arguments, listing drafts, screenshots and receipts.

## Prepare the package

Use the [desktop workflow](../workflows/desktop-deployment.md) with the selected profile and full commit. A signing configuration file can reference a credential maintained by the owner. Review the owner’s schema before using the optional `--signing-config` argument. Generating or replacing a signing identity requires a separate decision.

## Verify the result

Record the final file digest after signing. Check the signature against the intended publisher and channel on a clean target. Record operating-system prompts and any manual intervention. If a signature changes the bytes, repeat the review for the new digest. An earlier unsigned receipt cannot establish readiness for the signed package.

Attach the [installation and update receipt](device-receipts.md) to the same candidate and destination. Keep store review, signing status and customer installation outcomes distinct.
