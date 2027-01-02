# A dedicated account for the vault

Use invented logins until the account boundary is proven. The ordinary scenario runs under its launcher's account. Programs under that account can reach the same host credential store. The private installation runs a separate executable under its own OS account. It serves its own copy of the UI and API on one IPv4 loopback port. No data or access settings are imported.

## Stage a new installation

In the scenario directory on the target OS, run `make setup PRIVATE_VAULT=1` as a regular user. The default `make setup` continues to use the scenario lifecycle. The private branch builds the Go binary and Vite bundle using the installed UI dependencies. If needed run `pnpm --dir ui install --frozen-lockfile` first. On Windows use `node platforms/vault/package.mjs` in place of Make.

The build reports the staging directory and SHA-256 digest of its file manifest. This step creates no account or service. The operator should review the source and installer from a trusted build, compare the digest with that trusted record and verify the listed files after copying the package into an administrator-controlled directory. Never launch a service from an agent-writable source tree. The manifest verifies a copy only. It cannot establish that a build was trustworthy.

For a disposable Linux check, run `platforms/vault/check-linux.sh "$STAGE"` from the scenario directory with STAGE set to the reported directory. It needs the existing local `postgres:16-alpine` Docker image and never pulls it. A service process running as UID 70 verifies an unlocked inventory. While that session is active, a process running as UID 65534 checks that the data directory, custody file and SQLite database deny it read and write access. It also checks the API denies an anonymous inventory request. No PostgreSQL server runs. The container uses a read-only root filesystem, private temporary storage, no network interface besides loopback, and no host credential mounts. It is removed on exit.

## Operator installation

This creates a permanent local account and enables a service at boot. Use a disposable machine first. In the reviewed package, choose an unused port from 1024 to 65535. Record the agent runner's UID or SID before changing users. The examples use port 19437. Supply a new 12–72 byte UTF-8 passphrase twice at the hidden prompts. Keep it out of command arguments and logs.

* **Linux with systemd**. Run `id -u` as the agent runner. From the administrator-controlled package, an administrator runs `bash install-unix.sh --install 1000 19437` as root, substituting the actual UID. The installer uses systemd-sysusers, systemd-tmpfiles and runuser. It creates `vrooli-vault`, provisions the state directory with mode 0700, installs the reviewed files under the system’s local libexec tree and enables `vrooli-vault.service`. The installed unit lists the protected `vault.env` and state locations. Inspect them with `systemctl cat vrooli-vault`.
* **macOS**. Use the same procedure with the Mac runner's UID. The installer reserves a free local service UID in the range 401–499 for the hidden account `_vrooli_vault`. It installs a system LaunchDaemon, places program files in the system Library’s Application Support folder and declares the private data directory in `com.vrooli.vault.plist`. Set PLIST to that file in the system Library’s LaunchDaemons folder. Use an approved signed build where required.
* **Windows**. Obtain the runner's SID using `whoami /user`. In an elevated 64-bit Windows PowerShell 5.1 session, run `.\install-windows.ps1 -Install -AgentSID 'S-1-5-…' -Port 19437`, substituting the actual SID. The installer creates a standard local account `VrooliVault` with a random password, an at-startup scheduled task named `Vrooli Private Vault` and a service-owned state directory under `%ProgramFiles%\VrooliVault`. The ACL permits the service SID and SYSTEM. The task uses the protected launcher `start.ps1`. Ensure local policy permits batch logon and the reviewed scripts. Do not weaken execution policy for this installation.

Existing installations are refused. If setup fails partway, preserve any state directory and inspect the service and account before repair. Replacing the custody file generates a different key and prevents decryption of existing records. Keep protected backups of the entire stopped state directory, including `custody.json` and SQLite data. The key and verifier live together there. The key remains in service memory while the vault is locked.

## Start, stop and verify

Use the installed supervisor. The normal scenario port and launcher remain separate.

