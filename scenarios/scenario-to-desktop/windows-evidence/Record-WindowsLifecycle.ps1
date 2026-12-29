#requires -Version 5.1
<#
.SYNOPSIS
Records one private Windows 11 x64 desktop lifecycle phase to a portable evidence pack.

.DESCRIPTION
Run this script interactively as an ordinary, non-elevated account on a disposable
Windows 11 x64 guest with a synthetic profile. The operator performs every click and
download manually; the script only records the primary display with ffmpeg/gdigrab.
It never sends input, controls another machine, captures audio, requests elevation,
or writes host names, user names or file paths into the manifest.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [ValidateSet('install', 'expansion', 'update', 'restore', 'removal')]
    [string]$Kind,

    [Parameter(Mandatory = $true)]
    [string]$Scenario,

    [Parameter(Mandatory = $true)]
    [string]$ReleaseId,

    [Parameter(Mandatory = $true)]
    [string]$ReleaseVersion,

    [Parameter(Mandatory = $true)]
    [string]$SyntheticProfile,

    [Parameter(Mandatory = $true)]
    [string]$OutputDirectory,

    [string]$RunId = '',
    [string]$ReleaseArtifact = '',
    [string[]]$Witness = @(),
    [string]$FfmpegPath = '',
    [string]$FfprobePath = '',
    [int]$Fps = 15,
    [int]$MaxSeconds = 1800,

    [switch]$OptIn,
    [switch]$CheckOnly
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$ToolVersion = '1.0.0'
$SchemaVersion = 'windows-lifecycle/v1'
$MarkerTimeBasis = 'operator_marker_from_recorder_start'
$RequiredWitnesses = @{
    install   = @(
        @{ role = 'installer'; state = 'present' },
        @{ role = 'application_executable'; state = 'present' },
        @{ role = 'saved_work'; state = 'present' }
    )
    expansion = @(
        @{ role = 'application_executable'; state = 'present' },
        @{ role = 'saved_work'; state = 'present' }
    )
    update    = @(
        @{ role = 'update_artifact'; state = 'present' },
        @{ role = 'application_executable'; state = 'present' },
        @{ role = 'saved_work'; state = 'present' }
    )
    restore   = @(
        @{ role = 'restore_source'; state = 'present' },
        @{ role = 'saved_work'; state = 'present' }
    )
    removal   = @(
        @{ role = 'application_executable'; state = 'absent' },
        @{ role = 'unrelated_data'; state = 'present' }
    )
}
$Phases = @{
    install   = @(
        @{ id = 'download'; label = 'Downloading the installer' },
        @{ id = 'installer'; label = 'Running the Windows installer' },
        @{ id = 'startup'; label = 'Launching the installed application' },
        @{ id = 'first_saved_work'; label = 'Saving first work' }
    )
    expansion = @(
        @{ id = 'expansion_start'; label = 'Starting expansion' },
        @{ id = 'expansion_ready'; label = 'Expansion is ready' },
        @{ id = 'saved_work_available'; label = 'Saved work is available' }
    )
    update    = @(
        @{ id = 'update_start'; label = 'Starting update' },
        @{ id = 'update_applied'; label = 'Update applied' },
        @{ id = 'saved_work_preserved'; label = 'Saved work preserved' }
    )
    restore   = @(
        @{ id = 'restore_start'; label = 'Starting restore' },
        @{ id = 'restore_applied'; label = 'Restore applied' },
        @{ id = 'saved_work_preserved'; label = 'Saved work preserved' }
    )
    removal   = @(
        @{ id = 'removal_start'; label = 'Starting removal' },
        @{ id = 'app_removed'; label = 'Application removed' },
        @{ id = 'unrelated_data_checked'; label = 'Unrelated data checked' }
    )
}

function Stop-WithReason {
    param([string]$Message)
    throw "Refusing to record: $Message"
}

function Assert-Identifier {
    param([string]$Value, [string]$Name, [int]$MaxLength = 64, [int]$MinLength = 2)
    if ([string]::IsNullOrWhiteSpace($Value) -or $Value.Length -lt $MinLength -or $Value.Length -gt $MaxLength -or $Value -notmatch '^[a-z0-9][a-z0-9._-]*$') {
        Stop-WithReason "$Name must be a lowercase identifier of $MinLength-$MaxLength characters"
    }
}

