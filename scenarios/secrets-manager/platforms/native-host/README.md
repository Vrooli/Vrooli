# Secrets Manager native host

This directory owns the versioned browser native-messaging boundary. The
protocol library enforces bounded frames, exact enrolled extension identity,
session expiry, one-time nonces, origin/tab/frame/document/item-revision
binding, and revoke/disconnect behavior before an authority adapter can return
a credential.

## Join the private vault

Follow [the private service guide](../../docs/operations/VAULT-ACCOUNT.md) to
verify the local service and its address. Never pair to an unknown listener.
Use a trusted OS account, launcher, installed host binary and browser profile.
The OS user running the native program can access its configuration. The
service's separate database account does not protect a compromised browser.

Set `SECRETS_MANAGER_NATIVE_HOST_URL` in the browser launch environment, or
place this initial JSON in the user's configuration directory under
`vrooli/secrets-manager/browser.json` with mode 0600. On Linux the default
path is `~/.config/vrooli/secrets-manager/browser.json`. Use the installation's
verified port. Keep the file outside the extension and source tree.

```json
{"url":"http://127.0.0.1:19437"}
```

The popup and shared catalog open without pairing. For private records, select **Open private logins** and then **Join this browser** when requested. Enter the displayed number and a
device name in the app's Settings, then confirm in the extension before the
number expires. The claim stays in host memory. The host stores the revocable
device token by replacing the configuration file. This identity belongs to the
native program under that OS user, so profiles sharing the same binary and
configuration share that pairing. Unlock still requires the vault passphrase in
Strict mode. Revoke the device in Settings to end the pairing.

## Connect to the local Secrets Manager scenario

For an existing scenario, verify the listener with
`vrooli scenario port secrets-manager API_PORT` and check its health.
To use the same project transport credential as the API, set the following
in the mode 0600 file above, substituting the verified port. Preserve existing
private device pairings.

```json
{"url":"http://127.0.0.1:18843","project_transport":true}
```

The host resolves `vrooli/secrets-manager/native-host` field
`transport-token` in memory at startup. A paired device or explicit transport
token takes precedence. The host never forwards the project credential to an
alternate launch URL. If resolution fails, the host stays unavailable.
Sign-in and grant checks still apply.

## Other authority configurations

An existing authority may supply both `SECRETS_MANAGER_NATIVE_HOST_URL` and
`SECRETS_MANAGER_NATIVE_HOST_TOKEN` through the protected launch environment.
Use an exact IPv4 loopback HTTP origin with a port or a trusted HTTPS service.
The private device flow above uses only loopback. Keep transport tokens out of
manifests, command arguments and log files. Sign in when prompted. Use only
invented logins in Open mode.

The adapter uses a fixed list of owner operations for sign-in,
vault lock, unlock, proof, request decisions and revocation. Item actions go
through `/api/v1/native-host/*`. A human row press requests a one-use grant.
Neither the page nor the extension supplies an arbitrary upstream URL. The
server independently checks its authorization mode and each operation.
Use a loopback URL or a trusted HTTPS authority. Session capabilities stay in
memory. It writes protocol frames only to stdout and sends diagnostics to
stderr. It does not invoke a shell or treat environment state as an enrollment
authority.

Chrome requires the registered name `com.vrooli.secrets_manager`.
Re-register any older hyphenated manifest using the supported installer.

The control plane owns installation. After placing the release host binary at
an absolute path, register the exact released extension identity with:

```bash
vrooli credentials extensions install \
  --host-path /absolute/path/secrets-manager-native-host \
  --extension-id glkbmfelkldgpbiogkcbagnifkiedgkb \
  --browser chrome
vrooli credentials extensions status \
  --host-path /absolute/path/secrets-manager-native-host \
  --extension-id glkbmfelkldgpbiogkcbagnifkiedgkb \
  --browser chrome
```

Use `--browser chromium`, `--browser firefox`, or `--browser all` for the
other supported registration targets. Removal is explicit:

```bash
vrooli credentials extensions uninstall \
  --host-path /absolute/path/secrets-manager-native-host \
  --extension-id glkbmfelkldgpbiogkcbagnifkiedgkb \
  --browser chrome --yes
```

The installer writes only the public native-messaging manifest and, on
Windows, the per-user registry pointer. Chromium uses `allowed_origins`;
Firefox uses `allowed_extensions`. The manifests under `manifests/` remain
reviewable templates for release packaging and troubleshooting. Each OS still
requires a real browser exchange receipt before release support is declared.
