#!/usr/bin/env python3
"""Static regression and strict fixture checks for owned-window recording.

No Windows capture, installer, network, credential or personal path is used.
The PowerShell syntax check runs only when a PowerShell executable exists.
"""
from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "Record-WindowsLifecycle.ps1"
FIXTURE = Path(__file__).resolve().parent / "fixtures" / "owned-window-targets.valid.json"
SCHEMA = "owned-window-targets/v1"
SHA = re.compile(r"^sha256:[a-f0-9]{64}$")
WIN_PATH = re.compile(r"^[A-Za-z]:\\")


class StrictJSONError(ValueError):
    pass


def _pairs(pairs):
    obj = {}
    for key, value in pairs:
        if key in obj:
            raise StrictJSONError(f"duplicate or case-ambiguous key {key!r}")
        obj[key] = value
    return obj


def strict_json(text: str):
    try:
        return json.loads(text, object_pairs_hook=_pairs)
    except (json.JSONDecodeError, StrictJSONError) as exc:
        raise StrictJSONError(str(exc)) from exc


def validate_safe_windows_path(path: str):
    """Mirror the recorder's strict local Windows path rejection rules."""
    if not isinstance(path, str) or not path or path != path.strip() or len(path) < 4 or len(path) > 1024:
        raise StrictJSONError("path must be a bounded trimmed local absolute path")
    if any(ord(ch) < 0x20 or ord(ch) == 0x7F for ch in path) or any(ch in '*?<>|"' for ch in path):
        raise StrictJSONError("control or wildcard character in path")
    if "/" in path or not WIN_PATH.match(path) or path.startswith("\\\\"):
        raise StrictJSONError("path must be an absolute local drive path using backslashes")
    if ":" in path[2:] or path.endswith("\\"):
        raise StrictJSONError("alternate stream, drive-relative prefix or trailing separator refused")
    parts = path[3:].split("\\")
    if not (1 <= len(parts) <= 64):
        raise StrictJSONError("invalid path depth")
    reserved = re.compile(r"^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(\..*)?$", re.I)
    for part in parts:
        if not part or part in (".", "..") or part.endswith(".") or part.endswith(" "):
            raise StrictJSONError("empty, relative, trailing-dot or trailing-space segment")
        if reserved.match(part):
            raise StrictJSONError("reserved Windows device name")


def validate_owned_window_targets(raw: bytes):
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError as exc:
        raise StrictJSONError("not UTF-8") from exc
    if text.startswith("\ufeff"):
        raise StrictJSONError("byte-order mark refused")
    root = strict_json(text)
    if not isinstance(root, dict) or set(root) != {"schema_version", "targets"}:
        raise StrictJSONError("root must contain exactly schema_version and targets")
    if root["schema_version"] != SCHEMA:
        raise StrictJSONError("wrong schema_version")
    targets = root["targets"]
    if not isinstance(targets, list) or not (1 <= len(targets) <= 16):
        raise StrictJSONError("targets must be a bounded non-empty array")
    seen = set()
    for item in targets:
        if not isinstance(item, dict) or set(item) != {"path", "sha256"}:
            raise StrictJSONError("target must contain exactly path and sha256")
        path, digest = item["path"], item["sha256"]
        if not isinstance(path, str) or not isinstance(digest, str):
            raise StrictJSONError("target fields must be strings")
        validate_safe_windows_path(path)
        if not path.lower().endswith(".exe"):
            raise StrictJSONError("target must be an exe")
        if not SHA.match(digest):
            raise StrictJSONError("sha256 must be sha256:<64 lowercase hex>")
        key = path.lower()
        if key in seen:
            raise StrictJSONError("duplicate target path")
        seen.add(key)
    return root


def source() -> str:
    return SCRIPT.read_text(encoding="utf-8")


def test_flags_and_identity_contract():
    text = source()
    for needle in (
        "[string]$WindowIdentityPath",
        "[switch]$OwnedWindowOnly",
        "owned-window-targets/v1",
        "function Read-OwnedWindowTargets",
        "function Read-StrictJsonDocument",
        "duplicate or case-ambiguous key",
        "schema_version and targets",
        "sha256:<64 lowercase hex>",
        "reparse point",
        "executable hash does not match the approved sha256",
    ):
        assert needle in text, f"missing contract marker: {needle}"