function Assert-SafeText {
    param([string]$Value, [string]$Name, [int]$MaxLength = 120)
    $byteLength = 0
    if ($null -ne $Value) { $byteLength = [System.Text.Encoding]::UTF8.GetByteCount($Value) }
    if ([string]::IsNullOrWhiteSpace($Value) -or $byteLength -gt $MaxLength -or $Value -ne $Value.Trim()) {
        Stop-WithReason "$Name must be a trimmed non-empty label of at most $MaxLength UTF-8 bytes"
    }
    if ($Value -match '[/\\:]' -or $Value.Contains('..') -or $Value -match '[\x00-\x1F\x7F]') {
        Stop-WithReason "$Name cannot contain paths or control characters"
    }
    $lower = $Value.ToLowerInvariant()
    foreach ($marker in @('password', 'passwd', 'secret', 'bearer', 'api_key', 'apikey', 'access_token', 'refresh_token', 'private_key')) {
        if ($lower.Contains($marker)) {
            Stop-WithReason "$Name cannot contain secret-bearing text"
        }
    }
}

function Get-Sha256Digest {
    param([string]$Path)
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $stream = [System.IO.File]::OpenRead($Path)
    try {
        $bytes = $sha.ComputeHash($stream)
    }
    finally {
        $stream.Dispose()
        $sha.Dispose()
    }
    return 'sha256:' + ([System.BitConverter]::ToString($bytes).Replace('-', '').ToLowerInvariant())
}

function Resolve-Tool {
    param([string]$Explicit, [string]$Name)
    $candidates = New-Object System.Collections.ArrayList
    if (-not [string]::IsNullOrWhiteSpace($Explicit)) {
        [void]$candidates.Add($Explicit)
    }
    [void]$candidates.Add((Join-Path $PSScriptRoot ($Name + '.exe')))
    $command = Get-Command $Name -ErrorAction SilentlyContinue
    if ($null -ne $command) {
        [void]$candidates.Add($command.Source)
    }
    foreach ($candidate in $candidates) {
        if (-not [string]::IsNullOrWhiteSpace($candidate) -and (Test-Path -LiteralPath $candidate -PathType Leaf)) {
            return (Resolve-Path -LiteralPath $candidate).Path
        }
    }
    return ''
}

function Read-WitnessMap {
    param([string[]]$Items)
    $roles = @{}
    foreach ($item in @($Items)) {
        $index = $item.IndexOf('=')
        if ($index -lt 1) {
            Stop-WithReason "each -Witness must use role=path or role=absent"
        }
        $role = $item.Substring(0, $index).Trim().ToLowerInvariant()
        $value = $item.Substring($index + 1).Trim()
        if ($role -notmatch '^[a-z][a-z0-9_]{1,39}$') {
            Stop-WithReason "witness role '$role' is invalid"
        }
        if ($roles.ContainsKey($role)) {
            Stop-WithReason "witness role '$role' is duplicated"
        }
        if ($value -eq 'absent') {
            $roles[$role] = @{ role = $role; state = 'absent' }
            continue
        }
        if (-not (Test-Path -LiteralPath $value -PathType Leaf)) {
            Stop-WithReason "witness '$role' must be an existing file or 'absent'"
        }
        $itemInfo = Get-Item -LiteralPath $value
        if ($itemInfo.Length -le 0) {
            Stop-WithReason "witness '$role' is empty"
        }
        $roles[$role] = @{
            role = $role
            state = 'present'
            sha256 = (Get-Sha256Digest -Path $itemInfo.FullName)
            bytes = [int64]$itemInfo.Length
        }
    }
    return $roles
}

function Add-ReleaseArtifactWitness {
    param([hashtable]$Roles, [string]$Path, [string]$RecordingKind)
    $role = 'release_artifact'
    if ($RecordingKind -eq 'install') { $role = 'installer' }
    if ($RecordingKind -eq 'update') { $role = 'update_artifact' }
    if ([string]::IsNullOrWhiteSpace($Path)) {
        if ($Roles.ContainsKey($role) -and $Roles[$role].state -eq 'present') {
            return [string]$Roles[$role].sha256
        }
        return ''
    }
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        Stop-WithReason "release artifact must be an existing file"
    }
    $itemInfo = Get-Item -LiteralPath $Path
    if ($itemInfo.Length -le 0) {
        Stop-WithReason "release artifact is empty"
    }
    $digest = Get-Sha256Digest -Path $itemInfo.FullName
    if ($Roles.ContainsKey($role)) {
        $existing = $Roles[$role]
        if ($existing.state -ne 'present' -or $existing.sha256 -ne $digest -or [int64]$existing.bytes -ne [int64]$itemInfo.Length) {
            Stop-WithReason "release artifact does not match the '$role' witness"
        }
    }
    else {
        $Roles[$role] = @{ role = $role; state = 'present'; sha256 = $digest; bytes = [int64]$itemInfo.Length }
    }
    return $digest
}

