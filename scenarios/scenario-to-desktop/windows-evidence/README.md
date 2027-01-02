# Windows lifecycle evidence kit

This folder is the portable guest kit for private Windows 11 x64 desktop
lifecycle recordings. Copy `Record-WindowsLifecycle.ps1`, `ffmpeg.exe`, and
`ffprobe.exe` (or have ffmpeg/ffprobe on `PATH`) to a disposable, non-elevated
Windows 11 x64 guest. No repository checkout is required on the guest.

The default disposable-guest mode runs `ffmpeg -f gdigrab` on the primary
display. The `-OwnedWindowOnly` mode never runs desktop gdigrab: it records only
approved application windows by HWND and never captures the desktop, a
rectangle crop, or an unrelated window. Both modes never send input, capture
audio, elevate, download tools, or record a host name, user name, or path into
`evidence.json`.

## Record

Run Windows PowerShell 5.1 as an ordinary user in an interactive desktop
session. Start with a check-only run, then record one phase per invocation into
the same output directory. The commands below are for an isolated disposable desktop.
On an owner laptop, use the [attended guest workflow](../docs/guides/windows-lifecycle-evidence.md)
with a reviewed case. Keep the host execution policy in effect. For direct PowerShell use,
pass a single array to `-Witness`. Native `-File` callers use one `-WitnessList` value
with entries separated by a pipe, a character excluded from Windows paths.

```powershell
.\Record-WindowsLifecycle.ps1 -Kind install `
  -Scenario hello-desktop -SyntheticProfile evidence-guest `
  -ReleaseId hello-desktop-1.0.0 -ReleaseVersion 1.0.0 `
  -ReleaseArtifact C:\Transfer\hello-desktop-setup.exe `
  -Witness @('application_executable=C:\Users\guest\AppData\Local\Programs\Hello\Hello.exe', 'saved_work=C:\Users\guest\Documents\hello.txt') `
  -OutputDirectory C:\Transfer\win-evidence -CheckOnly

.\Record-WindowsLifecycle.ps1 -Kind install `
  -Scenario hello-desktop -SyntheticProfile evidence-guest `
  -ReleaseId hello-desktop-1.0.0 -ReleaseVersion 1.0.0 `
  -ReleaseArtifact C:\Transfer\hello-desktop-setup.exe `
  -Witness @('application_executable=C:\Users\guest\AppData\Local\Programs\Hello\Hello.exe', 'saved_work=C:\Users\guest\Documents\hello.txt') `
  -OutputDirectory C:\Transfer\win-evidence -OptIn
```

`install` is required and must be one continuous recording from download
through installer, startup, and first saved work. Optional kinds reuse the same
pack: `expansion`, `update`, `restore`, and `removal`. Each kind requires the
witness roles listed by its check-only run (for example `update` needs
`update_artifact`, `application_executable`, `saved_work`; `restore` needs
matching `restore_source` and `saved_work`; `removal` needs
`application_executable=absent` and `unrelated_data=<file>`).

Recording requires both the explicit `-OptIn` flag and typing `RECORD` at the
console prompt. Tool resolution has a fixed candidate order: an explicit
`-FfmpegPath`/`-FfprobePath` must exist and never falls back, otherwise the
script-adjacent `ffmpeg.exe`/`ffprobe.exe` wins over `PATH`. Escape cancels and
removes the partial recording.

`update` recordings require `-PriorVersion` distinct from `-ReleaseVersion` and
write it as `release.prior_version`. Guest-orchestrated recordings also pass
`-GuestSubject` and `-GuestCaseDigest` together; the pack then binds the exact
per-user guest subject and immutable case digest (`subject`, `case_sha256`).
Appending to an existing pack refuses a different scenario, profile, target,
OS/display version, consent, producer, run identity or guest binding, and
refuses duplicate or incomplete recording identities. Standalone recordings may
omit the guest binding, but lifecycle qualification requires it.

## App-window-only mode (personal Windows machine)

Pass `-OwnedWindowOnly` together with `-WindowIdentityPath`, pointing to a
local strict UTF-8 JSON file:

```json
{
  "schema_version": "owned-window-targets/v1",
  "targets": [
    { "path": "C:\\Transfer\\hello-desktop-setup.exe", "sha256": "sha256:<64 lowercase hex>" },
    { "path": "C:\\Users\\owner\\AppData\\Local\\Programs\\Hello\\Hello.exe", "sha256": "sha256:<64 lowercase hex>" }
  ]
}
```

The identity file rejects duplicate or case-ambiguous keys, unknown fields,
trailing JSON, relative/UNC/traversal paths, wildcard or alternate-data-stream
syntax, reserved device names, trailing-dot/space segments, non-`.exe` targets,
and symlink/junction/reparse components anywhere in a path. Existing paths must
match their approved SHA-256. Targets are the only executable images that may
be captured. The script refuses before capture when no active display, session
or ffmpeg/ffprobe is available, validates the interactive ordinary-user session
and that no `consent.exe` or `LogonUI.exe` security/lock prompt is present
before consent and during capture. It requires `-OptIn` and typing `RECORD`,
and explains that only approved windows are recorded.