def test_owned_mode_never_uses_desktop_gdigrab_or_unsafe_fallbacks():
    text = source()
    assert text.count("'-i', 'desktop'") == 1, "desktop gdigrab must occur only once in legacy mode"
    assert "title=" not in text, "title-only window capture is forbidden"
    for forbidden in (
        "-show_region", "offset_x", "offset_y", "video_size", "crop=", "dshow", "-f dshow",
        "window_title", "window_exe", "window_class", "monitor_idx", "hmonitor",
        "crop_left", "crop_top", "crop_right", "crop_bottom", "-f gfxcapture",
    ):
        assert forbidden not in text, f"forbidden capture option present: {forbidden}"
    owned = re.search(r"if \(\$OwnedWindowOnly\) \{\s*\$ownedContext = @\{.*?\n    \}\n    else \{", text, re.S)
    assert owned, "owned branch not found before legacy recording branch"
    assert "desktop" not in owned.group(0).lower()
    assert "Invoke-OwnedWindowRecording" in owned.group(0)
    # Owned-window gdigrab is only an explicit verified-HWND compatibility backend.
    assert "gdigrab" in owned.group(0).lower()
    assert "gfxcapture" in owned.group(0).lower()
    assert "preferredBackend" in owned.group(0)
    # Legacy desktop capture must remain in the explicit non-owned branch only.
    assert re.search(r"else \{\s*Write-Host \"Recording starts now.*?'-i', 'desktop'", text, re.S)
    assert "Assert-OwnedWindowFfmpegCapability" in text
    assert "hwnd=0x" in text
    assert "desktop and title capture fallbacks are disabled" in text


def test_gfxcapture_exact_hwnd_options_cleanup_and_fail_closed_backends():
    text = source()
    for needle in (
        "[ValidateSet('auto', 'gfxcapture', 'gdigrab')]",
        "[string]$CaptureBackend = 'auto'",
        "[switch]$InstallerGdigrabHwnd",
        "function Invoke-OwnedFfmpegProbe",
        "function Get-OwnedGfxcaptureCapability",
        "function Assert-OwnedGdigrabHwndCapability",
        "function Resolve-OwnedCaptureBackend",
        "foreach ($option in @('hwnd', 'display_border', 'capture_cursor', 'max_framerate'))",
        "gfxcapture=hwnd={0}:display_border=1:capture_cursor=0:max_framerate={1},hwdownload,format=bgra,format=yuv420p",
        "'-map', '[vout]'",
        "'-an'",
        "'-draw_mouse', '0'",
        "approved window handle is missing or not a positive verified HWND",
        "verified HWND gfxcapture capture is unavailable",
        "verified HWND gdigrab capture is unavailable",
        "gfxcapture is missing required option",
        "gfxcapture rejected required options",
        "gfxcapture option probe hung on an invalid window handle",
        "refusing owned-window capture",
        "installer_capture_backend",
        "installerMatched",
        "requires the installer witness path and sha256 to match an approved existing window target",
        "capture_backend = [string]$segment['backend']",
    ):
        assert needle in text, f"missing gfxcapture contract marker: {needle}"
    # Every gfxcapture filtergraph uses the exact verified HWND; no bare source.
    assert re.search(r"gfxcapture=(?!hwnd=)", text) is None
    # Owned gdigrab uses verified HWND and disables the cursor; only legacy desktop draws it.
    assert "'-i', ('hwnd={0}' -f $exactHandle)" in text
    assert text.count("'-draw_mouse', '0'") == 1
    assert text.count("'-draw_mouse', '1'") == 1
    assert "preferredBackend = [string]$ownedCapabilities['preferredBackend']" in text
    assert "Assert-OwnedWindowFfmpegCapability -Ffmpeg $ffmpeg -RequestedBackend $CaptureBackend -NeedInstallerGdigrab ([bool]$InstallerGdigrabHwnd)" in text


def test_black_clips_and_empty_evidence_are_refused_per_clip():
    text = source()
    for needle in (
        "app-window clip {0} has no useful application frames (black or empty); refusing black evidence",
        "no app-only clip was recorded",
        "recording has no useful application frames; keep the real application visible and do not record a blank desktop",
        "select='not(mod(n,5))'",
        "drawbox=x=0:y=0:w=iw:h=16:color=black:t=fill",
        "display_border",
        "if (-not (Test-UsefulFrames -Ffmpeg ([string]$Context['ffmpeg']) -VideoPath ([string]$segment['path'])))",
    ):
        assert needle in text, f"missing black-clip refusal marker: {needle}"
    start = text.index("function Complete-OwnedWindowClips")
    end = text.index("function Wait-ForOwnedPhase")
    body = text[start:end]
    assert "Test-UsefulFrames" in body
    assert "refusing black evidence" in body
    assert body.index("refusing black evidence") < body.index("Move-Item")