function Assert-WitnessContract {
    param([hashtable]$Roles, [string]$RecordingKind, [string]$ReleaseDigest)
    foreach ($requirement in @($RequiredWitnesses[$RecordingKind])) {
        if (-not $Roles.ContainsKey($requirement.role)) {
            Stop-WithReason "kind '$RecordingKind' requires -Witness '$($requirement.role)=<file|absent>'"
        }
        if ($Roles[$requirement.role].state -ne $requirement.state) {
            Stop-WithReason "witness '$($requirement.role)' must be in state '$($requirement.state)'"
        }
    }
    if ($RecordingKind -eq 'install' -or $RecordingKind -eq 'update') {
        if ([string]::IsNullOrWhiteSpace($ReleaseDigest)) {
            Stop-WithReason "kind '$RecordingKind' requires -ReleaseArtifact or the matching artifact witness"
        }
        $role = 'installer'
        if ($RecordingKind -eq 'update') { $role = 'update_artifact' }
        if ($Roles[$role].sha256 -ne $ReleaseDigest) {
            Stop-WithReason "release digest must match the '$role' witness"
        }
    }
    if ($RecordingKind -eq 'restore') {
        $source = $Roles['restore_source']
        $saved = $Roles['saved_work']
        if ($source.sha256 -ne $saved.sha256 -or [int64]$source.bytes -ne [int64]$saved.bytes) {
            Stop-WithReason "restore_source and saved_work witnesses must match after restore"
        }
    }
}

function ConvertTo-ArgString {
    param([string]$Argument)
    if ($Argument -notmatch '[\s"]') {
        return $Argument
    }
    $escaped = [regex]::Replace($Argument, '(\\*)"', '$1$1\"')
    $escaped = [regex]::Replace($escaped, '(\\+)$', '$1$1')
    return '"' + $escaped + '"'
}

function Wait-ForEnter {
    param([string]$Prompt, [Diagnostics.Stopwatch]$Clock, [int]$LimitSeconds)
    Write-Host $Prompt -ForegroundColor Cyan
    while ($true) {
        if ($Clock.Elapsed.TotalSeconds -gt $LimitSeconds) {
            throw "Maximum recording time of $LimitSeconds seconds exceeded"
        }
        if ([Console]::KeyAvailable) {
            $key = [Console]::ReadKey($true)
            if ($key.Key -eq [ConsoleKey]::Enter) {
                return
            }
            if ($key.Key -eq [ConsoleKey]::Escape -or ($key.Key -eq [ConsoleKey]::C -and (($key.Modifiers -band [ConsoleModifiers]::Control) -ne 0))) {
                throw 'Recording cancelled by operator'
            }
        }
        Start-Sleep -Milliseconds 100
    }
}

function Test-UsefulFrames {
    param([string]$Ffmpeg, [string]$VideoPath)
    $stats = & $Ffmpeg -v error -i $VideoPath -vf "select='not(mod(n,30))',signalstats,metadata=print:file=-" -frames:v 20 -f null - 2>&1
    $maxAverage = 0.0
    $maxPeak = 0.0
    $minLuma = 255.0
    foreach ($line in @($stats)) {
        $text = [string]$line
        if ($text.StartsWith('lavfi.signalstats.YAVG=')) {
            $value = 0.0
            if ([double]::TryParse($text.Substring(23), [Globalization.NumberStyles]::Float, [Globalization.CultureInfo]::InvariantCulture, [ref]$value) -and $value -gt $maxAverage) { $maxAverage = $value }
        }
        elseif ($text.StartsWith('lavfi.signalstats.YMAX=')) {
            $value = 0.0
            if ([double]::TryParse($text.Substring(23), [Globalization.NumberStyles]::Float, [Globalization.CultureInfo]::InvariantCulture, [ref]$value) -and $value -gt $maxPeak) { $maxPeak = $value }
        }
        elseif ($text.StartsWith('lavfi.signalstats.YMIN=')) {
            $value = 0.0
            if ([double]::TryParse($text.Substring(23), [Globalization.NumberStyles]::Float, [Globalization.CultureInfo]::InvariantCulture, [ref]$value) -and $value -lt $minLuma) { $minLuma = $value }
        }
    }
    return ($maxAverage -ge 52.0) -or (($maxPeak -ge 96.0) -and (($maxPeak - $minLuma) -ge 24.0))
}

