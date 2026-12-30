# Windows Lifecycle Evidence

Windows-native desktop validation uses a portable guest kit under
`scenarios/scenario-to-desktop/windows-evidence/`. The kit records private
Windows 11 x64 lifecycle phases on a disposable guest and imports the verified
captures into the controller's existing capture store. It does not require a
repository checkout on the Windows machine and never takes over the desktop.

## Guest recording

Copy `Record-WindowsLifecycle.ps1` plus `ffmpeg.exe` and `ffprobe.exe` to a
disposable Windows 11 x64 guest. Run it as an ordinary, non-elevated user in an
interactive session with a synthetic profile. The operator performs every step
manually; default mode records the primary display.

For an owner-authorized Windows machine that must keep non-Vrooli data private,
run with `-OwnedWindowOnly -WindowIdentityPath <owned-window-targets.json>`
through the same recorder and `evidence windows-guest --owned-window-only
--window-identity <path>` CLI path. The strict identity file
(`owned-window-targets/v1`) lists only approved `.exe` paths and SHA-256
digests. This mode captures verified application windows by HWND only, never
the desktop or a rectangle crop, refuses title-only/desktop fallbacks, checks
interactive session/handle identity, owner confirmation, and absence of
`consent.exe`/`LogonUI.exe` before and during capture, and stops on ambiguity or
lost identity. It supports switching from the verified installer window to the
verified application window in one attended recording, labels clip
discontinuities in the manifest, and preserves app-only clips on stop. An
incompatible FFmpeg build reports the unsupported HWND capability explicitly.
Owned-window manifests use the optional `capture_mode`, `clip_count`,
`discontinuities`, and `operator_marker_from_app_clip_timeline` fields while
legacy manifests and their invariants remain unchanged.

Record the required continuous `install` phase first, then optional `expansion`,
`update`, `restore`, and `removal` phases into the same output directory. Each
invocation validates its witness files before recording. Use `-CheckOnly` to
validate inputs without capturing; actual recording additionally requires
`-OptIn` and typing `RECORD` at the console prompt.

The script refuses blank frames, audio capture, elevation, tool downloads, and
metadata containing paths or secret-bearing labels. It writes `evidence.json`,
`recordings/<kind>-<timestamp>.mp4`, and a portable
`vrooli-windows-evidence-<run-id>.zip`. See
`scenarios/scenario-to-desktop/windows-evidence/README.md` for complete command
examples and witness roles.

## Controller import and query

Transfer the zip to the controller and import it with the local-only CLI
command:

```bash
scenario-to-desktop evidence windows-import <scenario> --pack <zip>
```

The controller verifies the manifest, file hashes, media metadata, useful
frames, and unique video bytes before persisting private recordings plus one
path-free `windows_evidence` summary capture. Query them through the normal
evidence commands:

```bash
scenario-to-desktop evidence list <scenario> --kind windows_evidence
scenario-to-desktop evidence show <scenario> <summary-capture-id> --output summary.json
```

## Approved guest orchestration and synthetic lifecycle

The native windows/amd64 CLI adds two reviewed operations:

- `scenario-to-desktop lifecycle qualify-windows` validates an already
  attended Windows journey without starting any recorder, installer,
  uninstaller or ffmpeg. It requires an immutable `windows-lifecycle-case/v1`
  with explicit `host_kind`, exact case digest, explicit guest subject and
  completed guest state/evidence verified by the existing media verifier.
  Missing, invalid, identical, swapped or same-version evidence is refused
  before output.
- `scenario-to-desktop evidence windows-guest` orchestrates an approved
  multi-phase recording case with separate human consent per scope, exact
  installer/rollback-image checks, host-kind prerequisite validation,
  preservation/association/footprint receipts, and reboot-safe `--resume`
  state. `--verify-only` checks durable state and receipts without recording.

### Host kinds and proof boundaries

`host_kind` is required in the immutable case and is part of the case digest
and every receipt. It is never inferred from a folder name or user default.

- `disposable_lab` keeps the clean-lab path truthful and bound: the exact
  closed prerequisite set including `clean_disposable_lab`, a clean disposable
  `lab.json` marker, synthetic profile, absence of declared personal installs,
  the full install/update/restore/removal action set, and the Bridge
  `disposable_lab_only` qualification bundle with `disposable_worker: true`.
  Bridge admits that bundle only for its owner-only disposable-lab case.
