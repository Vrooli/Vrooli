# Design for a vault shared with agents

## Intent

Home should answer whether anyone needs a decision now. Passwords answers which accounts are saved. Agents explains who can use each account. Checkup suggests what to fix. Timeline shows what actually happened. Use the [v7 specification](../../.vrooli/work/secrets-manager-redesign/final/SPEC.md) for the scenes, interaction order and extension.

## Decisions on a phone

Give the name, reason, exact places, operations and deadline room before the approval action. Treat the worker’s words as untrusted text. Show who asked and distinguish a single use from continuing access. When proof fails, keep the original request visible for another attempt. Once its scope changes, start a fresh decision.

## Picture and list

Derive the picture and the plain view from the same records. A planet represents a returning worker. A pending visitor and a stopped worker have distinct shapes and plain labels. Never add a login, agent, finding or event to make a sparse scene look busier. Keep decisions reachable by keyboard, without animation and without a graphics context.

## Privacy and recovery

A lock replaces names and history with counts and an emergency stop. Show unavailable checks as unknown. Keep secret values out of previews, live announcements and ordinary item responses. Show consequences before granting access or changing to Open. Separate backups from evidence that a restore worked.

## Request lifecycle

The app uses `ui/src/lib/passwordManagerApi.ts`. The server owns decisions, deadlines and grant scope. Re-fetch after a mutation and preserve an actionable error when it fails. The browser extension rechecks the current document before each fill.