# ===== Validate inputs and Windows guest prerequisites =====
Assert-Identifier -Value $Scenario -Name 'Scenario' -MaxLength 64
Assert-Identifier -Value $SyntheticProfile -Name 'SyntheticProfile' -MaxLength 64
Assert-SafeText -Value $ReleaseId -Name 'ReleaseId' -MaxLength 120
Assert-SafeText -Value $ReleaseVersion -Name 'ReleaseVersion' -MaxLength 80
if ($Fps -lt 5 -or $Fps -gt 30) { Stop-WithReason 'Fps must be between 5 and 30' }
if ($MaxSeconds -lt 10 -or $MaxSeconds -gt 7200) { Stop-WithReason 'MaxSeconds must be between 10 and 7200' }

if ($env:OS -ne 'Windows_NT') { Stop-WithReason 'this recorder runs only on Windows 11 x64' }
if (-not [Environment]::Is64BitOperatingSystem -or $env:PROCESSOR_ARCHITECTURE -ne 'AMD64') {
    Stop-WithReason 'a 64-bit x64 Windows guest and 64-bit PowerShell are required'
}
if (-not [Environment]::UserInteractive -or (Get-Process -Id $PID).SessionId -eq 0) {
    Stop-WithReason 'an interactive user desktop session is required'
}
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal($identity)
if ($principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Stop-WithReason 'run as an ordinary standard user; do not elevate the recorder'
}
$os = Get-CimInstance Win32_OperatingSystem
if ($os.Caption -notmatch 'Windows 11') {
    Stop-WithReason 'the guest must run Windows 11'
}
$edition = ($os.Caption -replace '^Microsoft Windows 11\s*', '').Trim()
if ([string]::IsNullOrWhiteSpace($edition)) { $edition = 'Windows 11' }
Assert-SafeText -Value $edition -Name 'Windows edition' -MaxLength 80
$displayVersion = ''
try {
    $currentVersion = Get-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion' -Name DisplayVersion -ErrorAction Stop
    $displayVersion = [string]$currentVersion.DisplayVersion
}
catch {
    $displayVersion = ''
}
if (-not [string]::IsNullOrWhiteSpace($displayVersion)) {
    Assert-SafeText -Value $displayVersion -Name 'Windows display version' -MaxLength 40
}
$osInfo = [ordered]@{
    family = 'windows'
    version = '11'
    build = [string]$os.BuildNumber
    architecture = 'x64'
    edition = $edition
}
if (-not [string]::IsNullOrWhiteSpace($displayVersion)) {
    $osInfo['display_version'] = $displayVersion
}

$ffmpeg = Resolve-Tool -Explicit $FfmpegPath -Name 'ffmpeg'
$ffprobe = Resolve-Tool -Explicit $FfprobePath -Name 'ffprobe'
if ([string]::IsNullOrWhiteSpace($ffmpeg) -or [string]::IsNullOrWhiteSpace($ffprobe)) {
    Stop-WithReason 'ffmpeg.exe and ffprobe.exe are required beside this script, on PATH, or passed with -FfmpegPath/-FfprobePath; auto-download is disabled'
}
$ffmpegVersion = [string]((& $ffmpeg -version 2>&1 | Select-Object -First 1))
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($ffmpegVersion)) { Stop-WithReason 'ffmpeg -version failed' }
$ffmpegVersion = $ffmpegVersion.Trim()
if ($ffmpegVersion.Length -gt 180) { $ffmpegVersion = $ffmpegVersion.Substring(0, 180).Trim() }
Assert-SafeText -Value $ffmpegVersion -Name 'ffmpeg version' -MaxLength 200
$ffprobeVersion = [string]((& $ffprobe -version 2>&1 | Select-Object -First 1))
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($ffprobeVersion)) { Stop-WithReason 'ffprobe -version failed' }
$ffprobeVersion = $ffprobeVersion.Trim()
if ($ffprobeVersion.Length -gt 180) { $ffprobeVersion = $ffprobeVersion.Substring(0, 180).Trim() }
Assert-SafeText -Value $ffprobeVersion -Name 'ffprobe version' -MaxLength 200
if (-not ((& $ffmpeg -hide_banner -devices 2>&1 | Out-String) -match 'gdigrab')) {
    Stop-WithReason 'ffmpeg must include the Windows gdigrab input device'
}
if (-not ((& $ffmpeg -hide_banner -encoders 2>&1 | Out-String) -match 'libx264')) {
    Stop-WithReason 'ffmpeg must include the libx264 encoder'
}