| System | Check | Stop | Start or restart |
| --- | --- | --- | --- |
| Linux | `systemctl status vrooli-vault` | `systemctl stop vrooli-vault` | `systemctl restart vrooli-vault` |
| macOS | `launchctl print system/com.vrooli.vault` | `launchctl bootout system/com.vrooli.vault` | After bootout use `launchctl bootstrap system "$PLIST"`. For a loaded service use `launchctl kickstart -k system/com.vrooli.vault` |
| Windows | `Get-ScheduledTaskInfo -TaskName 'Vrooli Private Vault'` | `Stop-ScheduledTask -TaskName 'Vrooli Private Vault'` | `Start-ScheduledTask -TaskName 'Vrooli Private Vault'` |

Open `http://127.0.0.1:19437/health` and check `readiness` and the database check. Open `http://localhost:19437/` directly to enable passkeys. The numeric loopback URL also works for passphrases. Use the same address on each visit. The UI requires its own origin. Embedding, cross-origin requests and unconfigured Host headers are refused. Do not forward the service through an agent-controlled UI or expose the loopback listener directly. Use a trusted browser profile and device. A local attacker with control of the browser, launcher or listening port can impersonate the sign-in page. Loopback HTTP provides no server identity.

Enter the installation passphrase to start a private owner session. Its bearer token stays in the page's memory and expires after 15 minutes. Lock explicitly to close all local owner sessions. Locking, then restarting the service should require a fresh unlock. Startup also retires outstanding action proofs. Test adding, retrieving and removing only invented records. The browser and OS user running the agent are outside the service's control.

## First use and getting back in

The first private unlock opens four steps on Home. They explain the passphrase, preview a native backup before an optional import that skips duplicates, list real agents and offer a printable recovery code. The public host app keeps its existing enrollment flow. The private installation offers an optional platform passkey on supported devices.

### Unlock with a passkey

1. Use a supported browser at the localhost address or the configured HTTPS domain. Sign in with the installation passphrase in Strict mode.
2. During setup or in Settings, give the passkey a name and choose **Add passkey**. Confirm the passphrase. Complete the browser prompt using the device's verification method, such as a PIN, fingerprint or face check.
3. Lock the vault. Choose **Unlock with passkey** and confirm on the device. The server requires user verification. It receives a signed WebAuthn response and cannot tell which biometric or PIN was used.
4. To retire it, choose **Remove** beside its name in Settings and confirm the passphrase. This closes sessions signed in with that key. To remove the device's own copy, use its passkey manager.

Each registration belongs to its exact origin and linked device. Localhost, the numeric loopback address and a remote domain are distinct. The service stores encrypted registration metadata. It does not receive the private key. Keep the installation passphrase for enrollment, sensitive approvals and fallback. Browser support varies. Open mode does not offer passkey operations. Removing a linked device revokes its registrations. Resetting the passphrase with the recovery code retires all registrations.

### Approve one job

Review the places and duration before choosing **Let in**. In the confirmation dialog select **Confirm with passkey** to verify on the device, or enter the installation passphrase. The challenge is bound to this owner session, address, action, job and request digest. Changing the duration or account choice needs new proof. Unlocking alone never approves a job. If the browser prompt is cancelled the passphrase option remains available.

### Print your recovery code

In Settings → Devices → Getting back in choose **Make a printed code**, verify your passphrase, and choose **Print and test it**. Printing hides other app content. Enter the full code from the paper. This checks the code without spending it or restoring a database. Keep the sheet private. Replacing a code invalidates the old one immediately. If you skip the last step, you can return in Settings.

**Use my printed code** on the locked screen changes the passphrase once on this installation. It retires all owner sessions and device links, revokes machine identities, advances the recovery epoch and places grants in review. Unlock again to make a new sheet. The replacement verifier is in the private database. Restore custody and the matching database together. The sheet cannot recover a missing encryption key or data directory. An old backup may restore earlier credentials, so isolate restored data before reauthorization.

## Link and remove devices

The private service normally accepts only its loopback origin. For a second physical device, an operator may configure a trusted, access-controlled HTTPS proxy on the same machine. Set `SECRETS_MANAGER_VAULT_HTTPS_ORIGIN` in the protected service environment to one exact origin such as `https://devices.example.test`, without a path or trailing slash. Preserve the original Host and Origin headers, forward all paths to the private loopback listener, disable request and response body logging, and protect access independently of application mode. No proxy is installed by default. Never point a phone at an unverified address. An enabled Open mode also applies through the configured proxy.

