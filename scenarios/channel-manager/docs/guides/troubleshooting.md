# Troubleshooting Channel Manager

## Lifecycle and ports

Run `vrooli scenario status channel-manager` for a snapshot and `make logs` for recent errors. Follow [startup](../QUICKSTART.md) if the scenario is stopped. After a restart, run `vrooli scenario wait channel-manager` once. Use the lifecycle-assigned UI port.

## API and CLI

- If the campaign will not load, check `channel-manager status` and retry the workspace read. Keep an existing tab with unsaved changes open.
- If the CLI shows no matching account, compare the [account ledger](../reference/cli-commands.md) with the workspace profile. Adding a preview does not provision a platform identity.
- If a task or service read fails, check verified operator access and the owning app. Opening an integration does not grant permission.
- If Results shows fewer orders than checkout, inspect the UTC window, active campaign, visit ID, observed time and destination tags. See [result attribution](../reference/results.md).
- If a provider request times out, check the original post and attempt before retrying. See [release recovery](../operations/RUNBOOK.md#inspect-and-recover-a-projection-read).

## Build and dependencies

Run `make setup` from the scenario directory. Use pnpm for the UI. For a startup refusal, inspect descriptor validation and the configured declaration path before editing any saved records.

## Tests

Use the [verification matrix](../internal/TESTING.md). Check each failing phase and distinguish assertion failures from unavailable browser captures. Use an isolated workspace for test records.

## Storage

On a conflict, choose **Save a copy** before **Reload saved version**. Compare the downloaded file with the latest campaign and reapply missing edits. Keep the copy private. If the server reports the workspace is too large, reduce embedded media. For recovery of the full installation, follow [backup and restore](../operations/RUNBOOK.md#backup--restore).

## Proto codegen

For a generated symbol failure, first run `make -C packages/proto verify-committed-gen` at the repository root. Regenerate through the owner only when drift is confirmed.

## When to add a new entry here

Add a symptom when there is a repeatable way to diagnose it and a recovery that preserves the original evidence.

## Cross-references

[Configuration](../reference/configuration.md) · [Error handling](../internal/ERROR-HANDLING.md) · [Open problems](../internal/PROBLEMS.md)