$roles = Read-WitnessMap -Items $Witness
$releaseDigest = Add-ReleaseArtifactWitness -Roles $roles -Path $ReleaseArtifact -RecordingKind $Kind
Assert-WitnessContract -Roles $roles -RecordingKind $Kind -ReleaseDigest $releaseDigest

# ===== Resolve pack identity without overwriting an existing run =====
$outputPath = [System.IO.Path]::GetFullPath($OutputDirectory)
$manifestPath = Join-Path $outputPath 'evidence.json'
$existingManifest = $null
if (Test-Path -LiteralPath $manifestPath -PathType Leaf) {
    $existingManifest = Get-Content -Raw -LiteralPath $manifestPath | ConvertFrom-Json
    if ($existingManifest.schema_version -ne $SchemaVersion) {
        Stop-WithReason 'existing evidence.json has an unsupported schema'
    }
    if ($existingManifest.scenario -ne $Scenario -or $existingManifest.synthetic_profile -ne $SyntheticProfile -or $existingManifest.target -ne 'windows-x64') {
        Stop-WithReason 'existing evidence.json belongs to another scenario, profile or target'
    }
    foreach ($oldRecording in @($existingManifest.recordings)) {
        if ($oldRecording.kind -eq $Kind) {
            Stop-WithReason "evidence.json already contains a '$Kind' recording; use a new output directory for another run"
        }
    }
    if ([string]::IsNullOrWhiteSpace($RunId)) { $RunId = [string]$existingManifest.run_id }
}
if ([string]::IsNullOrWhiteSpace($RunId)) {
    $slug = $Scenario
    if ($slug.Length -gt 28) { $slug = $slug.Substring(0, 28) }
    $RunId = 'win-' + $slug + '-' + (Get-Date).ToUniversalTime().ToString('yyyyMMdd-HHmmss')
}
Assert-Identifier -Value $RunId -Name 'RunId' -MaxLength 64 -MinLength 3
if ($null -ne $existingManifest -and [string]$existingManifest.run_id -ne $RunId) {
    Stop-WithReason 'RunId does not match the existing evidence.json run'
}

if ($CheckOnly) {
    $preview = [ordered]@{
        check_only = $true
        run_id = $RunId
        scenario = $Scenario
        synthetic_profile = $SyntheticProfile
        kind = $Kind
        release = [ordered]@{ id = $ReleaseId; version = $ReleaseVersion; artifact_sha256 = $releaseDigest }
        os = $osInfo
        target = 'windows-x64'
        phases = @($Phases[$Kind] | ForEach-Object { $_.id })
        witnesses = @($roles.Keys | Sort-Object | ForEach-Object { [ordered]@{ role = $roles[$_].role; state = $roles[$_].state } })
        ffmpeg = $ffmpegVersion
        ffprobe = $ffprobeVersion
        output_directory_would_be_created = (-not (Test-Path -LiteralPath $outputPath -PathType Container))
        recordings_before = 0
    }
    if ($null -ne $existingManifest) { $preview.recordings_before = @($existingManifest.recordings).Count }
    $preview | ConvertTo-Json -Depth 8
    return
}

if (-not $OptIn) {
    Stop-WithReason 'explicit -OptIn and the interactive RECORD confirmation are required; nothing was captured'
}

