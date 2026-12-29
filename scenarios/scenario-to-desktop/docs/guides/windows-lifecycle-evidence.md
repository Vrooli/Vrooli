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
manually; ffmpeg only records the primary display.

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

## Privacy and authority

Imports are accepted only from a direct loopback controller request, with no
forwarding headers. Raw recordings stay private and unredacted. Import proves
file integrity and decodable operator-supplied media only; it does not create
a desktop journey disposition, validation matrix verdict, release-gate result,
or communication proof. Release and validation authority remains with the
existing journey and governance owners.