- `owner_laptop` is first-class existing-machine acceptance on the owner's
  non-empty Windows laptop. The device is never treated as disposable and no
  empty VM is required. It produces a distinct owner bundle
  (`windows-owner-lifecycle-result/v1` in `owner-lifecycle-result.json` and
  `owner-machine-assertion.json`) with authority
  `owner_host_existing_machine`, `proof_authority: false`,
  `clean_install_proof: false` and `disposable_worker: false`. The Bridge
  disposable decoder refuses this bundle by design. An upgrade on a real owner
  host is not clean-install proof.

An `owner_laptop` case uses the dedicated closed prerequisite set
`OwnerLaptopPrerequisites` (`isolated_synthetic_data`, `owner_capture`,
`owner_install`, `owner_license`, `owner_removal`, `rollback_identity`) and
refuses `clean_disposable_lab`; it carries an
explicit `existing_machine` block: `scope: "vrooli_owned_only"`, verified
`source_app` file identity, known `prior_installer_digest`, recoverable
`recoverable_baseline` file identity, exact Vrooli-owned `owned_targets`,
approved `owned_window_targets`, writable `app_profile_paths` (Vrooli-owned
synthetic test profile where `saved_work` lives), disjoint protected
non-personal sentinel `profile_paths` and `preserved_paths`, outside-scope
machine `preserved_registration_probes` (`HKLM\Software\...`), optional
`owned_registration_probes` (`HKLM\Software\...`), `prior_all_users_install`
and a declared distinct `prior_version`. Both install-only current-user
installs and install+update cases are valid; when update is present it uses
the declared prior version. Per-action human consent scopes are unchanged for
owner cases. Owned targets, personal install paths, app profile, protected
sentinels and evidence roots must not overlap; `personal_install_paths` are
accepted as existing non-empty personal exclusions on a laptop but are never
content-hashed or read by the CLI. Protected sentinels must be real,
non-personal files/directories disjoint from the app profile and personal
data—never point the case at photos, documents, credentials or private data.
Read-only baselines hash only those protected non-personal sentinels and owned
roots; app-owned `app_profile_paths` are writable and never treated as an
unchanged sentinel. An intentional all-users prior install works when its
owned paths and registration probes are declared explicitly; `HKCR` is always
refused. Host checks refuse any symlink, junction or reparse point component,
reparse/hidden leaf targets and hidden parents, and Windows file/path digests
refuse reparse or hidden entries.

Owner root feasibility is explicitly bounded. On a fresh per-user install the
exact future `application_executable` install root may be missing only when it
is directly pinned by the install application witness target and differs from
the existing verified source root (for example `.6` all-users
`C:\Program Files\HelloDesktop` → new per-user
`C:\Users\owner\AppData\Local\Programs\HelloDesktop`). The source root and
source app must already exist and verify; every other owned target must already
exist as a non-reparse, non-hidden directory; the missing destination's parent
must already exist and be non-hidden; arbitrary missing targets are refused.
The exception grants no ownership, execution or removal rights over the
destination parent. If the future app already exists before install, its
bytes must match the pinned post-install identity or preflight refuses. After
install, the actual installed file must match the pinned exact identity and
root/reparse/hidden protections are rechecked before receipt and at
completion. Recorder invocations do not pass `-ExecutionPolicy Bypass` and
stay under normal host PowerShell policy.

Owner root validation is phase-aware. Preflight always requires the existing
source directory, exact source app digest, direct owned source root and no
retirement exception before the first install. At verified install completion
(and resume/later verification of that completed proof), the specific
all-users prior → distinct current-user replacement—declared by
`prior_all_users_install` with owned registration probes and distinct direct
owned source/future roots—may have the old source root absent only after the
old source binary is retired. Completion still requires the exact future
install root present as a directory and the pinned installed application
present as a file with approved bytes/hash; unrelated missing owned targets,
same-root replacements, reparse/hidden roots, and an old binary still present
are refused. A residual old directory is allowed only with the old binary
gone. Fresh-run preflight still refuses a retired source root; `--verify-only`
validates persisted completed proof without inventing directories, and
in-progress resume after a completed install uses the completion phase.

Owner install authoring is pinned to exact identities:

- `owned_window_targets` may name an approved application `.exe` inside an
  owned install target, or the exact `case.Installer` file identity (same
  path, SHA-256 and byte count) outside owned install targets as the installer
  capture window. Arbitrary folders or other installer-adjacent executables
  are refused, and an owned target can never overlap the installer file or
  its folder; the exact installer exception does not grant removal ownership
  or include the installer folder in `owned_targets`.
- The install action must carry `application_executable=<path>` pinned to an
  approved owned-target window target whose exact SHA-256 is the expected
  post-install hash. That new executable path may not exist before installation
  and must differ from `source_app`; the paired recorder
  (`AllowFutureApplication`/pinned witness contract in `laptop-first`) accepts
  only that pinned path as pending and verifies the exact hash when the file
  appears. `installer=<path>` when present must equal `case.Installer.path`.
- Initial install proof must carry owned-window capture of the installer
  window then the application window: a `target_switched` discontinuity from
  the exact approved installer digest to the pinned post-install application
  digest. Application digests must match the pinned target hash; installer
  digests cannot be reused as application identity; artifact roles are closed
  per kind so cross-kind evidence (for example `update_artifact` in an install
  recording) is refused. Owner removal evidence is limited to
  `application_executable=absent` plus an outside-scope `unrelated_data`
  witness and may never claim the installer, owned targets, preserved data or
  unrelated personal paths. No disposable-machine or Bridge contract changes.

### Owner laptop capture and evidence

Only Vrooli-owned application windows are captured on owner hardware. The
owner case always invokes the paired recorder with `-OwnedWindowOnly` and
`-WindowIdentityPath`; an owner request missing either switch fails before
PowerShell starts. The identity file is CLI-authored inside the case evidence
directory as strict JSON:

```json
{"schema_version":"owned-window-targets/v1","targets":[{"path":"C:\\...\\Vrooli.exe","sha256":"sha256:..."}]}
```

Targets come only from `existing_machine.owned_window_targets` in the
approved case; there are no discovered or user-default paths. Existing
evidence must match those exact identities or the run refuses.

Preflight records the host kind, source app/baseline/prior-installer
identities, association baseline, protected non-personal sentinel digest and
owned-target baseline. Each action receipt records preservation of protected
non-personal profile/outside sentinels, registration and association evidence
plus the owned-target and owned-registration outcome digests; the app-owned
test profile is excluded from the unchanged sentinel digest and personal
paths are never hashed or read. Resume rechecks the baseline and refuses
changed protected sentinel data; explicit consent cancellation remains
terminal and cannot become verified proof. Evidence packs bind `host_kind`,
`subject`, `case_sha256` and `target`.

### Drive free-space observation

The recorder samples the drives used by the approved installer and backup
inputs (`install`), data and profile paths (`data`), lab directory (`staging`)
and recording output (`evidence`). Each local drive has one entry with its
drive letter and sorted roles. Before each reading the Windows host checks
the current drive type and refuses network or unknown mappings. It measures
free space at the drive root. Paths, volume identifiers, other drive letters
and user names stay out of these entries.

For each drive the recorder takes a baseline, samples once per second during
capture and takes a final reading. The action receipt contains
`storage_drives` with `baseline_free_bytes`, `min_free_bytes`,
`final_free_bytes`, `max_observed_drop_from_baseline_bytes`,
`sample_count`, `sample_failures` and `status`. The drop is the baseline
minus the lowest observed free space. It includes video output and any
concurrent writes on that drive. Spikes shorter than the sample interval
can be missed. Measure the retained app footprint separately.

A missing baseline or final reading fails the action with `disk_unreadable`.
An unreadable data directory fails it with `footprint_unreadable`.
Mid-run transient failures increment `sample_failures` and mark the drive
`partial` explicitly. Historical event logs without `storage_drives` remain
readable with their legacy `disk_free_before_bytes`/`disk_free_after_bytes`
fields. New receipts must match the approved drive/role plan, required bounds,
drop arithmetic and status, and legacy data-drive fields must match the new
data-drive observation. Preflight, consent and completion receipts must not
carry `storage_drives`.