### Owner-laptop first install

For an `owner_laptop` `install`, the reviewed identity file may include one
future application target whose exact path and SHA-256 came from the verified
installer inventory (the preapproved pinned application identity) before that
file exists. The existing installer target is mandatory and must match both
the existing installer witness/release artifact path and SHA-256 at start and
completion. The `application_executable` witness must name that pinned target
path, and the `saved_work` witness may also name a safe future path. Future
paths are only accepted when `-HostKind owner_laptop`, `-Kind install` and
`-OwnedWindowOnly` are all present; only the pinned application witness target
may be absent and only `application_executable`/`saved_work` witnesses may be
pending. Missing paths are checked for safe local syntax and reparse-free
existing ancestors now, and resolved, hashed and verified at completion:
`application_executable` must exist with the pinned SHA-256 and `saved_work`
must exist as a non-empty regular file. Any missing/mismatched witness, changed
installer or changed/unapproved target fails closed, preserves app-only clips
and writes the honest stop sidecar; `evidence.json` stays path-free and is not
committed on failure. No wildcard, title-only, desktop, crop or symlink/reparse
capture path exists.

The `owner_laptop` identity file still needs `-GuestSubject` and
`-GuestCaseDigest` case binding; use the exact subject/case values from the
approved case. The CLI currently derives `owned-window-targets.json` only from
existing `existing_machine.owned_window_targets` and requires a full existing
case; first-install CLI changes (passing the future pinned application witness
and preapproved target from installer inventory) are a separate CLI owner
handoff, not changed by the recorder kit.

The local FFmpeg must support verified-HWND window capture. With the approved
Gyan Windows FFmpeg 9.1 build, the recorder prefers the Windows Graphics Capture
source filter `gfxcapture` with the exact positive verified target
(`gfxcapture=hwnd=<handle>:display_border=1:capture_cursor=0:max_framerate=<fps>,hwdownload,format=bgra,format=yuv420p,...`).
It checks the filter list, its help for the required `hwnd`, `display_border`,
`capture_cursor` and `max_framerate` options, and an option-parse probe; an
advertised but incomplete/unsupported filter fails closed. The source never
selects a window by title, class, executable pattern or monitor, and never uses
a rectangle/crop, whole-display or desktop fallback.
`-CaptureBackend` accepts `auto` (default), `gfxcapture` or `gdigrab`. `auto`
uses verified-HWND `gfxcapture` when the build supports it and falls back to
verified-HWND `gdigrab` only when the build has no `gfxcapture` filter. Explicit
`gfxcapture` fails closed when unavailable; explicit `gdigrab` keeps the
HWND-only compatibility path. For `install` recordings,
`-InstallerGdigrabHwnd` explicitly selects verified-HWND `gdigrab` for the
approved installer target when its witness path and SHA-256 match an approved
target, while the application target still prefers verified-HWND `gfxcapture`.
Both backends disable the mouse cursor in owned-window mode (`capture_cursor=0`
or `-draw_mouse 0`), encode video only (no audio), revalidate the approved
process, session, positive handle and pinned SHA-256 before every segment and
throughout capture, and stop immediately on an approved-hash change,
missing/changed handle, ambiguous multiple approved windows, security prompt,
or session lock. Process cleanup uses the existing graceful `q` then kill
fallback. When the approved window disappears or closes, capture stops
immediately and finalizes the active clip gracefully; no other window is
captured while the recorder waits within the switch grace period. If the last
approved window closes during the final phase, the recorder may finish the
already-recorded clips after the grace period instead of discarding the run.
During earlier phases, expiry or any uncertain identity/security condition stops
the run, writes the incomplete stop sidecar and preserves every raw clip. If
ffmpeg exits while the same approved process, handle and pinned hash remain
verified, the recorder may restart only that exact HWND (bounded retries) and
records a `capture_restarted` discontinuity; it never switches to a fallback
source or another window. Every app-only clip is checked for non-black useful
frames before it can be concatenated or committed; frame validation masks the
outer 16px so the `display_border=1` highlight or window frame cannot make an
all-black app window look useful. Black clips and empty recordings fail closed
and preserve the stop sidecar, and `evidence.json` is not committed on failure.

Owner filming setup: close unrelated approved-window copies before typing
`RECORD`, keep the approved installer or application window visible on the
interactive desktop, and avoid resizing or closing the wizard until its final
phase. Press Enter at each phase prompt and before closing the last approved
window. If a window closes unexpectedly, leave it closed for the grace period
so capture finalization completes, or press Enter if the final phase is already
active. The stop sidecar (`owned-window-stop-<kind>-<timestamp>.json`) records
only relative clip paths, exit codes, finalization state, dimensions when
ffprobe can safely read them, and a sanitized failure `stage`, `class` and
`exit_code`; raw stderr, absolute paths, titles and window identity never enter
the receipt. If a clip is 48 bytes or has no readable dimensions, the sidecar
marks it incomplete and keeps it for local diagnosis instead of treating it as
usable evidence. These behaviors are covered by static regression tests and
fixture checks on Linux; they have not been verified with a live Windows
capture in this change.
The operator may switch from the verified installer window to the verified
application window inside one attended recording when only approved windows are
present; gaps are recorded, not hidden.

