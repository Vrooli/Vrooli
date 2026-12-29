# Your first visit

For an existing installation, check the [upgrade instructions](operations/DEPLOYMENT.md) before restarting. On a matching source installation, open Onboarding from Portal or run these commands from the repository root.

```bash
cd scenarios/vrooli-onboarding
make start
vrooli scenario wait vrooli-onboarding
```

Use the UI address shown by the lifecycle. On a new computer, choose **Look around** to see what Vrooli found. Choose the things you want to do and select **Next**. The underlined words in the plan are choices. Check the changes and the amount to download before selecting **Move in**.

A computer with apps opens on Home. Select an app to see what it uses and when it runs. If the page says you may only look, open it on the computer itself or use your verified owner address to make changes.

## Check the same computer in the terminal

```bash
vrooli-onboarding library overview
vrooli-onboarding library list
vrooli-onboarding library parts
```

Use an app ID from the list in place of `<app>`. This example asks what would change if that app slept until you needed it.

```bash
vrooli-onboarding library show "<app>"
vrooli-onboarding library plan --mode "<app>"=when_needed
```

Review the plan before using the exact approval command it prints. If anything important has changed, ask for a fresh plan. To see what happened and how to reverse it, run `vrooli-onboarding library changes`.

## Try a first job

```bash
vrooli-onboarding job form "<app>"
```

Choose a project and read the proposed job. A test report can run without a coding agent. For a fix, review the helper, its cost and what it will be allowed to do. The work runs on a copy. You decide whether to keep the changes. See the [job commands](reference/cli-commands.md#first-jobs) for review and undo.

## On a computer without a desktop

Check the credential store with `vrooli credentials doctor`. When it calls for an encrypted file store, initialize it once on that computer with `vrooli credentials store init`. Keep its passphrase out of command arguments and logs.

## If something goes wrong

`vrooli-onboarding library overview` shows what needs attention. See [troubleshooting](guides/troubleshooting.md) and the [runbook](operations/RUNBOOK.md).
