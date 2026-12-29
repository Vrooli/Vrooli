# Windows lifecycle evidence kit

This folder is the portable guest kit for private Windows 11 x64 desktop
lifecycle recordings. Copy `Record-WindowsLifecycle.ps1`, `ffmpeg.exe`, and
`ffprobe.exe` (or have ffmpeg/ffprobe on `PATH`) to a disposable, non-elevated
Windows 11 x64 guest. No repository checkout is required on the guest.

The recorder only runs `ffmpeg -f gdigrab` on the primary display. It never
sends input, captures audio, elevates, downloads tools, or records a host name,
user name, or path into `evidence.json`.

## Record

Run Windows PowerShell 5.1 as an ordinary user in an interactive desktop
session. Start with a check-only run, then record one phase per invocation into
the same output directory:

```powershell
.\Record-WindowsLifecycle.ps1 -Kind install `
  -Scenario hello-desktop -SyntheticProfile evidence-guest `
  -ReleaseId hello-desktop-1.0.0 -ReleaseVersion 1.0.0 `
  -ReleaseArtifact C:\Transfer\hello-desktop-setup.exe `
  -Witness application_executable=C:\Users\guest\AppData\Local\Programs\Hello\Hello.exe `
  -Witness saved_work=C:\Users\guest\Documents\hello.txt `
  -OutputDirectory C:\Transfer\win-evidence -CheckOnly

.\Record-WindowsLifecycle.ps1 -Kind install `
  -Scenario hello-desktop -SyntheticProfile evidence-guest `
  -ReleaseId hello-desktop-1.0.0 -ReleaseVersion 1.0.0 `
  -ReleaseArtifact C:\Transfer\hello-desktop-setup.exe `
  -Witness application_executable=C:\Users\guest\AppData\Local\Programs\Hello\Hello.exe `
  -Witness saved_work=C:\Users\guest\Documents\hello.txt `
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
console prompt. Use `-FfmpegPath`/`-FfprobePath` if the tools are not beside the
script or on `PATH`. Escape cancels and removes the partial recording.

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

## Authority and limits

Import verifies the manifest allowlist, file hashes, video decoding, useful
frames, dimensions, and duration before copying bytes into the private capture
store. It is a local-only controller operation and returns path-free metadata.
It does not create a desktop validation journey, matrix result, release gate,
or communication proof. The recordings are operator-supplied raw pixel evidence;
they are not redacted and must be handled privately.
