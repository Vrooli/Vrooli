# Quickstart

## Prerequisites

Use a Vrooli checkout with the Vrooli CLI, Go, Node and pnpm available. The local UI and SQLite inventory can run before Cloudflare setup. Publishing a Cloudflare address needs a managed tunnel, a domain you control and an Access policy for the intended users.

## 1 — Setup

For a fresh checkout, run `make setup` from `scenarios/tunnel-manager`. The [service manifest](../.vrooli/service.json) declares the lifecycle steps.

## 2 — Start

```bash
vrooli scenario start tunnel-manager
vrooli scenario wait tunnel-manager
```

## 3 — Open

Run `vrooli scenario port tunnel-manager UI_PORT` and open that port on localhost. **Overview** summarizes remote access. **Your apps** includes saved addresses you can turn back on.

## 4 — Check before sharing

```bash
tunnel-manager tunnel status
tunnel-manager config get
tunnel-manager config credentials-status
tunnel-manager config sync --dry-run true
```

If a field is missing, follow [Configuration](reference/configuration.md). A preview does not publish an address. Check the [sign-in policy](reference/gated-ui-authentication.md) for the hostname.

Choose **Add app**, select the app and review the duration. Confirm only when you want the address reachable. Test the link from a second device and check that a fresh browser asks you to sign in. Stop access in **Your apps** when finished and verify the result from that device.

## 5 — Run the tests

```bash
test-genie execute tunnel-manager --wait
```

If Test Genie returns a run ID, use the wait command it prints. See [Testing](internal/TESTING.md) for focused checks and safe fixtures.