def test_identity_hash_session_handle_and_prompt_checks():
    text = source()
    for needle in (
        "Get-OwnedVerifiedDigest",
        "Get-Sha256Digest -Path",
        "MainWindowHandle",
        "SessionId",
        "Get-OwnedBlockedReason",
        "Get-Process -Name 'consent'",
        "Get-Process -Name 'LogonUI'",
        "-OwnedWindowOnly requires -WindowIdentityPath",
        "$confirmation = Read-Host 'Type RECORD (exact uppercase) to start recording'",
        "if ($confirmation -cne 'RECORD')",
        "identity_lost",
        "identity_ambiguous",
        "target_switched",
        "target_lost",
        "security_prompt",
        "session_locked",
        "capture_mode",
        "clip_count",
        "discontinuities",
        "operator_marker_from_app_clip_timeline",
        "host_kind",
        "HostKindOwnerLaptop",
        "Preserving app-only clips",
        "Write-OwnedWindowStopRecord",
    ):
        assert needle in text, f"missing safety contract marker: {needle}"
    assert "Get-Process -Id" in text and ".Path" in text
    assert "[string]$HostKind" in text
    assert "Compress-Archive -LiteralPath @($zipItems)" in text
    assert "unbound or extraneous" not in text


def test_owner_first_install_future_witnesses_are_pinned_and_fail_closed():
    text = source()
    for needle in (
        "function Assert-OwnerInstallPinnedIdentity",
        "function Resolve-OwnerInstallCompletionWitnesses",
        "function Assert-SafeLocalWindowsPath",
        "function Get-SafePathState",
        "function Assert-DisplayAvailable",
        "$allowPendingOwnerInstall = ($OwnedWindowOnly -and $HostKind -ceq $HostKindOwnerLaptop -and $Kind -eq 'install')",
        "Read-OwnedWindowTargets -Path $WindowIdentityPath -AllowFutureApplication $allowPendingOwnerInstall",
        "Read-WitnessMap -Items $Witness -AllowPendingOwnerInstall $allowPendingOwnerInstall",
        "Assert-WitnessContract -Roles $roles -RecordingKind $Kind -ReleaseDigest $releaseDigest -AllowPendingOwnerInstall $allowPendingOwnerInstall",
        "Assert-OwnerInstallPinnedIdentity -Roles $roles -Targets $ownedTargets -ReleaseDigest $releaseDigest",
        "Resolve-OwnerInstallCompletionWitnesses -Roles $roles -Targets $ownedTargets",
        "only the pinned application_executable witness path may be preapproved before installation",
        "existing installer witness to match an approved existing window target path and sha256",
        "application_executable completion hash does not match the preapproved pinned sha256",
        "saved_work witness is missing or invalid at completion; refusing to commit pack",
        "installer witness changed before completion; refusing to commit pack",
        "approved window target hash differs at completion; refusing to commit pack",
        "Write-OwnedWindowStopRecord -Context $ownedContext -Reason",
        "Assert-DisplayAvailable",
        "no active display is available for recording",
        "cannot traverse or name a symlink, junction or reparse point",
        "alternate data stream",
        "wildcard characters",
        "reserved Windows device",
        "trailing-dot or trailing-space path segments",
        "Revalidate",
    ):
        assert needle in text, f"missing first-install safety marker: {needle}"
    assert "if ($AllowFutureApplication)" in text
    assert "'pending'" in text
    assert "AllowPendingOwnerInstall -and ($role -eq 'application_executable' -or $role -eq 'saved_work')" in text
    assert "owner_laptop install requires the application_executable witness path to be pinned in approved window targets" in text
    assert "foreach ($target in $Targets) {\n        if (-not $target['exists']" in text


def test_sanitized_failure_diagnostics_terminal_handling_and_owner_guidance():
    text = source()
    for needle in (
        "function Get-SanitizedCaptureFailureClass",
        "function Set-OwnedFailureDiagnostic",
        "function Get-OwnedClipSafeMediaInfo",
        "function Update-OwnedSegmentMediaInfo",
        "window_unavailable",
        "frame_dimensions",
        "pixel_format",
        "encoder_error",
        "output_write",
        "graceful_stop_timeout",
        "app-window ffmpeg failed repeatedly (stage=capture, class={0}, exit={1})",
        "app-window ffmpeg exited before recording began (stage=start, class={0}, exit={1})",
        "could not assemble app-only clips (stage=assembly, class={0}, exit={1})",
        "finishOnTargetLost",
        "awaitingFinal",
        "capture_restarted",
        "recording_incomplete",
        "incomplete = $true",
        "failure_stage",
        "failure_class",
        "finalize = 'graceful'",
        "finalize = 'forced_kill'",
        "$clip['width']",
        "$clip['height']",
        "$document['failure']",
        "capture stopped after ffmpeg exit (stage=capture, class={0}, exit={1})",
    ):
        assert needle in text, f"missing diagnostics/terminal marker: {needle}"
    assert "segment['errorText']" not in text, "raw stderr must not be stored in owned segments"
    assert "errorText = $early" not in text
    for forbidden in (
        "app-window ffmpeg exited before recording began: $early",
        "could not assemble app-only clips: $text",
        "ffmpeg exited unexpectedly: ",
    ):
        assert forbidden not in text, f"raw ffmpeg detail leaked into owned failure: {forbidden}"
    start = text.index("function Write-OwnedWindowStopRecord")
    end = text.index("function Complete-OwnedWindowClips")
    stop_body = text[start:end]
    assert "stderr" not in stop_body.lower()
    assert "detail" not in stop_body.lower()
    assert "schema_version = 'owned-window-stop/v1'" in stop_body
    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    for guide in (
        "Owner filming setup:",
        "avoid resizing or closing the wizard until its final",
        "sanitized failure `stage`, `class` and",
        "not been verified with a live Windows",
        "48 bytes",
    ):
        assert guide in readme, f"missing owner setup guidance: {guide}"