# ===== Explicit disclosure and interactive confirmation =====
Write-Host ''
Write-Host 'Vrooli private Windows lifecycle evidence recorder' -ForegroundColor Yellow
Write-Host "This will record the ENTIRE primary display and mouse pointer as an MP4 video (no audio)."
Write-Host "Scenario: $Scenario | Release: $ReleaseId $ReleaseVersion | Kind: $Kind"
Write-Host "Guest profile label: $SyntheticProfile | Target: Windows 11 x64"
Write-Host 'Use only a disposable Windows 11 x64 guest with a synthetic profile.'
Write-Host 'Close notifications, password managers, email and any real account before recording.'
Write-Host 'Do not show secrets or credentials. Do not run an elevated installer or accept UAC.'
Write-Host 'The script never controls the mouse/keyboard or another computer. You perform every step.'
Write-Host 'The recording starts after confirmation and continues until you finish the phase prompts.'
Write-Host ''
$confirmation = Read-Host 'Type RECORD (exact uppercase) to start recording'
if ($confirmation -cne 'RECORD') {
    throw 'Recording cancelled; no files were captured.'
}

if (-not (Test-Path -LiteralPath $outputPath -PathType Container)) {
    New-Item -ItemType Directory -Path $outputPath -Force | Out-Null
}
$recordingsPath = Join-Path $outputPath 'recordings'
if (-not (Test-Path -LiteralPath $recordingsPath -PathType Container)) {
    New-Item -ItemType Directory -Path $recordingsPath -Force | Out-Null
}
$timestamp = (Get-Date).ToUniversalTime().ToString('yyyyMMdd-HHmmssfff')
$recordingId = 'rec-' + $Kind + '-' + $timestamp
$videoName = $Kind + '-' + $timestamp + '.mp4'
$videoPath = Join-Path $recordingsPath $videoName
$videoRelative = 'recordings/' + $videoName

$phaseMarkers = New-Object System.Collections.ArrayList
$markerMap = @{}
foreach ($phase in @($Phases[$Kind])) {
    $markerMap[$phase.id] = @{ id = $phase.id; label = $phase.label; started_ms = [int64]0 }
}

$recordingError = $null
$manifestCommitted = $false
$processor = $null
$stdoutTask = $null
$stderrTask = $null
$stopwatch = [Diagnostics.Stopwatch]::StartNew()
$treatControlC = $false
$firstPhase = @($Phases[$Kind])[0]

try {
    [Console]::TreatControlCAsInput = $true
    $treatControlC = $true
    Write-Host "Recording starts now. $($firstPhase.label)." -ForegroundColor Green
    Write-Host 'Switch to your ordinary browser or desktop and perform the step. Press Escape to cancel.'
    $ffArgs = @(
        '-hide_banner', '-loglevel', 'warning', '-y',
        '-f', 'gdigrab', '-framerate', [string]$Fps, '-draw_mouse', '1', '-i', 'desktop',
        '-an', '-vf', 'scale=trunc(iw/2)*2:trunc(ih/2)*2',
        '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-movflags', '+faststart',
        $videoPath
    )
    $argumentString = ($ffArgs | ForEach-Object { ConvertTo-ArgString -Argument ([string]$_) }) -join ' '
    $startInfo = New-Object System.Diagnostics.ProcessStartInfo
    $startInfo.FileName = $ffmpeg
    $startInfo.Arguments = $argumentString
    $startInfo.UseShellExecute = $false
    $startInfo.CreateNoWindow = $true
    $startInfo.RedirectStandardInput = $true
    $startInfo.RedirectStandardOutput = $true
    $startInfo.RedirectStandardError = $true
    $processor = New-Object System.Diagnostics.Process
    $processor.StartInfo = $startInfo
    if (-not $processor.Start()) {
        throw 'ffmpeg could not start the screen recording process'
    }
    $stdoutTask = $processor.StandardOutput.ReadToEndAsync()
    $stderrTask = $processor.StandardError.ReadToEndAsync()
    Start-Sleep -Milliseconds 1500
    if ($processor.HasExited) {
        $processor.WaitForExit()
        $earlyError = ''
        if ($null -ne $stderrTask) { $earlyError = [string]$stderrTask.Result }
        if ($earlyError.Length -gt 500) { $earlyError = $earlyError.Substring(0, 500) }
        throw "ffmpeg exited before recording began: $earlyError"
    }

    [void]$phaseMarkers.Add([ordered]@{ id = $firstPhase.id; label = $firstPhase.label; started_ms = [int64]0 })
    $phaseCount = @($Phases[$Kind]).Count
    for ($index = 0; $index -lt $phaseCount; $index++) {
        $phase = @($Phases[$Kind][$index])[0]
        if ($index -gt 0) {
            Write-Host ''
            Write-Host ("Current phase: {0} - {1}" -f $phase.id, $phase.label) -ForegroundColor Green
        }
        if ($index -lt ($phaseCount - 1)) {
            $nextPhase = @($Phases[$Kind][$index + 1])[0]
            Wait-ForEnter -Prompt "Press Enter when you begin the next phase '$($nextPhase.id)' ($($nextPhase.label))." -Clock $stopwatch -LimitSeconds $MaxSeconds
            if ($processor.HasExited) { throw 'ffmpeg stopped unexpectedly during the recording' }
            $offset = [int64]$stopwatch.ElapsedMilliseconds
            [void]$phaseMarkers.Add([ordered]@{ id = $nextPhase.id; label = $nextPhase.label; started_ms = $offset })
        }
        else {
            Wait-ForEnter -Prompt 'Press Enter to finish the recording and run media verification.' -Clock $stopwatch -LimitSeconds $MaxSeconds
        }
    }
}
catch {
    $recordingError = $_
}
finally {
    $stopwatch.Stop()
    if ($treatControlC) {
        try { [Console]::TreatControlCAsInput = $false } catch { }
    }
    if ($null -ne $processor -and -not $processor.HasExited) {
        try {
            $processor.StandardInput.WriteLine('q')
            $processor.StandardInput.Close()
        }
        catch {
            # Best effort graceful stop; kill fallback below.
        }
        if (-not $processor.WaitForExit(15000)) {
            try { $processor.Kill() } catch { }
            $processor.WaitForExit()
        }
    }
}

