# Account maintenance with invented logins

## Check passwords against a local list

Checkup works without a breach list. To enable matching, set `SECRETS_MANAGER_BREACH_CORPUS` in the vault service environment to the absolute path of a trusted local file that the service account can read. Leave the variable unset to disable matching. Use an invented list while testing. No file is bundled, fetched or updated by the service.

Supply a nonempty regular file up to 64 MiB with one 64-character hexadecimal SHA-256 digest per line. Each digest represents the exact UTF-8 bytes of a password, including any spaces. Uppercase and lowercase hex, LF and CRLF are accepted. Omit headers, counts, blank lines and plaintext. Keep the file outside the repository on a local disk, restrict write access to the operator and replace it atomically. Do not point the setting at a symlink, network mount or device.

Open Checkup on an unlocked vault or run `secrets-manager checkup run --json` with reveal permission. Check `breach_check` before interpreting `breached_passwords`.

| Status | Meaning |
|---|---|
| `not_configured` | No file was selected. |
| `unavailable` | The check was incomplete. Check the file format, permissions, size and vault readability. Partial matches are discarded. |
| `checked` | The service completed a local comparison. The array contains matching item IDs once each. An empty array means no matches in this particular list. |

A match means the saved password appears in the supplied list. It cannot establish which account was breached. Replace the password anywhere it was reused. Coverage depends entirely on the operator’s list. The service reads the file only during Checkup, after releasing the item cursor. The response excludes passwords, hashes and file paths.

## Preview environment keys

Use a disposable file containing just the assignments you want to keep. Preview with `secrets-manager vault import-env --file example.env`. Plain assignments, simple quoted values and comments are supported. The parser rejects duplicate names and shell expansion. Each assignment becomes an owner-only API key, including any non-secret configuration you included. The response contains names and, after commit, item IDs.

Add `--commit --passphrase-stdin` and provide the vault passphrase on standard input to save. Retrying the same values resumes an interrupted import. The browser and the default CLI operation leave the source file intact.

Only after moving dependent consumers off the file, add `--redact-source` to replace the assignments with comments referencing their item IDs. This disables file-based consumers. It checks an encrypted readback for every key and verifies that the file is unchanged. Comments, earlier backups and repository history remain.

## Exercise a site change

Use invented logins for the fixture. Set `SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN` to one exact loopback IP origin or an HTTPS origin under `.test`. Use the protected browser executor with a disposable site at that origin. The fixture must have the following contract. The driver must observe the success marker in a new document at the authorized origin after submission.

| Path | Additional fields | Success marker |
|---|---|---|
| `/change-password` | `#new-password` | `#changed` |
| `/login` | none | `#signed-in` |
| `/enable-two-step` | `#code` | `#two-step-enabled` |
| `/close-account` | `#code` when configured | `#account-closed` |

Each form uses `#username`, `#password` and `#submit`. Set `SECRETS_MANAGER_ROTATION_FIXTURE_CODE=required` for an owner code prompt during password changes. Use a fixture that accepts its test code in `#code` for both change and sign-in.

An owner can read rotation state on the item's `/rotation` endpoint or post `action`, current `revision` and `passphrase`. Use `stage` to encrypt a generated password, `verify` to apply and independently sign in, or `cancel` to roll back. Include `code` if required. The existing password stays active in the vault until the new sign-in succeeds. An unconfirmed submission retains the candidate across restarts. Verify again to retry only the sign-in. Cancel after dispatch checks the old password, changing it back at the site if necessary and checking again before discarding the candidate. Timeline receipts share the returned `receipt_id` as their correlation ID.

An agent can request one operation on one shared item and use its approved grant via `POST /api/v1/credential-use/account-chore` with `grant_id` and `operation`. Account operations consume one use. They reject standing access. The agent cannot supply a password, selector or destination.

- `rotate_password` stages a generated password and starts verification. The owner handles a code prompt or uncertain result.
- `enable_totp` uses the site's setup seed already saved by the owner on the item. It checks sign-in through a fresh browser session.
- `close_account` requires a confirmed site response before moving the item into the owner-only bin. Restoring a vault item does not reopen a closed site account.