def test_no_audio_or_input_automation():
    text = source()
    assert "'-an'" in text
    assert "-audio" not in text
    for forbidden in ("SendKeys", "keybd_event", "mouse_event", "SendInput", "SetForegroundWindow", "AllowSetForegroundWindow"):
        assert forbidden not in text, f"input/automation pattern present: {forbidden}"


def test_strict_target_fixture_checks():
    validate_owned_window_targets(FIXTURE.read_bytes())
    valid = FIXTURE.read_text(encoding="utf-8")
    bad_cases = {
        "duplicate key": valid.replace('"schema_version":', '"schema_version":"owned-window-targets/v1","schema_version":', 1),
        "case ambiguous": valid.replace('"schema_version":', '"Schema_Version":"x","schema_version":', 1),
        "unknown field": valid.replace('"schema_version":', '"extra":true,"schema_version":', 1),
        "wrong schema": valid.replace(SCHEMA, "owned-window-targets/v2"),
        "trailing": valid + " {}",
        "bad hash": valid.replace("1111111111111111111111111111111111111111111111111111111111111111", "xyz", 1),
        "relative path": valid.replace("C:\\\\Transfer\\\\hello-desktop-setup.exe", ".\\\\setup.exe"),
        "unc path": valid.replace("C:\\\\Transfer\\\\hello-desktop-setup.exe", "\\\\\\\\server\\\\share\\\\setup.exe"),
        "traversal": valid.replace("C:\\\\Transfer\\\\hello-desktop-setup.exe", "C:\\\\Transfer\\\\..\\\\setup.exe"),
        "not exe": valid.replace("hello-desktop-setup.exe", "hello-desktop-setup.msi"),
        "duplicate path": valid.replace(
            "C:\\\\Users\\\\owner\\\\AppData\\\\Local\\\\Programs\\\\Hello\\\\Hello.exe",
            "C:\\\\Transfer\\\\HELLO-DESKTOP-SETUP.EXE",
        ),
        "empty targets": '{"schema_version":"owned-window-targets/v1","targets":[]}',
        "bom": "\ufeff" + valid,
        "wildcard star": valid.replace("hello-desktop-setup.exe", "hello-*.exe"),
        "wildcard question": valid.replace("hello-desktop-setup.exe", "hello-?.exe"),
        "ads stream": valid.replace("hello-desktop-setup.exe", "hello-desktop-setup.exe:evil"),
        "trailing dot": valid.replace("hello-desktop-setup.exe", "hello-desktop-setup.exe."),
        "reserved device": valid.replace("hello-desktop-setup.exe", "CON.exe"),
        "forward slash": valid.replace("C:\\\\Transfer\\\\hello-desktop-setup.exe", "C:/Transfer/hello-desktop-setup.exe"),
    }
    for name, raw in bad_cases.items():
        try:
            validate_owned_window_targets(raw.encode("utf-8"))
        except StrictJSONError:
            continue
        raise AssertionError(f"invalid fixture accepted: {name}")
    validate_safe_windows_path("C:\\Users\\owner\\AppData\\Local\\Programs\\Hello\\Hello.exe")


def test_powershell_syntax_when_available():
    exe = shutil.which("pwsh") or shutil.which("powershell")
    if not exe:
        print("skip: PowerShell is not installed in this Linux workspace")
        return
    command = (
        "$e=$null;$t=$null;"
        f"[void][System.Management.Automation.Language.Parser]::ParseFile('{SCRIPT}',[ref]$t,[ref]$e);"
        "if($e.Count -gt 0){$e | ForEach-Object { Write-Error $_.Message }; exit 1}"
    )
    result = subprocess.run([exe, "-NoProfile", "-Command", command], capture_output=True, text=True)
    assert result.returncode == 0, result.stdout + result.stderr


def main():
    tests = [value for name, value in sorted(globals().items()) if name.startswith("test_")]
    for test in tests:
        test()
        print(f"PASS {test.__name__}")
    print(f"{len(tests)} checks passed")


if __name__ == "__main__":
    main()