`owner_laptop` recordings require `-GuestSubject` and `-GuestCaseDigest` so
the pack stays bound to the approved case; the deprecated host-kind-less
manifest remains readable only for isolated disposable requests.

`evidence.json` for owned-window recordings adds `host_kind`,
`capture_mode: "owned_window_only"`, `clip_count`, and (when present)
`discontinuities` with `at_ms`, `gap_ms`, `reason`, and required verified
executable digests `from_sha256`/`to_sha256`. `continuous` is true only for a
single uninterrupted clip; multi-clip recordings are `continuous: false` with
exactly one labelled discontinuity per extra clip (`clip_count - 1`) on the
app-only clip timeline. Phase markers use
`marker_time_basis: "operator_marker_from_app_clip_timeline"`. Every recorded
phase of an `owner_laptop` pack must carry `owned_window_only` proof; generic
desktop recordings, unbound target digests and extra clip members are refused
for owner evidence. Raw app-only clip segments and a stop sidecar are
preserved locally on failure instead of deleting evidence; the portable zip
contains only `evidence.json` and manifest-referenced recordings.

The CLI guest orchestrator forwards the same mode with
`--owned-window-only --window-identity <path> --host-kind <kind>`; it refuses a
partial pair and owner_laptop requests without owned-window mode.

## Transfer and import

The successful run writes `evidence.json`, `recordings/*.mp4`, and a portable
`vrooli-windows-evidence-<run-id>.zip`. Transfer only that zip to the local
controller and run:

```bash
scenario-to-desktop evidence windows-import hello-desktop \
  --pack /path/to/vrooli-windows-evidence-<run-id>.zip
```

Inspect the private captures with the existing evidence commands:

```bash
scenario-to-desktop evidence list hello-desktop --kind windows_evidence
scenario-to-desktop evidence show hello-desktop <summary-capture-id> --output summary.json
scenario-to-desktop evidence export hello-desktop --output /path/to/export
```

## Approved multi-phase guest qualification

The cross-compiled `scenario-to-desktop` CLI (windows/amd64) can orchestrate
several approved recording phases with durable state, per-action consent,
exact installer and rollback-image verification, association snapshots and
time/footprint receipts:

```powershell
scenario-to-desktop.exe evidence windows-guest `
  --case C:\Transfer\approved-case.json `
  --state-dir C:\Qual\run-1\data\state `
  --recorder .\Record-WindowsLifecycle.ps1 `
  --resume
```

The signed-off `approved-case.json` (`windows-lifecycle-case/v1`) binds the
scenario, run, subject, exact synthetic lab profile, exact prerequisites,
release (and distinct `prior_version` for updates), installer digest/size,
distinct rollback-image digest/size, lab/data roots, personal-install paths to
preserve, per-user `HKCU\Software` association probes (machine-wide scopes are
refused) and approved action kinds with witnesses. Before each
action the CLI prompts separately for every required scope (`install`,
`license`, `privileges`, `filming`, `removal`, `trust`) and never answers for
the operator. It stops without touching any security prompt, refuses an
elevated or non-interactive session, refuses a personal install collision and
requires a clean `lab.json` marker under `lab_root`. State and an append-only
event log are written under `--state-dir`; re-run with `--resume` after a
reboot to continue only incomplete actions. `--verify-only` validates case,
state, receipts, manifest and recording identities without capturing. All proof
documents use the shared strict JSON owner, so duplicate or case-ambiguous
fields, missing or mixed recordings, explicit refusal/failure events, mismatched
recording ids/digests/prior versions and rollback identities are refused.

## Static regression tests

`tests/test_owned_window.py` runs on Linux without capture or installation:

```bash
python3 scenarios/scenario-to-desktop/windows-evidence/tests/test_owned_window.py
```

It verifies the owned-window flags and strict target fixtures, that the owned
branch never constructs desktop `gdigrab`, title, monitor, pattern or
crop/audio fallbacks, that exact verified-HWND `gfxcapture` with
`display_border=1`, `capture_cursor=0` and `max_framerate` is preferred with an
explicit installer `gdigrab`-HWND compatibility choice and fail-closed backend
capability checks, that black clips and empty recordings are refused per clip,
that identity/hash/session/handle/prompt/lock guards and clip discontinuity
labeling are present, and runs the PowerShell AST parser automatically when
`pwsh` or `powershell` is installed. It is a static/fixture regression only,
not a native Windows recording claim; the real Gyan FFmpeg 9.1 laptop trial is
separate.

## Authority and limits

Import verifies the manifest allowlist, file hashes, video decoding, useful
frames, dimensions, and duration before copying bytes into the private capture
store. It is a local-only controller operation and returns path-free metadata.
It does not create a desktop validation journey, matrix result, release gate,
or communication proof. The recordings are operator-supplied raw pixel evidence;
they are not redacted and must be handled privately.