The isolated SQLite and browser-executor fixture tests are in `api/rotation_test.go`. They do not demonstrate compatibility with live websites.

## Configure several accounts

Both `SECRETS_MANAGER_ACCOUNT_ADAPTER` and `SECRETS_MANAGER_KEY_ADAPTER` accept a JSON object or a JSON array of the same objects. Use one entry per workspace, vault and item combination. Two matches disable that item, regardless of array order. Unknown properties and malformed JSON disable the configuration. A change to the saved username or origin requires matching operator configuration before use. Keep keys and passphrases out of these profiles.

## Approve a site adapter

An operator may configure `SECRETS_MANAGER_ACCOUNT_ADAPTER` with one JSON object for a separately authorized account. The service accepts exact HTTPS origins and an explicit workspace, vault, item ID and username. Only forms present in the profile are supported. The example below is inert and uses an invented domain.

```json
{
  "workspace": "local", "vault": "personal", "item_id": "invented-id",
  "username": "invented", "origin": "https://site.invalid",
  "forms": {
    "rotate_password": {
      "path": "/account/password", "username": "#account", "password": "#old",
      "new_password": "#next", "submit": "#change", "success": "#changed"
    },
    "login": {
      "path": "/sign-in", "username": "#account", "password": "#password",
      "submit": "#submit", "success": "#signed-in"
    }
  }
}
```

Only operator-reviewed, single-page forms that accept an independent fresh browser session are suitable. Paths must be literal same-origin paths. Selectors must be distinct simple element IDs. A success ID must occur only after the intended action succeeds. Set `requires_code` and a `code` ID on both forms for a site that accepts the same owner-provided code at both steps. Sites that need sequential challenges or a signed-in session to reach a change form require a different adapter. The browser executor closes each lease.

For two-step setup, supply `enable_totp` and `login` forms with a `code` ID. For closure, supply a `close_account` form only with separate authorization to close that account. Site actions are irreversible outside the vault. The operation requires the corresponding one-use agent grant. Review each profile before enabling it. Remove the environment setting to disable it after any pending change is resolved. Do not put credentials or setup seeds in this configuration.

## Approve a key provider

Leave `SECRETS_MANAGER_KEY_ADAPTER` unset to disable provider actions. For one approved account, set it in the vault service environment to a JSON object like this inert example, then restart the service through its normal lifecycle.

```json
{
  "workspace": "local", "vault": "personal", "item_id": "invented-id",
  "account": "invented", "origin": "https://keys.invalid",
  "issue_path": "/keys/issue", "inspect_path": "/keys/self"
}
```

The saved API credential must have this account as its username, this exact HTTPS origin as its website and a bearer key in its encrypted token field. Keep credentials out of configuration. Approve only an endpoint you control or have reviewed for the following contract. Redirects are refused.

* GET the inspection path with the current bearer key. Return HTTP 200 and the complete effective permissions, for example `{"account":"invented","active":true,"scopes":["read","write"]}`. The single scope `read` must guarantee read-only access to that account.
* POST the issue path with the current bearer key, an `Idempotency-Key` receipt UUID and a body such as `{"account":"invented","scopes":["read"]}`. Return HTTP 200 or 201 and `{"token":"new-value"}`. Keep the current key valid. Repeat requests with the same receipt must return the same candidate without creating another key.
* Inspect the candidate using its own bearer key. The vault requires the same account, active status and exactly the requested scopes. A look-only key gets a separate owner-only item with just the new credential. Replacement retains the source permissions, item ID and history.

GET `/api/v1/vaults/{vault}/items/{id}/provider` to check configuration and the latest receipt. POST to the same path with `action` (`read_only` or `replace`), the source `revision` and a fresh owner or administrator `passphrase` in Strict mode. Open mode deliberately skips proof. The response contains receipt metadata only.

After a timeout or failed verification, retry the **same action and revision**. The vault reuses the receipt across restarts. The existing saved key stays intact until verification and the local transaction both succeed. Resolve pending operations before editing the source or changing configuration. If the provider issued an unusable candidate, use the receipt to find and retire it there. After a successful replacement, verify consumers have switched before revoking the previous key at the provider. Replacement changes the vault copy only.