if ($null -ne $recordingError) {
    if (Test-Path -LiteralPath $videoPath -PathType Leaf) {
        Remove-Item -LiteralPath $videoPath -Force -ErrorAction SilentlyContinue
    }
    throw $recordingError
}
if ($null -eq $processor) {
    Stop-WithReason 'recording process did not start'
}
if ($processor.ExitCode -ne 0 -and -not (Test-Path -LiteralPath $videoPath -PathType Leaf)) {
    $ffError = ''
    if ($null -ne $stderrTask) { $ffError = [string]$stderrTask.Result }
    if ($ffError.Length -gt 500) { $ffError = $ffError.Substring(0, 500) }
    Stop-WithReason "ffmpeg failed to finalize the recording: $ffError"
}
if (-not (Test-Path -LiteralPath $videoPath -PathType Leaf)) {
    Stop-WithReason 'ffmpeg did not write a recording file'
}

try {
    $probeJson = (& $ffprobe -v error -select_streams v:0 -show_entries stream=codec_name,width,height,avg_frame_rate -show_entries format=format_name,duration -of json $videoPath) -join "`n"
    if ($LASTEXITCODE -ne 0) { throw 'ffprobe could not decode the recording' }
    $probe = $probeJson | ConvertFrom-Json
    $streams = @($probe.streams)
    if ($streams.Count -lt 1) { throw 'recording has no video stream' }
    $videoStream = $streams[0]
    $formatName = [string]$probe.format.format_name
    if ($formatName -notmatch 'mp4') { throw 'recording container is not MP4' }
    $durationSeconds = [double]::Parse([string]$probe.format.duration, [Globalization.NumberStyles]::Float, [Globalization.CultureInfo]::InvariantCulture)
    if ($durationSeconds -le 0) { throw 'recording duration is missing' }
    $durationMs = [int64][Math]::Round($durationSeconds * 1000)
    if ($durationMs -lt 1000) { throw 'recording is too short to review' }
    $videoWidth = [int]$videoStream.width
    $videoHeight = [int]$videoStream.height
    $codec = [string]$videoStream.codec_name
    if ([string]::IsNullOrWhiteSpace($codec) -or $videoWidth -lt 640 -or $videoHeight -lt 360) {
        throw 'recording video metadata is incomplete'
    }
    if (-not (Test-UsefulFrames -Ffmpeg $ffmpeg -VideoPath $videoPath)) {
        throw 'recording has no useful application frames; keep the real application visible and do not record a blank desktop'
    }
    $videoInfo = Get-Item -LiteralPath $videoPath
    $videoDigest = Get-Sha256Digest -Path $videoInfo.FullName

    $phaseArray = New-Object System.Collections.ArrayList
    foreach ($marker in @($phaseMarkers)) {
        [void]$phaseArray.Add([ordered]@{ id = $marker.id; label = $marker.label; started_ms = [int64]$marker.started_ms })
    }
    $artifactArray = New-Object System.Collections.ArrayList
    foreach ($role in @($roles.Keys | Sort-Object)) {
        $item = $roles[$role]
        if ($item.state -eq 'present') {
            [void]$artifactArray.Add([ordered]@{ role = $item.role; state = 'present'; sha256 = $item.sha256; bytes = [int64]$item.bytes })
        }
        else {
            [void]$artifactArray.Add([ordered]@{ role = $item.role; state = 'absent' })
        }
    }
    $releaseObject = [ordered]@{ id = $ReleaseId; version = $ReleaseVersion }
    if (-not [string]::IsNullOrWhiteSpace($releaseDigest)) {
        $releaseObject['artifact_sha256'] = $releaseDigest
    }
    $recording = [ordered]@{
        id = $recordingId
        kind = $Kind
        path = $videoRelative
        sha256 = $videoDigest
        bytes = [int64]$videoInfo.Length
        duration_ms = $durationMs
        width = $videoWidth
        height = $videoHeight
        fps = $Fps
        continuous = $true
        marker_time_basis = $MarkerTimeBasis
        release = $releaseObject
        phases = @($phaseArray)
        artifacts = @($artifactArray)
    }

    $recordings = @()
    if ($null -ne $existingManifest) {
        $recordings = @($existingManifest.recordings)
    }
    $recordings = @($recordings) + @($recording)
    $pack = [ordered]@{
        schema_version = $SchemaVersion
        run_id = $RunId
        scenario = $Scenario
        synthetic_profile = $SyntheticProfile
        consent = [ordered]@{
            opt_in = $true
            synthetic_profile_acknowledged = $true
            no_secrets_attested = $true
            interactive_session_attested = $true
            no_elevation_attested = $true
        }
        os = $osInfo
        target = 'windows-x64'
        producer = [ordered]@{
            tool = 'vrooli-windows-lifecycle-recorder'
            version = $ToolVersion
            ffmpeg_version = $ffmpegVersion
            ffprobe_version = $ffprobeVersion
        }
        recordings = @($recordings)
    }
    $json = $pack | ConvertTo-Json -Depth 12
    $tempManifest = Join-Path $outputPath ('evidence.json.tmp-' + [Guid]::NewGuid().ToString('N'))
    [System.IO.File]::WriteAllText($tempManifest, $json + [Environment]::NewLine, (New-Object System.Text.UTF8Encoding($false)))
    Move-Item -LiteralPath $tempManifest -Destination $manifestPath -Force
    $manifestCommitted = $true
}
catch {
    if (Test-Path -LiteralPath $videoPath -PathType Leaf) {
        Remove-Item -LiteralPath $videoPath -Force -ErrorAction SilentlyContinue
    }
    throw "Recording was not added to the evidence pack: $($_.Exception.Message)"
}

