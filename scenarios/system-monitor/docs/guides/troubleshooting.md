# Troubleshooting

## Checking Health

```bash
system-monitor health
```

If the API is running, you will see uptime and status. If not, check that the scenario is started:

```bash
cd scenarios/system-monitor && make start
```

## Common Issues

### CLI `report` command returns 404

The CLI `report` command calls `/api/reports/generate` instead of the correct `/api/v1/reports/generate` (missing `/v1/` prefix). This is a known bug.

**Workaround**: Use curl directly:

```bash
curl -X POST http://localhost:8080/api/v1/reports/generate \
  -H "Content-Type: application/json" \
  -d '{"type": "daily"}'
```

### CLI `simulate` command fails

The `simulate` command calls `GET /api/test/anomaly/cpu`, which does not exist in the API. This test endpoint was never implemented.

### Data lost on restart

The API uses durable SQLite storage by default. Set
`SYSTEM_MONITOR_STORAGE_MODE=memory` only for tests or explicit development;
that mode loses history on restart and is rejected in production. If SQLite
cannot start, inspect the startup error and the Vrooli-managed data path. See
[Configuration](../reference/configuration.md).

### CLI `--quiet` flag has no effect

The `--quiet` flag is parsed but never checked in any command implementation. It is effectively a no-op.

### Storage takes a long time to load

Use `system-monitor metrics storage --json` for capacity by mounted volume.
Check the status, observation time and available bytes on the volume that
holds the job. An unreadable volume can appear alongside measured ones.

Open Storage without a scan query to load only inventory. Saved links with
`disk_depth` or `disk_files=true` request a scan on entry. A large-file search
walks the whole selected filesystem and can time out independently of the
volume readings. For a narrower inspection, run
`system-monitor metrics storage --mount / --scan-depth 1`.
An incomplete walk cannot establish that a directory is empty.

## Authentication

`/health` and `/api/v1/health` are public for lifecycle supervisors. Every
other `/api/v1/` and Connect route follows the scenario manifest authentication
profile (`scenarios/system-monitor/.vrooli/service.json`):

- **Local evaluation (`personal_local`, no providers):** open on loopback for
  development, as before.
- **Bundled desktop:** the desktop runtime supplies
  `VROOLI_AUTH_LOCAL_TOKEN_FILE`; requests carry the runtime loopback local
  session and are verified before reads or mutations.
- **Hosted or multi-user:** configure `VROOLI_AUTH_PROVIDERS` (for example
  `scenario_authenticator`) and owner bindings. Reads require
  `system-monitor:read`; mutations require `system-monitor:write`; retention
  apply, compaction apply and other destructive procedures require
  `system-monitor:destructive`.

A `401` means the request has no verified session; `403` means the session is
verified but lacks the required capability; `503` on a protected route means
production has no authorization configuration or the configured provider
chain is invalid. Machine lifecycle mutations additionally require a verified
human operator (see `docs/operations/RUNBOOK.md`). Attached-session owner alert
routes under `/api/v1/owner/` verify the Agent Manager agent identity token in
the handler instead of a browser session.

## Logs

View scenario logs:

```bash
cd scenarios/system-monitor && make logs
```

## Restarting

```bash
cd scenarios/system-monitor && make stop && make start
```