The recorder flags are not proof by themselves. Every recorded phase of an
`owner_laptop` case must carry real `capture_mode: "owned_window_only"` with
`marker_time_basis: "operator_marker_from_app_clip_timeline"`, a bounded
`clip_count` and exactly `clip_count - 1` labelled discontinuities whose
required `from_sha256`/`to_sha256` digests are valid. The recorded
`application_executable` artifact and every captured discontinuity digest must
belong to the approved `owned_window_targets`, and install evidence must match
the exact approved installer digest (restore evidence the approved rollback
image). Generic desktop media, missing/partial/extraneous clip metadata,
unapproved captured digests, unreferenced zip clip members and mismatched
installer identities are refused during orchestration, attended verification,
owner lifecycle qualification and offline reimport/qualification. Legacy
manifests without `host_kind` remain readable only for isolated disposable
requests; an `owner_laptop` host kind requires owned-window proof on every
phase and case identity binding.

### Owner laptop `.6` machine → new current-user install template

A realistic, strict-parseable authoring template lives at
`scenarios/scenario-to-desktop/cli/internal/windowsguest/testdata/owner-laptop-current-user-install.example.json`.
It describes an owner `.6` Windows laptop with an existing all-users
Vrooli installation under `C:\Program Files\HelloDesktop`, distinct trusted
backup references (`rollback_image`, `recoverable_baseline`,
`prior_installer_digest`), a new per-user install target under
`C:\Users\owner\AppData\Local\Programs\HelloDesktop`, the exact installer
capture window at `C:\Transfer\hello-desktop-1.1.0-setup.exe`, and the future
`HelloDesktop.exe` pinned post-install digest/byte count before the file
exists. Synthetic `saved_work` lives in the app-owned writable test profile
`app_profile_paths`; protected `profile_paths` and `preserved_paths` are
disjoint non-personal sentinels under `C:\Users\owner\AppData\Local\VrooliSentinels`
(create them locally for the trial; never use photos, documents, credentials
or private data). The example declares realistic all-users prior owned
registration probes (`HKLM\Software\HelloDesktop`,
`HKLM\Software\Classes\.hellodesktop`), `prior_all_users_install: true`, all
closed owner prerequisites, host kind, release/prior version, subject, exact
installer/backup identities, installer/application/witness inputs, and one
`install` action. The template is an input-only authoring example using
placeholder digests—never evidence or a forged assertion. Before a real local
run, compute every path, SHA-256 and byte count on the `.6` machine and keep
secrets/personal data out of the case, manifest and proof.

Build the case from the template, copy the recorder kit locally, and run the
attended orchestration on the Windows machine (local only; never remote):

```powershell
scenario-to-desktop.exe evidence windows-guest `
  --case C:\VrooliCases\owner-current-user-install.json `
  --state-dir C:\Users\owner\AppData\Local\VrooliEvidence\owner-current-user-install-1\data\state `
  --recorder C:\Kit\Record-WindowsLifecycle.ps1 `
  --ffmpeg C:\Kit\ffmpeg.exe --ffprobe C:\Kit\ffprobe.exe
```

Then validate locally with `--verify-only` or offline with
`scenario-to-desktop lifecycle qualify-windows` using the same immutable case
digest/subject/evidence state. Tests parse the template exactly through
`LoadCase`/`DecodeCase` and verify the installer capture window, future pinned
application target and distinct backup/installer/application identities.

The recording case contract is `windows-lifecycle-case/v1`; events are
`windows-lifecycle-event/v1` and state `windows-lifecycle-state/v1`. Evidence
packs written by guest orchestration bind `subject` and `case_sha256`; update
recordings carry a distinct `prior_version`, and rollback/update artifact
identities must stay distinct from the approved installer. Per-user
`association_probes` are `HKCU\Software` only; explicit outside-scope and
all-users probes are `HKLM\Software` only. Every case, state, event and proof
document uses the shared strict JSON decoder (duplicate or case-ambiguous
keys, unknown and trailing fields refused). Qualification refuses explicit
refusal/failure events, missing or mixed recordings, receipt/manifest
recording identity mismatch, forged state fields, changed host kind or
preservation baseline, and any recording outside the approved case.

## Privacy and authority

Imports are accepted only from a direct loopback controller request, with no
forwarding headers. Raw recordings stay private and unredacted. Import proves
file integrity and decodable operator-supplied media only; it does not create
a desktop journey disposition, validation matrix verdict, release-gate result,
or communication proof. Release and validation authority remains with the
existing journey and governance owners.