* After a successful browser unlock, a separate local key can read counts and send everyone out while locked. The key grants no names, item operations or settings access. It is stored in browser local storage when available. Blocking storage limits it to the current page session. Clearing the browser data removes that browser’s copy.
* For emergency access without entering the passphrase on another screen, choose **Join this browser** there. On the unlocked owner screen choose Settings → Devices → Browser. Enter the six digits, give it a name and choose **Let it join**. Confirm with the passphrase in Strict mode. Choose **Check now** on the joining screen. Use Extension for the native browser host or Agent for a machine identity. Pairing an agent creates a named worker without any grants.
* On loss, choose **Lost it** beside the matching device, then **Shut it out**. The device link and its owner sessions stop working. Paired agent access and pending jobs are revoked or denied. If the person who found it also knows the passphrase, use the printed recovery code to replace the passphrase. A remote sign-in already completed at another site can require separate sign-out.
* For a trusted client, POST `/api/v1/devices/pair` with JSON `kind` set to `browser`, `extension` or `agent`. Display only the returned code. Keep the claim token private. After approval, POST `/api/v1/devices/pair/{id}/claim` with the JSON field `claim_token`. HTTP 202 means pending. HTTP 200 hands over `device_token` once. Unfinished requests expire after five minutes or restart. Use the existing machine-principal header for a paired agent. An extension must send its native transport header on unlock and all subsequent linked requests. The private service never grants a linked extension an unrestricted owner API session.

## Authorization boundary

* The private service has a single local owner. The unlock route verifies the installation passphrase directly. Anonymous status returns only a locked view and proof configuration in Strict. Owner registration, bootstrap enrollment, the development test router, host credential administration and ordinary host owner tokens do not grant access. The installed UI is public, as is database health.
* For passphrase proof in Strict, supply the current passphrase on `POST /api/v1/assurance` with `operation` and `request_digest`. A platform assertion can also prove a job approval through the passkey endpoints. Approval proofs expire after two minutes. Consumption checks workspace, actor, operation and digest and admits one winner. Missing or wrong proof returns HTTP 428. The CLI accepts `secrets-manager vault unlock --passphrase-stdin` and omits private session tokens from reports.
* Settings → Authorization → Open gives every reachable caller owner permissions without identity or passphrase checks. Use a disposable dataset. Return to Strict, revoke sessions and grants, and lock before further evaluation. Open-mode results cannot establish isolation.
* For run identities supply a separately trusted `SECRETS_MANAGER_AGENT_MANAGER_URL` in the supervisor's protected environment. Without it, agent run tokens are refused in Strict. The existing scoped machine-principal and credential broker interfaces are available. Check trust in each downstream browser, device, mail and notification service before enabling it. No generic startup-value handoff or recipients are configured. Existing project credentials remain under host authority. The metadata-only project inventory resolves under the service account. Never mount the agent home or copy host keyrings to make inventory work.
* The service requires `SECRETS_MANAGER_VAULT_ACCOUNT`, `SECRETS_MANAGER_AGENT_ACCOUNT`, `SECRETS_MANAGER_VAULT_UI`, `APP_DATA_DIR` and `API_PORT`. The installers supply them. The explicit `vault-serve` command refuses missing account configuration. Offline `vault-init` consumes one line on stdin and refuses to overwrite custody. The ordinary development API can instead use a verifier obtained by piping a passphrase from a trusted prompt into `make -s vault-hash` and setting `SECRETS_MANAGER_PASSPHRASE_HASH` literally in its protected environment. This adds a proof check only.

## Evidence still required

The API regression suite includes 100 synthetic proof denials with 100 distinct integrity-checked audit records. The isolated Linux fixture covers startup, health, persisted items, unlock, lock and restart. Native systemd, LaunchDaemon and scheduled-task installation still require operator-approved trials. The independent agent evaluation, OS memory isolation, downstream executor review and real-account trials remain open.

Returning from Open to Strict locks the private vault, clears owner and extension sessions, discards pending device pairings and expires outstanding action proofs. Existing Strict passkey registrations are retained. Sign in again with a registered passkey or the passphrase. Review grants and paired devices created during testing before relying on them. Switching modes does not remove saved records.
