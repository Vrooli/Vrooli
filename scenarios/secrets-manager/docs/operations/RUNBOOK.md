# Operating the vault

## Start and check readiness

From the scenario directory, use `make setup` for the ordinary installation. Use `vrooli scenario start secrets-manager` followed by `vrooli scenario wait secrets-manager`. The wait exit code reports readiness. For a snapshot use `make status`, for logs use `make logs` and to stop use `make stop`. The [private account](VAULT-ACCOUNT.md) has its own setup and restart procedure.

## Understand the lock screen

| Observation | What to do |
| --- | --- |
| First visit to a personal vault | Choose a password or skip it. The app starts the walkthrough. You can add a password in Settings after skipping. |
| Returning to a password-protected personal vault | Trusted browsers enter automatically unless explicitly locked. Protected edits require confirmation within the last five minutes. Reveals still require action-specific proof. |
| One-time setup code | Only a workspace with enrollment configured and no existing owner needs this. Use the installer-provided code once and save the resulting owner code securely. |
| Account sign-in | Use the Scenario Authenticator identity linked to the workspace. |
| Passphrase | Enter the installation passphrase. The private service can also offer a registered passkey. |
| Open for testing | Restrict the instance to invented data and isolated clients. Restore Strict before reconnecting to a shared environment. |
| Retry warning | Check the API and storage before retrying. Never replace a missing encryption key for a populated vault. |

## Common incidents

- If the host key service is missing, follow the credential authority doctor and use a recovery bundle when moving hosts.
- If the database is unavailable, check PostgreSQL lifecycle health and confirm whether desktop mode is expected.
- If a release bundle is rejected, obtain a signed checksum manifest for that release and verify its provenance.

## Backup / Restore

Credential values and metadata are distinct stores. Back up and restore only
through their owning supported mechanisms. Keep recovery bundles and
passphrases separate and never copy plaintext values into scenario metadata.

Data Backup Manager owns target registration, encrypted snapshot execution,
retention, restore, and recovery-drill evidence. Secrets Manager registers its
owned targets through the typed safety contract and projects the provider's
coverage at `/api/v1/recovery/status`; a verified backup alone does not make
the vault recovery-ready until a restore drill is verified. External provider
values are reported as dependencies or references when they are not inside the
encrypted snapshot. A recorded credential recovery bundle is an import
artifact and is rejected as an ordinary backup target.

### Replacement-host recovery

Use two independently stored artifacts: the Data Backup Manager restore
receipt/snapshot and the credential-authority recovery bundle with its separate
passphrase or key material. Inspect the encrypted bundle first; the preview
must report only identities and fields. Restore into a disposable authority
and verify synthetic values, item inventory, relationships, and source
bindings before considering activation. A wrong passphrase, missing key,
corrupt artifact, or unavailable provider is an incomplete recovery and must
not produce restored values or replace the active authority.

After isolated usability succeeds, request fresh human assurance for
`recovery:activate` and POST `/api/v1/recovery/activate` with the expected
epoch and one-time assurance token. Activation advances the per-workspace
recovery epoch, invalidates broker/browser/SSH capabilities and pending
assurance/export handles, and moves restored grants to `recovery_review`.
Reconcile current membership and provider revocation, then issue new grants.
An old capability must remain denied even if a restored metadata row still
labels it active. If activation is interrupted, discard the isolated target;
the original active authority remains the source of truth.

The recovery kit checklist is: independent encrypted bundle, independent
passphrase or key, source and inventory manifest, DBM restore receipt,
authority usability receipt, current membership/provider reconciliation, and
the recovery activation audit event. Never store the passphrase, plaintext
values, or restored contents in DBM drill records, logs, UI state, or audit
details.

## Maintenance Tasks

Run `vrooli scenario test secrets-manager`, inspect `secrets-manager status`, and review deployment readiness before a release.

## Escalation

Escalate missing signing authority, host privilege, or broker authorization to the operator or CI owner. Include sanitized lifecycle and Test Genie evidence.

## Cross-References

- [Deployment](DEPLOYMENT.md)
- [Troubleshooting](../guides/troubleshooting.md)
