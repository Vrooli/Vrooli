# Windows Prior-Installation Preflight

`scenario-to-desktop windows-prior check` is a read-only, deterministic
preflight for an older Windows installation that predates
`resources/desktop-files.v1`. It verifies the complete prior installed tree,
the generated uninstaller, the available prior installer and the registered
identity before an attended **separate OS uninstall and reinstall**. It never
runs an installer, uninstaller, shell, recorder or PowerShell command, never
elevates or triggers UAC, never edits the registry and never writes a report
file.

The command is intentionally not an in-place update path. The legacy NSIS
in-place guard remains unchanged and still refuses a prior installation without
the ownership record. A passing preflight is not clean-install proof, release
authority or removal proof.

## Inputs

The approved inventory uses the exact private `.6` schema (no
`schema_version` field): `guid`, `installer` (`architecture`, `bytes`,
`certificate_table_size`, `name`, `sha256`, `sha512`), `payload` (relative
file names mapped to `bytes` and `sha256`), `payload_bytes`, `scope`,
`uninstaller` (`bytes`, `sha256`) and `version`. Unknown, duplicate,
case-ambiguous and trailing JSON fields are refused by the shared strict JSON
owner.

Supply the exact inventory bytes and their independently approved digest
separately. The installer digest is also supplied explicitly and must match the
inventory. The command derives the application executable and uninstaller name
from the approved payload; it does not hardcode an application name.

```powershell
scenario-to-desktop.exe windows-prior check `
  --inventory C:\Transfer\Prior.json `
  --inventory-digest sha256:<approved-inventory-file-digest> `
  --installer C:\Transfer\<prior-installer>.exe `
  --installer-digest sha256:<approved-installer-digest> `
  --root "C:\Program Files\<App>"
```

Add `--json` for the machine-readable report. The command exits `0` only when
`status` is `passed`; any refusal exits non-zero and lists clear reason codes.
The report is privacy-safe: it contains digests, counts, GUID, scope, hive,
registry view, version and reasons, never absolute host paths, user names or
host names.

## Checks

- The inventory file is a regular non-reparse, non-hardlinked file whose exact
  bytes match `--inventory-digest`.
- The inventory is valid: canonical lowercase UUID, supported scope, safe
  version, valid installer/uninstaller identities, non-empty payload with
  valid Windows relative names, no case-ambiguous names, exact
  `payload_bytes`, one root-level `.exe`, and no payload collision with the
  derived uninstaller.
- The prior installer is available at `--installer`, has the approved name,
  size, SHA-256 and SHA-512, and is not inside the installation root.
- The exact installation root is a drive-local absolute path that is not a
  drive root, not a protected profile/system/Program Files boundary, not an
  ancestor of one and not inside the Windows system directory.
- The observed tree is walked without following links, junctions, reparse
  points or hardlinks. Every expected file and directory must exist with the
  approved bytes; unknown files, unknown directories, missing entries, changed
  bytes, wrong types and duplicate entries are refused. The separately
  verified uninstaller must exist at the root with its approved size and
  digest.
- Registration is unique: the expected machine (`HKLM`, `/allusers`) or
  current-user (`HKCU`, `/currentuser`) hive must contain exactly one registry
  view with both the install and uninstall keys for the GUID. The other view
  and the other hive must be absent. `InstallLocation` must equal the exact
  root, `UninstallString` must be the exact quoted uninstaller path plus the
  scope switch, `DisplayVersion` must equal the inventory version, and legacy
  installations must not carry `DesktopFileList` or `DesktopRemoval`.
- Every run re-observes the host. A saved report is only a point-in-time
  observation and is never accepted as input.

## Safe upgrade gate

1. Obtain the approved inventory and its independently approved file digest,
   plus the approved prior installer digest.
2. Run the preflight on the native Windows x64 host as an ordinary user.
3. Require `status: passed` and review the reported GUID, version, tree counts
   and registry hive/view.
4. Only after a passing fresh run, perform the attended **separate OS
   uninstall** (for example through Windows Settings) and then the attended
   reinstall. Do not use an in-place update for this legacy cohort.
5. If the preflight refuses, do not remove or replace anything. Use the reason
   codes to investigate; do not edit the inventory, registry or installation
   tree to make a refusal pass.

The command itself never performs removal or installation. It also does not
sign, establish publisher trust, publish or elevate.

## Host and tests

The production adapter is the native `windows/amd64` host; other platforms
return `unsupported_host`. Portable fixture tests cover the exact schema,
digests, tree differences, links/hardlinks, registration identity, unsafe
roots, privacy and fresh re-observation:

```bash
GOMAXPROCS=2 go test ./internal/windowsprior ./domains/windowsprior -count=1
GOOS=windows GOARCH=amd64 GOMAXPROCS=2 go build -o /dev/null .
```
