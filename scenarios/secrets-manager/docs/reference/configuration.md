# Configuration — Secrets Manager

## Environment Variables

### Required At Runtime

The lifecycle supplies `API_PORT` and `UI_PORT`. The API exits when `API_PORT` is absent.

### Optional Overrides

- `SECRETS_MANAGER_SKIP_DB=true` skips database initialization for constrained development flows.
- `VROOLI_DESKTOP_MODE=true` selects the private desktop SQLite metadata store.
- `VROOLI_SCENARIO_DIR` enables lifecycle-declared receipt-signing configuration when present.
- `SECRETS_MANAGER_AUTHORIZATION=strict|open` sets the bootstrap authorization mode. `strict` (the default) verifies identities and enforces least-privilege roles; `open` verifies no identity and grants every capability, for testing and until the product matures. It is never the default.
- `SECRETS_MANAGER_AUTHORIZATION_FILE` names the settings file that holds the runtime override. It defaults to `<SCENARIO_DATA_DIR>/authorization.json`: `data/` in a checkout, and outside the release folder in an installed release.

## Authorization

Every request-scoped permission question flows through one policy
(`api/authorization_policy.go`). The effective mode is resolved from the
persisted settings override first, then the environment, then the `strict`
default; the strict default keeps the product safe if a settings file is
malformed. Change it at runtime with `PUT /api/v1/settings/authorization`
(`{"mode":"open"}`) or `secrets-manager authorization set open`; read it with the
matching `GET` or `secrets-manager authorization show`. Turning the product open
requires the same approver role as a grant and is recorded in the audit log.

### Vault credentials

The ordinary service resolves its encryption key from the managed environment binding or the shared authority address `vrooli/secrets-manager/vault` and field `encryption-key`. The key must decode to 32 bytes. Nobody types it: the service makes it and stores it when it first starts with a vault that has sealed nothing. A stored key is never replaced, and a vault that already holds sealed items without its key stays closed until the key is restored. The dedicated service uses its private custody file instead.

Strict unlock and action proof require a bcrypt verifier in `SECRETS_MANAGER_PASSPHRASE_HASH` for the ordinary installation. See [proof setup](../operations/VAULT-ACCOUNT.md) for the offline command and account boundaries. The configured owner token authenticates a local owner. It cannot stand in for that passphrase.

## Service Manifest

The [scenario manifest](../../.vrooli/service.json) describes PostgreSQL and optional integrations. Project credential status comes from the root service manifest. Access to that host inventory is checked on demand. A missing provider returns an unavailable result. [Job reminders](../operations/JOBS.md) are opt-in.

## Schema Bootstrap

Shared PostgreSQL initialization uses `api/database_schema.go`. Desktop storage selection uses `api/desktop_storage.go`.

## CLI Config File

The CLI owns its API-base configuration through the `configure` command. Prefer lifecycle discovery over a hard-coded URL.

## API-Base Resolution Precedence

An explicit CLI `--api-base` overrides configured discovery. `--auto-start` asks the lifecycle to start the scenario when needed.

## Test/CI Configuration

Use `vrooli scenario test secrets-manager`. Test Genie owns server-side runs. UI coverage is configured in `ui/vite.config.ts`; API and CLI coverage commands are discovered by Unit Health.

## Cross-References

- [Integrations](../concepts/INTEGRATIONS.md)
- [Runbook](../operations/RUNBOOK.md)

## Phone reminders

[Configure the notification sender and recipient](../operations/JOBS.md#optional-phone-reminders) to enable private job reminders. Empty `SECRETS_MANAGER_NOTIFICATION_RECIPIENT` disables them.

## Optional account services

Configure `SECRETS_MANAGER_ACCOUNT_ADAPTER` for site forms and `SECRETS_MANAGER_KEY_ADAPTER` for key issuance. Each accepts one JSON object or an array of independently approved profiles. Configure `SECRETS_MANAGER_BREACH_CORPUS` only when you have a trusted offline list. See [maintenance](../operations/ACCOUNT-MAINTENANCE.md) for exact formats. These features remain inactive without their inputs. In Open mode any caller can invoke configured actions, so keep live adapters off test instances.