$zipPath = Join-Path $outputPath ('vrooli-windows-evidence-' + $RunId + '.zip')
$zipWarning = ''
try {
    if (Test-Path -LiteralPath $zipPath -PathType Leaf) {
        Remove-Item -LiteralPath $zipPath -Force
    }
    Compress-Archive -LiteralPath $manifestPath, $recordingsPath -DestinationPath $zipPath -CompressionLevel Optimal -Force
}
catch {
    $zipWarning = $_.Exception.Message
}

Write-Host ''
Write-Host 'Recording verified and added to the evidence pack.' -ForegroundColor Green
Write-Host "Pack directory: $outputPath"
Write-Host "Manifest: $manifestPath"
Write-Host "Recording: $videoPath"
Write-Host "Video sha256: $videoDigest"
Write-Host "Recording id: $recordingId (kind=$Kind)"
if ($zipWarning -ne '') {
    Write-Host "Portable zip could not be created: $zipWarning" -ForegroundColor Yellow
    Write-Host 'The pack directory is still complete; transfer it as a folder or zip it manually with evidence.json at the root.'
}
else {
    Write-Host "Portable zip: $zipPath"
}
Write-Host 'Transfer the zip to the controller and import it with:'
Write-Host "  scenario-to-desktop evidence windows-import $Scenario --pack `"$zipPath`""
Write-Host 'Import verifies hashes/media and stores private captures only; it does not create validation or release proof.'

