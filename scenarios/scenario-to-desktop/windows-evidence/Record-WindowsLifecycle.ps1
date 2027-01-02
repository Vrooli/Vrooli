#requires -Version 5.1
<#
.SYNOPSIS
Records one private Windows 11 x64 desktop lifecycle phase to a portable evidence pack.

.DESCRIPTION
Run this script interactively as an ordinary, non-elevated account. The operator
performs every click and download manually. In the default guest mode the script
records the primary display with ffmpeg/gdigrab. With -OwnedWindowOnly it records
ONLY approved application windows whose exact executable paths and SHA-256 hashes
are listed in -WindowIdentityPath; it never records the desktop, a rectangle crop,
or an unrelated window, and desktop gdigrab never runs in that mode. Owned-window
capture prefers FFmpeg's Windows Graphics Capture source (gfxcapture) with the
exact verified HWND, display_border=1, capture_cursor=0 and max_framerate; an
explicit gdigrab-HWND backend remains available for compatibility. Black clips
and empty evidence are refused.

It never sends input, controls another machine, captures audio, requests elevation,
answers UAC/license prompts, records while locked, or writes host names, user names
or file paths into the manifest.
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
    [string]$PriorVersion = '',
    [string]$ReleaseArtifact = '',
    [string]$GuestSubject = '',
    [string]$GuestCaseDigest = '',
    [string[]]$Witness = @(),
    [string]$WitnessList = '',
    [string]$FfmpegPath = '',
    [string]$FfprobePath = '',
    [int]$Fps = 15,
    [int]$MaxSeconds = 1800,
    [string]$WindowIdentityPath = '',
    [string]$HostKind = '',
    [ValidateSet('auto', 'gfxcapture', 'gdigrab')]
    [string]$CaptureBackend = 'auto',
    [switch]$InstallerGdigrabHwnd,

    [switch]$OwnedWindowOnly,
    [switch]$OptIn,
    [switch]$CheckOnly
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$ToolVersion = '1.1.0'
$SchemaVersion = 'windows-lifecycle/v1'
$MarkerTimeBasis = 'operator_marker_from_recorder_start'
$OwnedWindowCaptureMode = 'owned_window_only'
$OwnedWindowBackendGfxcapture = 'gfxcapture'
$OwnedWindowBackendGdigrab = 'gdigrab'
$OwnedWindowMarkerTimeBasis = 'operator_marker_from_app_clip_timeline'
$HostKindDisposableLab = 'disposable_lab'
$HostKindOwnerLaptop = 'owner_laptop'
$OwnedWindowTargetsSchema = 'owned-window-targets/v1'
$OwnedWindowSwitchGraceSeconds = 30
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

function Assert-SafeLocalWindowsPath {
    param([string]$Value, [string]$Name)
    if ([string]::IsNullOrWhiteSpace($Value) -or $Value -ne $Value.Trim() -or $Value.Length -lt 4 -or $Value.Length -gt 1024) {
        Stop-WithReason "$Name must be a trimmed bounded local absolute Windows path"
    }
    if ($Value -match '[\x00-\x1F\x7F]' -or $Value -match '[*?<>|"]') {
        Stop-WithReason "$Name cannot contain control characters or wildcard characters"
    }
    if ($Value.Contains('/') -or $Value -notmatch '^[A-Za-z]:\\' -or $Value.StartsWith('\\')) {
        Stop-WithReason "$Name must be an absolute local drive path using backslashes, not UNC or relative syntax"
    }
    if (($Value.Length -gt 2 -and $Value.Substring(2).Contains(':')) -or $Value.EndsWith('\')) {
        Stop-WithReason "$Name cannot contain alternate data stream syntax, a drive-relative prefix, or a directory trailing separator"
    }
    $parts = $Value.Substring(3).Split([char]'\')
    if ($parts.Length -lt 1 -or $parts.Length -gt 64) {
        Stop-WithReason "$Name has an invalid path depth"
    }
    foreach ($part in $parts) {
        if ([string]::IsNullOrEmpty($part) -or $part -eq '.' -or $part -eq '..' -or $part.EndsWith('.') -or $part.EndsWith(' ')) {
            Stop-WithReason "$Name cannot contain empty, relative, trailing-dot or trailing-space path segments"
        }
        if ($part -match '^(?i:CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(\..*)?$') {
            Stop-WithReason "$Name cannot name a reserved Windows device"
        }
    }
    try { return [IO.Path]::GetFullPath($Value) }
    catch { Stop-WithReason "$Name is not a valid local absolute Windows path" }
}

function Get-SafePathState {
    param([string]$Path, [string]$Name)
    $safePath = Assert-SafeLocalWindowsPath -Value $Path -Name $Name
    $parts = $safePath.Substring(3).Split([char]'\')
    $current = $safePath.Substring(0, 3)
    $lastIndex = $parts.Length - 1
    for ($index = 0; $index -le $lastIndex; $index++) {
        if ($current.EndsWith('\')) { $current = $current + $parts[$index] }
        else { $current = $current + '\' + $parts[$index] }
        $info = Get-Item -LiteralPath $current -Force -ErrorAction SilentlyContinue
        if ($null -eq $info) {
            return @{ exists = $false; path = $safePath; isFile = $false; length = [int64]0 }
        }
        if ([int]($info.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) {
            Stop-WithReason "$Name cannot traverse or name a symlink, junction or reparse point"
        }
        if ($index -lt $lastIndex) {
            if (-not $info.PSIsContainer) {
                Stop-WithReason "$Name has a non-directory path ancestor"
            }
        }
        else {
            $isFile = -not $info.PSIsContainer
            $length = [int64]0
            if ($isFile) { $length = [int64]$info.Length }
            return @{ exists = $true; path = $info.FullName; isFile = $isFile; length = $length }
        }
    }
    return @{ exists = $false; path = $safePath; isFile = $false; length = [int64]0 }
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

function Skip-StrictJsonWhitespace {
    param([hashtable]$State)
    while ($State.Pos -lt $State.Len) {
        $ch = $State.Text[$State.Pos]
        if ($ch -eq ' ' -or $ch -eq "`t" -or $ch -eq "`r" -or $ch -eq "`n") { $State.Pos++ }
        else { break }
    }
}

function Read-StrictJsonString {
    param([hashtable]$State)
    if ($State.Pos -ge $State.Len -or $State.Text[$State.Pos] -ne '"') {
        throw "expected a JSON string at offset $($State.Pos)"
    }
    $State.Pos++
    $builder = New-Object System.Text.StringBuilder
    while ($State.Pos -lt $State.Len) {
        $ch = $State.Text[$State.Pos]
        $State.Pos++
        if ($ch -eq '"') { return $builder.ToString() }
        if ([int]$ch -lt 0x20) { throw "JSON string contains a control character at offset $($State.Pos)" }
        if ($ch -eq '\') {
            if ($State.Pos -ge $State.Len) { throw 'JSON string escape is truncated' }
            $esc = $State.Text[$State.Pos]
            $State.Pos++
            if ($esc -eq '"' -or $esc -eq '\' -or $esc -eq '/') { [void]$builder.Append($esc) }
            elseif ($esc -eq 'b') { [void]$builder.Append([char]8) }
            elseif ($esc -eq 'f') { [void]$builder.Append([char]12) }
            elseif ($esc -eq 'n') { [void]$builder.Append("`n") }
            elseif ($esc -eq 'r') { [void]$builder.Append("`r") }
            elseif ($esc -eq 't') { [void]$builder.Append("`t") }
            elseif ($esc -eq 'u') {
                if (($State.Pos + 4) -gt $State.Len) { throw 'JSON unicode escape is truncated' }
                $hex = $State.Text.Substring($State.Pos, 4)
                if ($hex -notmatch '^[0-9a-fA-F]{4}$') { throw 'JSON unicode escape is invalid' }
                [void]$builder.Append([char][Convert]::ToInt32($hex, 16))
                $State.Pos += 4
            }
            else { throw "JSON string escape '$esc' is invalid" }
        }
        else { [void]$builder.Append($ch) }
    }
    throw 'JSON string is unterminated'
}

function Read-StrictJsonNumber {
    param([hashtable]$State)
    $match = [regex]::Match($State.Text.Substring($State.Pos), '^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?')
    if (-not $match.Success) { throw "expected a JSON value at offset $($State.Pos)" }
    $State.Pos += $match.Length
    $number = 0.0
    if (-not [double]::TryParse($match.Value, [Globalization.NumberStyles]::Float, [Globalization.CultureInfo]::InvariantCulture, [ref]$number)) {
        throw 'JSON number is invalid'
    }
    if ([double]::IsInfinity($number) -or [double]::IsNaN($number)) { throw 'JSON number is out of range' }
    return $number
}

function Read-StrictJsonValue {
    param([hashtable]$State)
    Skip-StrictJsonWhitespace -State $State
    if ($State.Pos -ge $State.Len) { throw 'JSON value is missing' }
    $ch = $State.Text[$State.Pos]
    if ($ch -eq '{') {
        $State.Pos++
        $obj = @{}
        Skip-StrictJsonWhitespace -State $State
        if ($State.Pos -lt $State.Len -and $State.Text[$State.Pos] -eq '}') {
            $State.Pos++
            return $obj
        }
        while ($true) {
            Skip-StrictJsonWhitespace -State $State
            if ($State.Pos -ge $State.Len) { throw 'JSON object is unterminated' }
            $key = Read-StrictJsonString -State $State
            if ($obj.ContainsKey($key)) { throw "JSON object contains a duplicate or case-ambiguous key '$key'" }
            Skip-StrictJsonWhitespace -State $State
            if ($State.Pos -ge $State.Len -or $State.Text[$State.Pos] -ne ':') { throw "expected ':' after JSON object key" }
            $State.Pos++
            $value = Read-StrictJsonValue -State $State
            $obj[$key] = $value
            Skip-StrictJsonWhitespace -State $State
            if ($State.Pos -ge $State.Len) { throw 'JSON object is unterminated' }
            $next = $State.Text[$State.Pos]
            if ($next -eq ',') { $State.Pos++; continue }
            if ($next -eq '}') { $State.Pos++; break }
            throw "expected ',' or '}' in JSON object at offset $($State.Pos)"
        }
        return $obj
    }
    if ($ch -eq '[') {
        $State.Pos++
        $items = New-Object System.Collections.ArrayList
        Skip-StrictJsonWhitespace -State $State
        if ($State.Pos -lt $State.Len -and $State.Text[$State.Pos] -eq ']') {
            $State.Pos++
            return ,$items
        }
        while ($true) {
            $value = Read-StrictJsonValue -State $State
            [void]$items.Add($value)
            Skip-StrictJsonWhitespace -State $State
            if ($State.Pos -ge $State.Len) { throw 'JSON array is unterminated' }
            $next = $State.Text[$State.Pos]
            if ($next -eq ',') { $State.Pos++; continue }
            if ($next -eq ']') { $State.Pos++; break }
            throw "expected ',' or ']' in JSON array at offset $($State.Pos)"
        }
        return ,$items
    }
    if ($ch -eq '"') { return (Read-StrictJsonString -State $State) }
    $remaining = $State.Text.Substring($State.Pos)
    if ($remaining.StartsWith('true')) { $State.Pos += 4; return $true }
    if ($remaining.StartsWith('false')) { $State.Pos += 5; return $false }
    if ($remaining.StartsWith('null')) { $State.Pos += 4; return $null }
    return (Read-StrictJsonNumber -State $State)
}

function Read-StrictJsonDocument {
    param([string]$Text, [string]$Name)
    $state = @{ Text = $Text; Pos = 0; Len = $Text.Length }
    $value = Read-StrictJsonValue -State $state
    Skip-StrictJsonWhitespace -State $state
    if ($state.Pos -ne $state.Len) { throw "$Name contains trailing JSON content" }
    return $value
}

function Read-OwnedWindowTargets {
    param([string]$Path, [bool]$AllowFutureApplication = $false)
    if ([string]::IsNullOrWhiteSpace($Path)) {
        Stop-WithReason '-OwnedWindowOnly requires -WindowIdentityPath'
    }
    $identityState = Get-SafePathState -Path $Path -Name 'owned window identity file'
    if (-not $identityState['exists'] -or -not $identityState['isFile']) {
        Stop-WithReason 'owned window identity file must be an existing regular file'
    }
    $item = Get-Item -LiteralPath ([string]$identityState['path'])
    if ($item.Length -le 0 -or $item.Length -gt 65536) {
        Stop-WithReason 'owned window identity file must be between 1 and 65536 bytes'
    }
    $utf8 = New-Object System.Text.UTF8Encoding($false, $true)
    try { $text = $utf8.GetString([IO.File]::ReadAllBytes($item.FullName)) }
    catch { Stop-WithReason 'owned window identity file must be strict UTF-8 JSON' }
    if ($text.Length -gt 0 -and ([int]$text[0]) -eq 0xFEFF) {
        Stop-WithReason 'owned window identity file must not start with a byte-order mark'
    }
    try { $root = Read-StrictJsonDocument -Text $text -Name 'owned window identity file' }
    catch { Stop-WithReason "owned window identity JSON is invalid: $($_.Exception.Message)" }
    if (-not ($root -is [hashtable])) { Stop-WithReason 'owned window identity JSON root must be an object' }
    if ($root.Count -ne 2) {
        Stop-WithReason 'owned window identity JSON must contain exactly schema_version and targets'
    }
    $rootKeys = @($root.Keys)
    if (-not ($rootKeys -ccontains 'schema_version') -or -not ($rootKeys -ccontains 'targets')) {
        Stop-WithReason 'owned window identity JSON must contain exact keys schema_version and targets'
    }
    if (-not ($root['schema_version'] -is [string]) -or $root['schema_version'] -cne $OwnedWindowTargetsSchema) {
        Stop-WithReason "owned window identity JSON schema_version must be '$OwnedWindowTargetsSchema'"
    }
    $targetItems = $root['targets']
    if (-not ($targetItems -is [System.Collections.ArrayList])) {
        Stop-WithReason 'owned window identity JSON targets must be an array'
    }
    if ($targetItems.Count -lt 1 -or $targetItems.Count -gt 16) {
        Stop-WithReason 'owned window identity JSON must list between 1 and 16 approved executable targets'
    }
    $seenPaths = @{}
    $targets = New-Object System.Collections.ArrayList
    foreach ($entry in $targetItems) {
        $index = $targets.Count + 1
        if (-not ($entry -is [hashtable]) -or $entry.Count -ne 2) {
            Stop-WithReason "owned window target $index must contain exactly path and sha256"
        }
        $entryKeys = @($entry.Keys)
        if (-not ($entryKeys -ccontains 'path') -or -not ($entryKeys -ccontains 'sha256')) {
            Stop-WithReason "owned window target $index must contain exact keys path and sha256"
        }
        $targetPath = $entry['path']
        $targetSha = $entry['sha256']
        if (-not ($targetPath -is [string]) -or -not ($targetSha -is [string])) {
            Stop-WithReason "owned window target $index path and sha256 must be strings"
        }
        $safeTargetPath = Assert-SafeLocalWindowsPath -Value $targetPath -Name "owned window target $index path"
        if ($safeTargetPath -notmatch '\.exe$') {
            Stop-WithReason "owned window target $index must name an .exe executable"
        }
        if ($targetSha -cnotmatch '^sha256:[a-f0-9]{64}$') {
            Stop-WithReason "owned window target $index sha256 must be sha256:<64 lowercase hex>"
        }
        $key = $safeTargetPath.ToLowerInvariant()
        if ($seenPaths.ContainsKey($key)) {
            Stop-WithReason "owned window target $index duplicates an approved executable path"
        }
        $seenPaths[$key] = $true
        $targetState = Get-SafePathState -Path $safeTargetPath -Name "owned window target $index"
        if ($targetState['exists']) {
            if (-not $targetState['isFile'] -or [int64]$targetState['length'] -le 0) {
                Stop-WithReason "owned window target $index does not name a non-empty regular executable file"
            }
            $fullPath = [string]$targetState['path']
            $actualSha = Get-Sha256Digest -Path $fullPath
            if ($actualSha -cne $targetSha) {
                Stop-WithReason "owned window target $index executable hash does not match the approved sha256"
            }
            [void]$targets.Add(@{ path = $fullPath; sha256 = $actualSha; name = [IO.Path]::GetFileName($fullPath); exists = $true; pending = $false })
        }
        elseif ($AllowFutureApplication) {
            [void]$targets.Add(@{ path = $safeTargetPath; sha256 = $targetSha.ToLowerInvariant(); name = [IO.Path]::GetFileName($safeTargetPath); exists = $false; pending = $true })
        }
        else {
            Stop-WithReason "owned window target $index path does not name an existing executable file"
        }
    }
    return ,$targets
}

function Invoke-OwnedFfmpegProbe {
    param([string]$Ffmpeg, [string[]]$Arguments, [int]$TimeoutMs = 5000)
    $argumentString = ($Arguments | ForEach-Object { ConvertTo-ArgString -Argument ([string]$_) }) -join ' '
    $startInfo = New-Object System.Diagnostics.ProcessStartInfo
    $startInfo.FileName = $Ffmpeg
    $startInfo.Arguments = $argumentString
    $startInfo.UseShellExecute = $false
    $startInfo.CreateNoWindow = $true
    $startInfo.RedirectStandardInput = $true
    $startInfo.RedirectStandardOutput = $true
    $startInfo.RedirectStandardError = $true
    $probe = New-Object System.Diagnostics.Process
    $probe.StartInfo = $startInfo
    if (-not $probe.Start()) { return @{ started = $false; timedOut = $false; exitCode = -1; stderr = '' } }
    $probeOut = $probe.StandardOutput.ReadToEndAsync()
    $probeError = $probe.StandardError.ReadToEndAsync()
    $finished = $probe.WaitForExit($TimeoutMs)
    if (-not $finished) {
        try { $probe.Kill() } catch { }
        try { $probe.WaitForExit() } catch { }
        return @{ started = $true; timedOut = $true; exitCode = -1; stderr = '' }
    }
    $errorText = ''
    try { $errorText = [string]$probeError.Result } catch { }
    $exitCode = -1
    try { $exitCode = [int]$probe.ExitCode } catch { }
    return @{ started = $true; timedOut = $false; exitCode = $exitCode; stderr = $errorText }
}

function Get-OwnedGfxcaptureCapability {
    param([string]$Ffmpeg)
    $filtersOut = (& $Ffmpeg -hide_banner -filters 2>&1 | Out-String)
    $present = $false
    foreach ($line in @($filtersOut -split "`r?`n")) {
        if ($line -match '(^|\s)gfxcapture(\s|$)') { $present = $true; break }
    }
    if (-not $present) {
        return @{ supported = $false; reason = 'the gfxcapture source filter is missing' }
    }
    $helpOut = (& $Ffmpeg -hide_banner -h filter=gfxcapture 2>&1 | Out-String)
    if ($LASTEXITCODE -ne 0) {
        Stop-WithReason 'unsupported ffmpeg build: gfxcapture is present but its filter options could not be inspected; refusing owned-window capture'
    }
    foreach ($option in @('hwnd', 'display_border', 'capture_cursor', 'max_framerate')) {
        if ($helpOut -notmatch ('(?im)^\s*' + [regex]::Escape($option) + '\s')) {
            Stop-WithReason ("unsupported ffmpeg build: gfxcapture is missing required option '{0}'; refusing owned-window capture" -f $option)
        }
    }
    $probeArgs = @(
        '-hide_banner', '-loglevel', 'error',
        '-filter_complex', 'gfxcapture=hwnd=0xDEADBEEF:display_border=1:capture_cursor=0:max_framerate=15,hwdownload,format=bgra',
        '-frames:v', '1', '-f', 'null', '-'
    )
    $probe = Invoke-OwnedFfmpegProbe -Ffmpeg $Ffmpeg -Arguments $probeArgs -TimeoutMs 5000
    if (-not $probe['started']) {
        Stop-WithReason 'could not start ffmpeg capability probe for owned-window gfxcapture'
    }
    if ($probe['timedOut']) {
        Stop-WithReason 'unsupported ffmpeg build: gfxcapture option probe hung on an invalid window handle; refusing owned-window capture'
    }
    $lower = ([string]$probe['stderr']).ToLowerInvariant()
    if ($lower -match 'option .* not found' -or $lower -match 'unrecognized option' -or $lower -match 'error parsing option' -or $lower -match 'no such filter' -or $lower -match 'unknown filter') {
        Stop-WithReason 'unsupported ffmpeg build: gfxcapture rejected required options (hwnd, display_border, capture_cursor, max_framerate); refusing owned-window capture'
    }
    return @{ supported = $true; reason = '' }
}

function Assert-OwnedGdigrabHwndCapability {
    param([string]$Ffmpeg)
    $devices = (& $Ffmpeg -hide_banner -devices 2>&1 | Out-String)
    if ($devices -notmatch 'gdigrab') {
        Stop-WithReason 'unsupported ffmpeg build for owned-window capture: the Windows gdigrab input device is missing. Desktop capture fallback is disabled for -OwnedWindowOnly.'
    }
    $probeArgs = @('-hide_banner', '-loglevel', 'error', '-f', 'gdigrab', '-i', 'hwnd=0xDEADBEEF', '-frames:v', '1', '-f', 'null', '-')
    $probe = Invoke-OwnedFfmpegProbe -Ffmpeg $Ffmpeg -Arguments $probeArgs -TimeoutMs 5000
    if (-not $probe['started']) {
        Stop-WithReason 'could not start ffmpeg capability probe for owned-window capture'
    }
    if ($probe['timedOut']) {
        Stop-WithReason 'unsupported ffmpeg build: HWND capability probe hung on an invalid window handle; desktop fallback is disabled'
    }
    $lower = ([string]$probe['stderr']).ToLowerInvariant()
    if ($lower -match 'unknown input format' -or $lower -match 'unrecognized option' -or $lower -match 'option .* not found' -or $lower -match 'invalid input') {
        Stop-WithReason 'unsupported ffmpeg build: installed ffmpeg does not support app-window HWND capture (gdigrab hwnd=<handle>); desktop and title capture fallbacks are disabled for -OwnedWindowOnly.'
    }
    if ($lower -notmatch 'window' -and $lower -notmatch 'hwnd') {
        Stop-WithReason 'unsupported ffmpeg build: installed ffmpeg did not identify HWND window capture support cleanly; desktop fallback is disabled'
    }
}

function Assert-OwnedWindowFfmpegCapability {
    param(
        [string]$Ffmpeg,
        [string]$RequestedBackend = 'auto',
        [bool]$NeedInstallerGdigrab = $false
    )
    $gfxSupported = $false
    $gdigrabSupported = $false
    $preferred = ''
    if ($RequestedBackend -ceq $OwnedWindowBackendGfxcapture -or $RequestedBackend -ceq 'auto') {
        $gfxInfo = Get-OwnedGfxcaptureCapability -Ffmpeg $Ffmpeg
        $gfxSupported = [bool]$gfxInfo['supported']
        if ($RequestedBackend -ceq $OwnedWindowBackendGfxcapture -and -not $gfxSupported) {
            Stop-WithReason ("unsupported ffmpeg build: verified HWND gfxcapture capture is unavailable ({0}); desktop, monitor, title and crop fallbacks are disabled for -OwnedWindowOnly." -f $gfxInfo['reason'])
        }
    }
    if ($RequestedBackend -ceq $OwnedWindowBackendGdigrab) {
        Assert-OwnedGdigrabHwndCapability -Ffmpeg $Ffmpeg
        $gdigrabSupported = $true
    }
    if ($NeedInstallerGdigrab -and -not $gdigrabSupported) {
        Assert-OwnedGdigrabHwndCapability -Ffmpeg $Ffmpeg
        $gdigrabSupported = $true
    }
    if ($RequestedBackend -ceq $OwnedWindowBackendGfxcapture) { $preferred = $OwnedWindowBackendGfxcapture }
    elseif ($RequestedBackend -ceq $OwnedWindowBackendGdigrab) { $preferred = $OwnedWindowBackendGdigrab }
    elseif ($gfxSupported) { $preferred = $OwnedWindowBackendGfxcapture }
    else {
        if (-not $gdigrabSupported) {
            Assert-OwnedGdigrabHwndCapability -Ffmpeg $Ffmpeg
            $gdigrabSupported = $true
        }
        $preferred = $OwnedWindowBackendGdigrab
    }
    if ($preferred -ceq $OwnedWindowBackendGfxcapture -and -not $gfxSupported) {
        Stop-WithReason 'unsupported ffmpeg build: verified HWND gfxcapture capture is unavailable; refusing owned-window capture'
    }
    if ($preferred -ceq $OwnedWindowBackendGdigrab -and -not $gdigrabSupported) {
        Stop-WithReason 'unsupported ffmpeg build: verified HWND gdigrab capture is unavailable; refusing owned-window capture'
    }
    return @{
        preferredBackend = $preferred
        gfxcaptureSupported = $gfxSupported
        gdigrabSupported = $gdigrabSupported
    }
}

function Resolve-Tool {
    param([string]$Explicit, [string]$Name)
    # Fixed candidate order: an explicit path is binding and never falls back;
    # otherwise the script-adjacent tool wins over PATH. No download or guess.
    if (-not [string]::IsNullOrWhiteSpace($Explicit)) {
        if (-not (Test-Path -LiteralPath $Explicit -PathType Leaf)) {
            Stop-WithReason "explicit -FfmpegPath/-FfprobePath for '$Name' does not name an existing file; no candidate fallback is allowed"
        }
        return (Resolve-Path -LiteralPath $Explicit).Path
    }
    $sibling = Join-Path $PSScriptRoot ($Name + '.exe')
    if (Test-Path -LiteralPath $sibling -PathType Leaf) {
        return (Resolve-Path -LiteralPath $sibling).Path
    }
    $command = Get-Command $Name -ErrorAction SilentlyContinue
    if ($null -ne $command -and (Test-Path -LiteralPath $command.Source -PathType Leaf)) {
        return (Resolve-Path -LiteralPath $command.Source).Path
    }
    return ''
}

function Read-WitnessMap {
    param([string[]]$Items, [bool]$AllowPendingOwnerInstall = $false)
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
        $safePath = Assert-SafeLocalWindowsPath -Value $value -Name "witness '$role' path"
        $pathState = Get-SafePathState -Path $safePath -Name "witness '$role'"
        if (-not $pathState['exists']) {
            if ($AllowPendingOwnerInstall -and ($role -eq 'application_executable' -or $role -eq 'saved_work')) {
                $roles[$role] = @{ role = $role; state = 'pending'; path = $safePath; pending = $true }
                continue
            }
            Stop-WithReason "witness '$role' must be an existing file or 'absent'"
        }
        if (-not $pathState['isFile']) {
            Stop-WithReason "witness '$role' must name a regular file"
        }
        if ([int64]$pathState['length'] -le 0) {
            Stop-WithReason "witness '$role' is empty"
        }
        $fullPath = [string]$pathState['path']
        $roles[$role] = @{
            role = $role
            state = 'present'
            path = $fullPath
            sha256 = (Get-Sha256Digest -Path $fullPath)
            bytes = [int64]$pathState['length']
            pending = $false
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
    $safeReleasePath = Assert-SafeLocalWindowsPath -Value $Path -Name 'release artifact path'
    $releaseState = Get-SafePathState -Path $safeReleasePath -Name 'release artifact'
    if (-not $releaseState['exists'] -or -not $releaseState['isFile']) {
        Stop-WithReason "release artifact must be an existing regular file"
    }
    if ([int64]$releaseState['length'] -le 0) {
        Stop-WithReason "release artifact is empty"
    }
    $fullReleasePath = [string]$releaseState['path']
    $digest = Get-Sha256Digest -Path $fullReleasePath
    if ($Roles.ContainsKey($role)) {
        $existing = $Roles[$role]
        if ($existing.state -ne 'present' -or $existing.sha256 -ne $digest -or [int64]$existing.bytes -ne [int64]$releaseState['length'] -or [string]$existing['path'] -ine $fullReleasePath) {
            Stop-WithReason "release artifact does not match the '$role' witness"
        }
    }
    else {
        $Roles[$role] = @{ role = $role; state = 'present'; path = $fullReleasePath; sha256 = $digest; bytes = [int64]$releaseState['length']; pending = $false }
    }
    return $digest
}

function Assert-WitnessContract {
    param([hashtable]$Roles, [string]$RecordingKind, [string]$ReleaseDigest, [bool]$AllowPendingOwnerInstall = $false)
    foreach ($requirement in @($RequiredWitnesses[$RecordingKind])) {
        if (-not $Roles.ContainsKey($requirement.role)) {
            Stop-WithReason "kind '$RecordingKind' requires -Witness '$($requirement.role)=<file|absent>'"
        }
        if ($Roles[$requirement.role].state -ne $requirement.state) {
            $allowedPending = $AllowPendingOwnerInstall -and $requirement.state -eq 'present' -and
                $Roles[$requirement.role].state -eq 'pending' -and
                ($requirement.role -eq 'application_executable' -or $requirement.role -eq 'saved_work')
            if (-not $allowedPending) {
                Stop-WithReason "witness '$($requirement.role)' must be in state '$($requirement.state)'"
            }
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

function Assert-OwnerInstallPinnedIdentity {
    param([hashtable]$Roles, [System.Collections.ArrayList]$Targets, [string]$ReleaseDigest)
    if (-not ($OwnedWindowOnly -and $HostKind -ceq $HostKindOwnerLaptop -and $Kind -eq 'install')) { return }
    if (-not $Roles.ContainsKey('installer') -or $Roles['installer'].state -ne 'present') {
        Stop-WithReason 'owner_laptop install requires an existing verified installer witness'
    }
    if (-not $Roles.ContainsKey('application_executable')) {
        Stop-WithReason 'owner_laptop install requires a pinned application_executable witness'
    }
    $installerPath = [string]$Roles['installer'].path
    $installerSha = [string]$Roles['installer'].sha256
    $appWitness = $Roles['application_executable']
    $appPath = [string]$appWitness.path
    $installerTarget = $null
    $appTarget = $null
    foreach ($target in $Targets) {
        if ([string]$target['path'] -ieq $installerPath) { $installerTarget = $target }
        if ([string]$target['path'] -ieq $appPath) { $appTarget = $target }
    }
    if ($null -eq $installerTarget -or -not $installerTarget['exists'] -or [string]$installerTarget['sha256'] -cne $installerSha) {
        Stop-WithReason 'owner_laptop install requires the existing installer witness to match an approved existing window target path and sha256'
    }
    if ($ReleaseDigest -cne $installerSha) {
        Stop-WithReason 'owner_laptop install release artifact must match the approved installer witness'
    }
    if ($null -eq $appTarget) {
        Stop-WithReason 'owner_laptop install requires the application_executable witness path to be pinned in approved window targets'
    }
    if ([string]$appTarget['sha256'] -cnotmatch '^sha256:[a-f0-9]{64}$') {
        Stop-WithReason 'owner_laptop install pinned application target sha256 is invalid'
    }
    foreach ($target in $Targets) {
        if (-not $target['exists'] -and ([string]$target['path'] -ine $appPath)) {
            Stop-WithReason 'only the pinned application_executable witness path may be preapproved before installation'
        }
    }
    if (-not $appTarget['exists']) {
        $appState = Get-SafePathState -Path $appPath -Name 'application_executable witness'
        if ($appState['exists']) {
            if (-not $appState['isFile'] -or [int64]$appState['length'] -le 0) {
                Stop-WithReason 'application_executable witness is not a non-empty regular file'
            }
            $appSha = Get-Sha256Digest -Path ([string]$appState['path'])
            if ($appSha -cne [string]$appTarget['sha256']) {
                Stop-WithReason 'application_executable witness does not match the preapproved pinned sha256'
            }
            $appTarget['exists'] = $true
            $appTarget['pending'] = $false
            $appTarget['path'] = [string]$appState['path']
            $Roles['application_executable']['state'] = 'present'
            $Roles['application_executable']['path'] = [string]$appState['path']
            $Roles['application_executable']['sha256'] = $appSha
            $Roles['application_executable']['bytes'] = [int64]$appState['length']
        }
        elseif ($Roles['application_executable'].state -eq 'present') {
            Stop-WithReason 'application_executable witness state is inconsistent with the preapproved pinned target'
        }
    }
    elseif ($Roles['application_executable'].state -ne 'present' -or [string]$Roles['application_executable'].sha256 -cne [string]$appTarget['sha256']) {
        Stop-WithReason 'application_executable witness does not match the preapproved pinned sha256'
    }
}

function Resolve-OwnerInstallCompletionWitnesses {
    param([hashtable]$Roles, [System.Collections.ArrayList]$Targets)
    if (-not ($OwnedWindowOnly -and $HostKind -ceq $HostKindOwnerLaptop -and $Kind -eq 'install')) { return }
    foreach ($roleName in @('installer', 'application_executable', 'saved_work')) {
        if (-not $Roles.ContainsKey($roleName)) {
            Stop-WithReason "owner_laptop install completion requires witness '$roleName'"
        }
    }
    $installer = $Roles['installer']
    $installerState = Get-SafePathState -Path ([string]$installer['path']) -Name 'installer witness'
    if (-not $installerState['exists'] -or -not $installerState['isFile'] -or [int64]$installerState['length'] -le 0) {
        Stop-WithReason 'installer witness is missing or invalid at completion; refusing to commit pack'
    }
    $installerSha = Get-Sha256Digest -Path ([string]$installerState['path'])
    if ($installerSha -cne [string]$installer['sha256'] -or [int64]$installerState['length'] -ne [int64]$installer['bytes']) {
        Stop-WithReason 'installer witness changed before completion; refusing to commit pack'
    }
    $appPath = [string]$Roles['application_executable']['path']
    $appTarget = $null
    foreach ($target in $Targets) {
        if ([string]$target['path'] -ieq $appPath) { $appTarget = $target }
    }
    if ($null -eq $appTarget) {
        Stop-WithReason 'application_executable completion witness is not pinned in approved window targets'
    }
    $appState = Get-SafePathState -Path $appPath -Name 'application_executable witness'
    if (-not $appState['exists'] -or -not $appState['isFile'] -or [int64]$appState['length'] -le 0) {
        Stop-WithReason 'application_executable witness is missing or invalid at completion; refusing to commit pack'
    }
    $appSha = Get-Sha256Digest -Path ([string]$appState['path'])
    if ($appSha -cne [string]$appTarget['sha256']) {
        Stop-WithReason 'application_executable completion hash does not match the preapproved pinned sha256'
    }
    $Roles['application_executable']['state'] = 'present'
    $Roles['application_executable']['path'] = [string]$appState['path']
    $Roles['application_executable']['sha256'] = $appSha
    $Roles['application_executable']['bytes'] = [int64]$appState['length']
    $saved = $Roles['saved_work']
    $savedState = Get-SafePathState -Path ([string]$saved['path']) -Name 'saved_work witness'
    if (-not $savedState['exists'] -or -not $savedState['isFile'] -or [int64]$savedState['length'] -le 0) {
        Stop-WithReason 'saved_work witness is missing or invalid at completion; refusing to commit pack'
    }
    $Roles['saved_work']['state'] = 'present'
    $Roles['saved_work']['path'] = [string]$savedState['path']
    $Roles['saved_work']['sha256'] = Get-Sha256Digest -Path ([string]$savedState['path'])
    $Roles['saved_work']['bytes'] = [int64]$savedState['length']
    foreach ($target in $Targets) {
        $targetState = Get-SafePathState -Path ([string]$target['path']) -Name 'approved window target'
        if ($targetState['exists']) {
            if (-not $targetState['isFile'] -or [int64]$targetState['length'] -le 0) {
                Stop-WithReason 'approved window target is not a non-empty regular executable at completion'
            }
            $targetSha = Get-Sha256Digest -Path ([string]$targetState['path'])
            if ($targetSha -cne [string]$target['sha256']) {
                Stop-WithReason 'approved window target hash differs at completion; refusing to commit pack'
            }
            $target['exists'] = $true
            $target['pending'] = $false
            $target['path'] = [string]$targetState['path']
        }
        elseif ($target['exists'] -or [string]$target['path'] -ieq $appPath) {
            Stop-WithReason 'approved window target is missing at completion; refusing to commit pack'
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
    # Mask the outer 16px before luma sampling so the gfxcapture display_border
    # highlight or a window frame cannot make an all-black app window look useful.
    $mask = 'drawbox=x=0:y=0:w=iw:h=16:color=black:t=fill,drawbox=x=0:y=ih-16:w=iw:h=16:color=black:t=fill,drawbox=x=0:y=0:w=16:h=ih:color=black:t=fill,drawbox=x=iw-16:y=0:w=16:h=ih:color=black:t=fill'
    $stats = & $Ffmpeg -v error -i $VideoPath -vf ($mask + ",select='not(mod(n,5))',signalstats,metadata=print:file=-") -frames:v 30 -f null - 2>&1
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

$script:OwnedDigestCache = @{}

function Assert-DisplayAvailable {
    $screenCount = -1
    try {
        Add-Type -AssemblyName System.Windows.Forms -ErrorAction Stop
        $screenCount = @([System.Windows.Forms.Screen]::AllScreens | Where-Object { $_.Bounds.Width -gt 0 -and $_.Bounds.Height -gt 0 }).Count
    }
    catch { $screenCount = -1 }
    if ($screenCount -lt 0) {
        try {
            $screenCount = @(Get-CimInstance Win32_VideoController -ErrorAction Stop | Where-Object { [int]$_.CurrentHorizontalResolution -gt 0 -and [int]$_.CurrentVerticalResolution -gt 0 }).Count
        }
        catch { $screenCount = 0 }
    }
    if ($screenCount -lt 1) {
        Stop-WithReason 'no active display is available for recording; refusing before any capture'
    }
}

function Get-OwnedVerifiedDigest {
    param([string]$Path, [int]$MaxAgeMs = 3000)
    $pathState = Get-SafePathState -Path $Path -Name 'approved executable'
    if (-not $pathState['exists'] -or -not $pathState['isFile'] -or [int64]$pathState['length'] -le 0) {
        throw 'approved executable path is missing or not a non-empty regular file'
    }
    $item = Get-Item -LiteralPath ([string]$pathState['path']) -ErrorAction Stop
    $key = ([string]$pathState['path']).ToLowerInvariant()
    $now = [DateTime]::UtcNow.Ticks
    $stamp = $item.LastWriteTimeUtc.Ticks
    if ($script:OwnedDigestCache.ContainsKey($key)) {
        $entry = $script:OwnedDigestCache[$key]
        if ([int64]$entry['length'] -eq [int64]$item.Length -and [int64]$entry['stamp'] -eq [int64]$stamp -and ($now - [int64]$entry['at']) -le ([int64]$MaxAgeMs * 10000)) {
            return [string]$entry['sha256']
        }
    }
    $digest = Get-Sha256Digest -Path $item.FullName
    $script:OwnedDigestCache[$key] = @{ sha256 = $digest; length = [int64]$item.Length; stamp = [int64]$stamp; at = $now }
    return $digest
}

function Get-OwnedBlockedReason {
    param([int]$SessionId)
    if (-not [Environment]::UserInteractive) { return 'session_locked' }
    try {
        $self = Get-Process -Id $PID -ErrorAction Stop
        if ([int]$self.SessionId -ne $SessionId -or $SessionId -eq 0) { return 'session_locked' }
    }
    catch { return 'session_locked' }
    if (@(Get-Process -Name 'LogonUI' -ErrorAction SilentlyContinue).Count -gt 0) { return 'session_locked' }
    if (@(Get-Process -Name 'consent' -ErrorAction SilentlyContinue).Count -gt 0) { return 'security_prompt' }
    return ''
}

function Get-OwnedWindowCandidate {
    param([System.Collections.ArrayList]$Targets, [int]$SessionId, [int]$HashMaxAgeMs = 3000)
    $byPath = @{}
    foreach ($target in $Targets) { $byPath[([string]$target['path']).ToLowerInvariant()] = $target }
    $candidates = New-Object System.Collections.ArrayList
    $identityLost = ''
    foreach ($proc in @(Get-Process -ErrorAction SilentlyContinue)) {
        try {
            if ([int]$proc.SessionId -ne $SessionId) { continue }
        }
        catch { continue }
        $handle = [int64]0
        try { $handle = [int64]$proc.MainWindowHandle } catch { continue }
        if ($handle -le 0) { continue }
        $procPath = ''
        try { $procPath = [string]$proc.Path } catch { continue }
        if ([string]::IsNullOrWhiteSpace($procPath)) { continue }
        try { $procPath = [IO.Path]::GetFullPath($procPath) } catch { continue }
        $key = $procPath.ToLowerInvariant()
        if (-not $byPath.ContainsKey($key)) { continue }
        $approved = $byPath[$key]
        try { $digest = Get-OwnedVerifiedDigest -Path $procPath -MaxAgeMs $HashMaxAgeMs }
        catch { $identityLost = 'approved executable became unreadable or a reparse point'; continue }
        if ($digest -cne [string]$approved['sha256']) {
            $identityLost = 'approved executable hash changed'
            continue
        }
        [void]$candidates.Add(@{
            pid = [int]$proc.Id
            handle = [int64]$handle
            path = $procPath
            sha256 = [string]$approved['sha256']
            name = [string]$approved['name']
        })
    }
    if ($identityLost -ne '') { return @{ status = 'identity_lost'; reason = $identityLost } }
    if ($candidates.Count -gt 1) { return @{ status = 'ambiguous'; count = $candidates.Count } }
    if ($candidates.Count -eq 1) { return @{ status = 'active'; candidate = $candidates[0] } }
    return @{ status = 'none' }
}

function Resolve-OwnedCaptureBackend {
    param([hashtable]$Context, [hashtable]$Candidate)
    $backend = [string]$Context['preferredBackend']
    if ([bool]$Context['installerGdigrab'] -and [string]$Context['installerPath'] -ne '' -and [string]$Candidate['path'] -ieq [string]$Context['installerPath']) {
        $backend = $OwnedWindowBackendGdigrab
    }
    if ($backend -ceq $OwnedWindowBackendGfxcapture) {
        if (-not [bool]$Context['gfxcaptureSupported']) {
            throw 'unsupported ffmpeg build: verified HWND gfxcapture capture is unavailable before an app-window segment started'
        }
    }
    elseif ($backend -ceq $OwnedWindowBackendGdigrab) {
        if (-not [bool]$Context['gdigrabSupported']) {
            throw 'unsupported ffmpeg build: verified HWND gdigrab capture is unavailable before an app-window segment started'
        }
    }
    else {
        throw 'owned-window capture backend is not resolved; refusing to start capture'
    }
    return $backend
}

function Get-SanitizedCaptureFailureClass {
    param([string]$Text)
    $value = ''
    if ($null -ne $Text) { $value = [string]$Text }
    if ([string]::IsNullOrWhiteSpace($value)) { return 'no_diagnostic' }
    $lower = $value.ToLowerInvariant()
    if ($lower -match 'no such window|invalid.*(hwnd|handle|window)|window.*(closed|destroy|missing|not found|lost)|hwnd.*(invalid|not found|closed)|gfxcapture.*(fail|error)|capture.*window') { return 'window_unavailable' }
    if ($lower -match 'dimension|width|height|not divisible|invalid size|resolution|scale.*(fail|error)|aspect') { return 'frame_dimensions' }
    if ($lower -match 'pixel format|pix_fmt|bgra|yuv420p|unsupported.*format|format.*(not support|invalid)') { return 'pixel_format' }
    if ($lower -match 'encoder|libx264|x264|codec|avcodec|malloc|out of memory|cannot allocate') { return 'encoder_error' }
    if ($lower -match 'permission denied|no space|disk|write.*(fail|error)|error opening output|output.*(fail|error)|could not open') { return 'output_write' }
    if ($lower -match 'timeout|timed out|hang') { return 'timeout' }
    return 'ffmpeg_error'
}

function Set-OwnedFailureDiagnostic {
    param([hashtable]$Context, [string]$Stage, [string]$FailureClass, [int]$ExitCode = -1, [int]$Width = 0, [int]$Height = 0)
    if ($null -eq $Context) { return }
    if ($null -ne $Context['failure']) { return }
    $safeStage = [string]$Stage
    if ([string]::IsNullOrWhiteSpace($safeStage) -or $safeStage -notmatch '^[a-z0-9_]{1,32}$') { $safeStage = 'capture' }
    $safeClass = [string]$FailureClass
    if ([string]::IsNullOrWhiteSpace($safeClass) -or $safeClass -notmatch '^[a-z0-9_]{1,48}$') { $safeClass = 'unknown' }
    $entry = [ordered]@{
        stage = $safeStage
        class = $safeClass
        exit_code = [int]$ExitCode
        incomplete = $true
    }
    if ($Width -gt 0 -and $Height -gt 0) {
        $entry['width'] = [int]$Width
        $entry['height'] = [int]$Height
    }
    $Context['failure'] = $entry
}

function Start-OwnedCaptureSegment {
    param([hashtable]$Context, [hashtable]$Candidate)
    # Revalidate live process, handle, session, safe path and pinned hash before
    # every frame source starts; there is no unchecked capture path.
    $blocked = Get-OwnedBlockedReason -SessionId ([int]$Context['sessionId'])
    if ($blocked -ne '') {
        throw "owned-window capture refused: $blocked detected before an app-window segment started"
    }
    if ([int64]$Candidate['handle'] -le 0) {
        throw 'approved window handle is missing or not a positive verified HWND before capture started'
    }
    $liveProc = $null
    try { $liveProc = Get-Process -Id ([int]$Candidate['pid']) -ErrorAction Stop }
    catch { throw 'approved window process is no longer running before capture started' }
    if ([int]$liveProc.SessionId -ne [int]$Context['sessionId']) {
        throw 'approved window process session changed before capture started'
    }
    $liveHandle = [int64]0
    try { $liveHandle = [int64]$liveProc.MainWindowHandle } catch { }
    if ($liveHandle -le 0 -or $liveHandle -ne [int64]$Candidate['handle']) {
        throw 'approved window handle changed before capture started'
    }
    $livePath = ''
    try { $livePath = [IO.Path]::GetFullPath([string]$liveProc.Path) } catch { throw 'approved window process path is unavailable before capture started' }
    if ($livePath -ine [string]$Candidate['path']) {
        throw 'approved window process path changed before capture started'
    }
    $digest = Get-OwnedVerifiedDigest -Path ([string]$Candidate['path']) -MaxAgeMs 0
    if ($digest -cne [string]$Candidate['sha256']) {
        throw 'approved executable hash changed before app-window capture started'
    }
    $Context['segmentCounter'] = [int]$Context['segmentCounter'] + 1
    $index = [int]$Context['segmentCounter']
    $relative = 'recordings/{0}-{1}-clip-{2:d2}.mp4' -f $Context['kind'], $Context['timestamp'], $index
    $clipPath = Join-Path $Context['outputPath'] $relative
    if (Test-Path -LiteralPath $clipPath) {
        throw 'app-window clip path already exists; refusing to overwrite evidence'
    }
    $backend = Resolve-OwnedCaptureBackend -Context $Context -Candidate $Candidate
    $exactHandle = ('0x{0:X}' -f [int64]$Candidate['handle'])
    if ($backend -ceq $OwnedWindowBackendGfxcapture) {
        $gfxFilter = 'gfxcapture=hwnd={0}:display_border=1:capture_cursor=0:max_framerate={1},hwdownload,format=bgra,format=yuv420p,scale=trunc(iw/2)*2:trunc(ih/2)*2[vout]' -f $exactHandle, [string]$Context['fps']
        $ffArgs = @(
            '-hide_banner', '-loglevel', 'warning', '-y',
            '-filter_complex', $gfxFilter, '-map', '[vout]',
            '-an',
            '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-movflags', '+faststart',
            $clipPath
        )
    }
    else {
        $ffArgs = @(
            '-hide_banner', '-loglevel', 'warning', '-y',
            '-f', 'gdigrab', '-framerate', [string]$Context['fps'], '-draw_mouse', '0',
            '-i', ('hwnd={0}' -f $exactHandle),
            '-an', '-vf', 'scale=trunc(iw/2)*2:trunc(ih/2)*2',
            '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-movflags', '+faststart',
            $clipPath
        )
    }
    $argumentString = ($ffArgs | ForEach-Object { ConvertTo-ArgString -Argument ([string]$_) }) -join ' '
    $startInfo = New-Object System.Diagnostics.ProcessStartInfo
    $startInfo.FileName = [string]$Context['ffmpeg']
    $startInfo.Arguments = $argumentString
    $startInfo.UseShellExecute = $false
    $startInfo.CreateNoWindow = $true
    $startInfo.RedirectStandardInput = $true
    $startInfo.RedirectStandardOutput = $true
    $startInfo.RedirectStandardError = $true
    $proc = New-Object System.Diagnostics.Process
    $proc.StartInfo = $startInfo
    if (-not $proc.Start()) {
        throw 'ffmpeg could not start the app-window recording process'
    }
    $stdoutTask = $proc.StandardOutput.ReadToEndAsync()
    $stderrTask = $proc.StandardError.ReadToEndAsync()
    $wallStart = [int64]0
    if ($null -ne $Context['clock']) { $wallStart = [int64]$Context['clock'].ElapsedMilliseconds }
    $segment = @{
        index = $index
        path = $clipPath
        relative = $relative
        proc = $proc
        stdoutTask = $stdoutTask
        stderrTask = $stderrTask
        pid = [int]$Candidate['pid']
        handle = [int64]$Candidate['handle']
        sha256 = [string]$Candidate['sha256']
        backend = $backend
        wallStartMs = $wallStart
        wallEndMs = [int64]0
        durationMs = [int64]0
        width = 0
        height = 0
        exitCode = 0
        failureStage = ''
        failureClass = ''
        finalize = 'running'
    }
    Start-Sleep -Milliseconds 600
    if ($proc.HasExited) {
        $early = ''
        try { $early = [string]$stderrTask.Result } catch { }
        $failureClass = Get-SanitizedCaptureFailureClass -Text $early
        $exitCode = -1
        try { $exitCode = [int]$proc.ExitCode } catch { }
        $segment['exitCode'] = $exitCode
        $segment['failureStage'] = 'start'
        $segment['failureClass'] = $failureClass
        $segment['finalize'] = 'exited_early'
        $segment['wallEndMs'] = $wallStart
        [void]$Context['segments'].Add($segment)
        Update-OwnedSegmentMediaInfo -Context $Context -Segment $segment
        Set-OwnedFailureDiagnostic -Context $Context -Stage 'start' -FailureClass $failureClass -ExitCode $exitCode -Width ([int]$segment['width']) -Height ([int]$segment['height'])
        $Context['activeSegment'] = $null
        $Context['activeTarget'] = $null
        throw ("app-window ffmpeg exited before recording began (stage=start, class={0}, exit={1})" -f $failureClass, $exitCode)
    }
    $Context['activeSegment'] = $segment
    $Context['activeTarget'] = $Candidate
    Write-Host ("Capturing approved window: {0} (pid {1}, sha256 {2})" -f $Candidate['name'], $Candidate['pid'], ([string]$Candidate['sha256']).Substring(0, 19)) -ForegroundColor Green
    return $segment
}

function Stop-OwnedCaptureSegment {
    param([hashtable]$Context)
    $segment = $Context['activeSegment']
    if ($null -eq $segment) { return }
    $Context['activeSegment'] = $null
    $proc = $segment['proc']
    $finalize = 'missing'
    if ($null -ne $proc -and -not $proc.HasExited) {
        try {
            $proc.StandardInput.WriteLine('q')
            $proc.StandardInput.Close()
        }
        catch { }
        if ($proc.WaitForExit(15000)) {
            $finalize = 'graceful'
        }
        else {
            $finalize = 'forced_kill'
            try { $proc.Kill() } catch { }
            try { $proc.WaitForExit() } catch { }
            if ([string]$segment['failureClass'] -eq '') {
                $segment['failureStage'] = 'stop'
                $segment['failureClass'] = 'graceful_stop_timeout'
            }
            Set-OwnedFailureDiagnostic -Context $Context -Stage 'stop' -FailureClass 'graceful_stop_timeout' -ExitCode -1
        }
    }
    elseif ($null -ne $proc) {
        $finalize = 'exited'
        try { $proc.WaitForExit() } catch { }
    }
    if ($null -ne $Context['clock']) { $segment['wallEndMs'] = [int64]$Context['clock'].ElapsedMilliseconds }
    if ($null -ne $proc) {
        try { $segment['exitCode'] = [int]$proc.ExitCode } catch { $segment['exitCode'] = -1 }
    }
    $segment['finalize'] = $finalize
    if ($null -ne $segment['stderrTask']) {
        try { [void]$segment['stderrTask'].Result } catch { }
    }
    Update-OwnedSegmentMediaInfo -Context $Context -Segment $segment
    $alreadyAdded = $false
    foreach ($prior in @($Context['segments'])) {
        if ([int]$prior['index'] -eq [int]$segment['index']) { $alreadyAdded = $true; break }
    }
    if (-not $alreadyAdded) { [void]$Context['segments'].Add($segment) }
}

function Add-OwnedSwitchDiscontinuity {
    param([hashtable]$Context, [hashtable]$Candidate)
    $reason = [string]$Context['pendingReason']
    if ($reason -eq '' -or $null -eq $Context['activeSegment']) { return }
    $fromSha = [string]$Context['pendingFrom']
    if ($reason -eq 'target_lost' -and $fromSha -ne '' -and $fromSha -cne [string]$Candidate['sha256']) {
        $reason = 'target_switched'
    }
    $lastEnd = [int64]0
    $segments = @($Context['segments'])
    if ($segments.Count -gt 0) {
        $lastEnd = [int64]$segments[$segments.Count - 1]['wallEndMs']
    }
    $gap = [int64]$Context['activeSegment']['wallStartMs'] - $lastEnd
    if ($gap -lt 0) { $gap = 0 }
    [void]$Context['rawDiscontinuities'].Add(@{
        reason = $reason
        after_clip = [int]$Context['activeSegment']['index'] - 1
        gap_ms = $gap
        from_sha256 = $fromSha
        to_sha256 = [string]$Candidate['sha256']
    })
    $Context['pendingReason'] = ''
    $Context['pendingFrom'] = ''
    $Context['pendingSinceMs'] = [int64]0
}

function Set-OwnedHardStop {
    param([hashtable]$Context, [string]$Reason, [string]$Detail)
    if ($null -ne $Context['hardStop']) { return }
    if ($null -ne $Context['activeSegment']) {
        $fromSha = ''
        if ($null -ne $Context['activeTarget']) { $fromSha = [string]$Context['activeTarget']['sha256'] }
        Stop-OwnedCaptureSegment -Context $Context
        [void]$Context['rawDiscontinuities'].Add(@{
            reason = $Reason
            after_clip = @($Context['segments']).Count
            gap_ms = [int64]0
            from_sha256 = $fromSha
            to_sha256 = ''
            terminal = $true
        })
    }
    $Context['hardStop'] = @{ reason = $Reason; detail = $Detail }
}

function Update-OwnedCaptureState {
    param([hashtable]$Context)
    if ($null -ne $Context['hardStop']) { return }
    $blocked = Get-OwnedBlockedReason -SessionId ([int]$Context['sessionId'])
    if ($blocked -ne '') {
        Set-OwnedHardStop -Context $Context -Reason $blocked -Detail 'security prompt or session lock detected; capture stopped before any further frames'
        return
    }
    if ($null -ne $Context['activeSegment']) {
        $segment = $Context['activeSegment']
        $proc = $segment['proc']
        if ($null -ne $proc -and $proc.HasExited) {
            $exitCode = -1
            try { $exitCode = [int]$proc.ExitCode } catch { }
            $rawError = ''
            if ($null -ne $segment['stderrTask']) { try { $rawError = [string]$segment['stderrTask'].Result } catch { } }
            $failureClass = Get-SanitizedCaptureFailureClass -Text $rawError
            $segment['failureStage'] = 'capture'
            $segment['failureClass'] = $failureClass
            $segment['exitCode'] = $exitCode
            $activePid = 0
            $activeHandle = [int64]0
            $fromSha = ''
            if ($null -ne $Context['activeTarget']) {
                $activePid = [int]$Context['activeTarget']['pid']
                $activeHandle = [int64]$Context['activeTarget']['handle']
                $fromSha = [string]$Context['activeTarget']['sha256']
            }
            Stop-OwnedCaptureSegment -Context $Context
            Update-OwnedSegmentMediaInfo -Context $Context -Segment $segment
            Set-OwnedFailureDiagnostic -Context $Context -Stage 'capture' -FailureClass $failureClass -ExitCode $exitCode -Width ([int]$segment['width']) -Height ([int]$segment['height'])
            $candidate = Get-OwnedWindowCandidate -Targets $Context['targets'] -SessionId ([int]$Context['sessionId']) -HashMaxAgeMs 0
            $Context['lastCandidate'] = $candidate
            $status = [string]$candidate['status']
            if ($status -eq 'identity_lost' -or $status -eq 'ambiguous') {
                $stopReason = 'identity_ambiguous'
                if ($status -eq 'identity_lost') { $stopReason = 'identity_lost' }
                Set-OwnedHardStop -Context $Context -Reason $stopReason -Detail ("capture stopped after ffmpeg exit (stage=capture, class={0}, exit={1})" -f $failureClass, $exitCode)
                return
            }
            if ($status -eq 'active') {
                $c = $candidate['candidate']
                if ([int]$c['pid'] -eq $activePid -and [int64]$c['handle'] -eq $activeHandle -and [string]$c['sha256'] -ceq $fromSha) {
                    $restarts = [int]$Context['captureRestarts']
                    if ($restarts -lt 2) {
                        $Context['captureRestarts'] = $restarts + 1
                        $Context['activeTarget'] = $c
                        $Context['pendingReason'] = 'capture_restarted'
                        $Context['pendingFrom'] = $fromSha
                        $Context['pendingSinceMs'] = [int64]$Context['monitorClock'].ElapsedMilliseconds
                        [void](Start-OwnedCaptureSegment -Context $Context -Candidate $c)
                        $Context['failure'] = $null
                        Add-OwnedSwitchDiscontinuity -Context $Context -Candidate $c
                        return
                    }
                    Set-OwnedHardStop -Context $Context -Reason 'capture_failed' -Detail ("app-window ffmpeg failed repeatedly (stage=capture, class={0}, exit={1})" -f $failureClass, $exitCode)
                    return
                }
                if ($activePid -gt 0 -and [int]$c['pid'] -eq $activePid) {
                    Set-OwnedHardStop -Context $Context -Reason 'identity_lost' -Detail ("capture stopped after ffmpeg exit (stage=capture, class={0}, exit={1})" -f $failureClass, $exitCode)
                    return
                }
            }
            $Context['activeTarget'] = $null
            $Context['pendingReason'] = 'target_lost'
            $Context['pendingFrom'] = $fromSha
            $Context['pendingSinceMs'] = [int64]$Context['monitorClock'].ElapsedMilliseconds
            return
        }
    }
    $nowMs = [int64]$Context['monitorClock'].ElapsedMilliseconds
    if ($null -ne $Context['lastCandidate'] -and ($nowMs - [int64]$Context['lastScanMs']) -lt 300) { return }
    $Context['lastScanMs'] = $nowMs
    $candidate = Get-OwnedWindowCandidate -Targets $Context['targets'] -SessionId ([int]$Context['sessionId']) -HashMaxAgeMs 3000
    $Context['lastCandidate'] = $candidate
    $status = [string]$candidate['status']
    if ($status -eq 'identity_lost') {
        Set-OwnedHardStop -Context $Context -Reason 'identity_lost' -Detail ([string]$candidate['reason'])
        return
    }
    if ($status -eq 'ambiguous') {
        Set-OwnedHardStop -Context $Context -Reason 'identity_ambiguous' -Detail 'more than one approved application window is visible; refusing to choose'
        return
    }
    if ($status -eq 'active') {
        $c = $candidate['candidate']
        if ($null -ne $Context['activeSegment']) {
            $active = $Context['activeTarget']
            if ([int]$active['pid'] -ne [int]$c['pid'] -or [int64]$active['handle'] -ne [int64]$c['handle'] -or [string]$active['sha256'] -cne [string]$c['sha256']) {
                if ([int]$active['pid'] -eq [int]$c['pid']) {
                    Set-OwnedHardStop -Context $Context -Reason 'identity_lost' -Detail 'active window handle or executable identity changed'
                    return
                }
                $oldProc = $null
                try { $oldProc = Get-Process -Id ([int]$active['pid']) -ErrorAction Stop } catch { }
                if ($null -ne $oldProc) {
                    $oldHandle = [int64]0
                    try { $oldHandle = [int64]$oldProc.MainWindowHandle } catch { }
                    if ($oldHandle -eq [int64]$active['handle']) {
                        Set-OwnedHardStop -Context $Context -Reason 'identity_ambiguous' -Detail 'the active approved window and another approved window are both visible'
                        return
                    }
                }
                $prevFrom = [string]$active['sha256']
                Stop-OwnedCaptureSegment -Context $Context
                $Context['activeTarget'] = $null
                if ($prevFrom -cne [string]$c['sha256']) { $Context['pendingReason'] = 'target_switched' }
                else { $Context['pendingReason'] = 'capture_restarted' }
                $Context['pendingFrom'] = $prevFrom
                [void](Start-OwnedCaptureSegment -Context $Context -Candidate $c)
                Add-OwnedSwitchDiscontinuity -Context $Context -Candidate $c
                return
            }
            $liveProc = $null
            try { $liveProc = Get-Process -Id ([int]$c['pid']) -ErrorAction Stop } catch { }
            if ($null -eq $liveProc) {
                Set-OwnedHardStop -Context $Context -Reason 'identity_lost' -Detail 'active approved process disappeared'
                return
            }
            $liveHandle = [int64]0
            try { $liveHandle = [int64]$liveProc.MainWindowHandle } catch { }
            if ($liveHandle -ne [int64]$c['handle']) {
                Set-OwnedHardStop -Context $Context -Reason 'identity_lost' -Detail 'active approved window handle closed or changed'
                return
            }
            try { $liveDigest = Get-OwnedVerifiedDigest -Path ([string]$c['path']) -MaxAgeMs 3000 }
            catch {
                Set-OwnedHardStop -Context $Context -Reason 'identity_lost' -Detail 'active approved executable became unreadable'
                return
            }
            if ($liveDigest -cne [string]$c['sha256']) {
                Set-OwnedHardStop -Context $Context -Reason 'identity_lost' -Detail 'active approved executable hash changed'
                return
            }
            $Context['activeTarget'] = $c
            return
        }
        $Context['activeTarget'] = $c
        if ($null -eq $Context['clock']) { $Context['clock'] = [Diagnostics.Stopwatch]::StartNew() }
        [void](Start-OwnedCaptureSegment -Context $Context -Candidate $c)
        Add-OwnedSwitchDiscontinuity -Context $Context -Candidate $c
        return
    }
    if ($status -eq 'none') {
        if ($null -ne $Context['activeSegment']) {
            $active = $Context['activeTarget']
            $prevFrom = ''
            if ($null -ne $active) { $prevFrom = [string]$active['sha256'] }
            Stop-OwnedCaptureSegment -Context $Context
            $Context['activeTarget'] = $null
            $Context['pendingReason'] = 'target_lost'
            $Context['pendingFrom'] = $prevFrom
            $Context['pendingSinceMs'] = [int64]$Context['monitorClock'].ElapsedMilliseconds
            return
        }
        if ([bool]$Context['finishOnTargetLost']) { return }
        if ([string]$Context['pendingReason'] -ne '' -and [int64]$Context['pendingSinceMs'] -gt 0) {
            if (($nowMs - [int64]$Context['pendingSinceMs']) -gt ([int64]$Context['graceMs'])) {
                if ([bool]$Context['awaitingFinal'] -and @($Context['segments']).Count -gt 0) {
                    $Context['finishOnTargetLost'] = $true
                    return
                }
                Set-OwnedHardStop -Context $Context -Reason ([string]$Context['pendingReason']) -Detail 'no approved application window appeared after the previous target was lost'
            }
        }
    }
}

function Get-OwnedClipMediaInfo {
    param([string]$Ffprobe, [string]$VideoPath)
    $probeJson = (& $Ffprobe -v error -select_streams v:0 -show_entries stream=codec_name,width,height -show_entries format=format_name,duration -of json $VideoPath) -join "`n"
    if ($LASTEXITCODE -ne 0) { throw 'ffprobe could not decode an app-window clip' }
    $probe = $probeJson | ConvertFrom-Json
    $streams = @($probe.streams)
    if ($streams.Count -lt 1) { throw 'app-window clip has no video stream' }
    $stream = $streams[0]
    if ([string]$probe.format.format_name -notmatch 'mp4') { throw 'app-window clip container is not MP4' }
    $durationSeconds = [double]::Parse([string]$probe.format.duration, [Globalization.NumberStyles]::Float, [Globalization.CultureInfo]::InvariantCulture)
    if ($durationSeconds -le 0) { throw 'app-window clip duration is missing' }
    return @{
        durationMs = [int64][Math]::Round($durationSeconds * 1000)
        width = [int]$stream.width
        height = [int]$stream.height
        codec = [string]$stream.codec_name
    }
}

function Get-OwnedClipSafeMediaInfo {
    param([string]$Ffprobe, [string]$VideoPath)
    try {
        if (-not (Test-Path -LiteralPath $VideoPath -PathType Leaf)) { return $null }
        $item = Get-Item -LiteralPath $VideoPath -ErrorAction Stop
        if ([int64]$item.Length -le 0) { return $null }
        return (Get-OwnedClipMediaInfo -Ffprobe $Ffprobe -VideoPath $VideoPath)
    }
    catch { return $null }
}

function Update-OwnedSegmentMediaInfo {
    param([hashtable]$Context, [hashtable]$Segment)
    if ($null -eq $Context -or $null -eq $Segment) { return }
    if ([int]$Segment['width'] -gt 0 -and [int]$Segment['height'] -gt 0) { return }
    $info = Get-OwnedClipSafeMediaInfo -Ffprobe ([string]$Context['ffprobe']) -VideoPath ([string]$Segment['path'])
    if ($null -eq $info) { return }
    $Segment['width'] = [int]$info['width']
    $Segment['height'] = [int]$info['height']
    if ([int64]$info['durationMs'] -gt 0 -and [int64]$Segment['durationMs'] -le 0) {
        $Segment['durationMs'] = [int64]$info['durationMs']
    }
}

function Convert-WallMsToClipMs {
    param([int64]$WallMs, [System.Collections.ArrayList]$Segments)
    $offset = [int64]0
    foreach ($segment in $Segments) {
        $wallStart = [int64]$segment['wallStartMs']
        $wallEnd = [int64]$segment['wallEndMs']
        $duration = [int64]$segment['durationMs']
        if ($WallMs -le $wallEnd) {
            $inside = $WallMs - $wallStart
            if ($inside -lt 0) { $inside = 0 }
            if ($inside -gt $duration) { $inside = $duration }
            return [int64]($offset + $inside)
        }
        $offset += $duration
    }
    if ($offset -gt 0) { return [int64]($offset - 1) }
    return [int64]0
}

function Write-OwnedWindowStopRecord {
    param([hashtable]$Context, [string]$Reason)
    try {
        $safeReason = [string]$Reason
        $safeReason = [regex]::Replace($safeReason, '[A-Za-z]:\\[^\s''"]+', '<path>')
        $safeReason = [regex]::Replace($safeReason, '(?<![A-Za-z0-9])/(?:[^\s''"]+/)+[^\s''"]*', '<path>')
        $safeReason = [regex]::Replace($safeReason, '[\x00-\x1F\x7F]', ' ')
        if ($safeReason.Length -gt 240) { $safeReason = $safeReason.Substring(0, 240) }
        $clips = New-Object System.Collections.ArrayList
        foreach ($segment in @($Context['segments'])) {
            Update-OwnedSegmentMediaInfo -Context $Context -Segment $segment
            $clip = [ordered]@{
                path = [string]$segment['relative']
                wall_start_ms = [int64]$segment['wallStartMs']
                wall_end_ms = [int64]$segment['wallEndMs']
                capture_backend = [string]$segment['backend']
                exit_code = [int]$segment['exitCode']
                incomplete = $true
            }
            if (-not [string]::IsNullOrWhiteSpace([string]$segment['finalize']) -and [string]$segment['finalize'] -ne 'running') { $clip['finalize'] = [string]$segment['finalize'] }
            if (-not [string]::IsNullOrWhiteSpace([string]$segment['failureStage'])) { $clip['failure_stage'] = [string]$segment['failureStage'] }
            if (-not [string]::IsNullOrWhiteSpace([string]$segment['failureClass'])) { $clip['failure_class'] = [string]$segment['failureClass'] }
            if ([int]$segment['width'] -gt 0 -and [int]$segment['height'] -gt 0) {
                $clip['width'] = [int]$segment['width']
                $clip['height'] = [int]$segment['height']
            }
            if ([int64]$segment['durationMs'] -gt 0) { $clip['duration_ms'] = [int64]$segment['durationMs'] }
            [void]$clips.Add($clip)
        }
        $discontinuities = New-Object System.Collections.ArrayList
        foreach ($item in @($Context['rawDiscontinuities'])) {
            $entry = [ordered]@{
                reason = [string]$item['reason']
                after_clip = [int]$item['after_clip']
                gap_ms = [int64]$item['gap_ms']
            }
            if (-not [string]::IsNullOrWhiteSpace([string]$item['from_sha256'])) { $entry['from_sha256'] = [string]$item['from_sha256'] }
            if (-not [string]::IsNullOrWhiteSpace([string]$item['to_sha256'])) { $entry['to_sha256'] = [string]$item['to_sha256'] }
            [void]$discontinuities.Add($entry)
        }
        $hardReason = ''
        if ($null -ne $Context['hardStop']) { $hardReason = [string]$Context['hardStop']['reason'] }
        $document = [ordered]@{
            schema_version = 'owned-window-stop/v1'
            kind = [string]$Context['kind']
            reason = $safeReason
            incomplete = $true
            hard_stop_reason = $hardReason
            capture_mode = $OwnedWindowCaptureMode
            clips = @($clips)
            discontinuities = @($discontinuities)
        }
        if ($null -ne $Context['failure']) { $document['failure'] = $Context['failure'] }
        $path = Join-Path $Context['outputPath'] ('owned-window-stop-' + $Context['kind'] + '-' + $Context['timestamp'] + '.json')
        [System.IO.File]::WriteAllText($path, ($document | ConvertTo-Json -Depth 10) + [Environment]::NewLine, (New-Object System.Text.UTF8Encoding($false)))
        Write-Host "Preserved app-only stop record: $path" -ForegroundColor Yellow
    }
    catch {
        Write-Host "Could not write the owned-window stop record: $($_.Exception.Message)" -ForegroundColor Yellow
    }
}

function Complete-OwnedWindowClips {
    param([hashtable]$Context)
    Stop-OwnedCaptureSegment -Context $Context
    $segments = @($Context['segments'])
    if ($segments.Count -lt 1) { throw 'no app-only clip was recorded' }
    if ($segments.Count -gt 24) { throw 'app-window recording exceeded the maximum clip count' }
    foreach ($segment in $segments) {
        if (-not (Test-Path -LiteralPath ([string]$segment['path']) -PathType Leaf)) {
            throw 'an app-window clip file is missing after recording'
        }
        $info = Get-OwnedClipMediaInfo -Ffprobe ([string]$Context['ffprobe']) -VideoPath ([string]$segment['path'])
        $segment['durationMs'] = [int64]$info['durationMs']
        $segment['width'] = [int]$info['width']
        $segment['height'] = [int]$info['height']
        if ([string]::IsNullOrWhiteSpace([string]$info['codec'])) { throw 'app-window clip codec is missing' }
        if (-not (Test-UsefulFrames -Ffmpeg ([string]$Context['ffmpeg']) -VideoPath ([string]$segment['path']))) {
            throw ("app-window clip {0} has no useful application frames (black or empty); refusing black evidence" -f [int]$segment['index'])
        }
    }
    $videoPath = [string]$Context['videoPath']
    if ($segments.Count -eq 1) {
        if (Test-Path -LiteralPath $videoPath) { Remove-Item -LiteralPath $videoPath -Force }
        Move-Item -LiteralPath ([string]$segments[0]['path']) -Destination $videoPath
        $segments[0]['path'] = $videoPath
        $segments[0]['relative'] = [string]$Context['videoRelative']
    }
    else {
        $targetW = 0
        $targetH = 0
        foreach ($segment in $segments) {
            if ([int]$segment['width'] -gt $targetW) { $targetW = [int]$segment['width'] }
            if ([int]$segment['height'] -gt $targetH) { $targetH = [int]$segment['height'] }
        }
        if (($targetW % 2) -ne 0) { $targetW++ }
        if (($targetH % 2) -ne 0) { $targetH++ }
        $parts = New-Object System.Collections.ArrayList
        $inputs = New-Object System.Collections.ArrayList
        for ($i = 0; $i -lt $segments.Count; $i++) {
            [void]$parts.Add(('[{0}:v]scale={1}:{2}:force_original_aspect_ratio=decrease,pad={1}:{2}:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1[v{0}]' -f $i, $targetW, $targetH))
            [void]$inputs.Add(('[v{0}]' -f $i))
        }
        [void]$parts.Add(('{0}concat=n={1}:v=1:a=0[vout]' -f (($inputs -join '')), $segments.Count))
        $filter = $parts -join ';'
        $tempPath = Join-Path $Context['outputPath'] ('recordings/.concat-' + $Context['timestamp'] + '.mp4')
        $concatArgs = @('-hide_banner', '-loglevel', 'error', '-y')
        foreach ($segment in $segments) { $concatArgs += @('-i', [string]$segment['path']) }
        $concatArgs += @('-filter_complex', $filter, '-map', '[vout]', '-an', '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', $tempPath)
        $concatOut = & ([string]$Context['ffmpeg']) @concatArgs 2>&1
        $concatExit = [int]$LASTEXITCODE
        if ($concatExit -ne 0 -or -not (Test-Path -LiteralPath $tempPath -PathType Leaf)) {
            if (Test-Path -LiteralPath $tempPath -PathType Leaf) { Remove-Item -LiteralPath $tempPath -Force -ErrorAction SilentlyContinue }
            $failureClass = Get-SanitizedCaptureFailureClass -Text ([string]($concatOut -join ' '))
            Set-OwnedFailureDiagnostic -Context $Context -Stage 'assembly' -FailureClass $failureClass -ExitCode $concatExit
            throw ("could not assemble app-only clips (stage=assembly, class={0}, exit={1})" -f $failureClass, $concatExit)
        }
        if (Test-Path -LiteralPath $videoPath) { Remove-Item -LiteralPath $videoPath -Force }
        Move-Item -LiteralPath $tempPath -Destination $videoPath
    }
    $finalInfo = Get-OwnedClipMediaInfo -Ffprobe ([string]$Context['ffprobe']) -VideoPath $videoPath
    $finalDurationMs = [int64]$finalInfo['durationMs']
    $markersOut = New-Object System.Collections.ArrayList
    $lastMarker = [int64]-1
    $markerIndex = 0
    foreach ($marker in @($Context['phaseMarkers'])) {
        $mapped = [int64]0
        if ($markerIndex -gt 0) {
            $mapped = Convert-WallMsToClipMs -WallMs ([int64]$marker['wall_ms']) -Segments ($Context['segments'])
        }
        if ($mapped -le $lastMarker) { $mapped = $lastMarker + 1 }
        if ($mapped -ge $finalDurationMs) { $mapped = $finalDurationMs - 1 }
        if ($mapped -le $lastMarker) { $mapped = $lastMarker + 1 }
        if ($mapped -ge $finalDurationMs) { throw 'phase markers do not fit on the app-only clip timeline' }
        [void]$markersOut.Add([ordered]@{ id = [string]$marker['id']; label = [string]$marker['label']; started_ms = [int64]$mapped })
        $lastMarker = [int64]$mapped
        $markerIndex++
    }
    $discontinuitiesOut = New-Object System.Collections.ArrayList
    $cumulative = [int64]0
    $lastDiscontinuity = [int64]-1
    $orderedRaw = @($Context['rawDiscontinuities'] | Sort-Object { [int]($_['after_clip']) })
    foreach ($item in $orderedRaw) {
        if ($item.ContainsKey('terminal')) { continue }
        $afterClip = [int]$item['after_clip']
        if ($afterClip -lt 1) { $afterClip = 1 }
        if ($afterClip -gt $segments.Count - 1) { $afterClip = $segments.Count - 1 }
        $cumulative = [int64]0
        for ($i = 0; $i -lt $afterClip; $i++) { $cumulative += [int64]$segments[$i]['durationMs'] }
        $at = $cumulative
        if ($at -le $lastDiscontinuity) { $at = $lastDiscontinuity + 1 }
        if ($at -ge $finalDurationMs) { $at = $finalDurationMs - 1 }
        if ($at -le 0 -or $at -le $lastDiscontinuity) { throw 'discontinuity markers do not fit on the app-only clip timeline' }
        $entry = [ordered]@{
            at_ms = [int64]$at
            gap_ms = [int64]$item['gap_ms']
            reason = [string]$item['reason']
        }
        if (-not [string]::IsNullOrWhiteSpace([string]$item['from_sha256'])) { $entry['from_sha256'] = [string]$item['from_sha256'] }
        if (-not [string]::IsNullOrWhiteSpace([string]$item['to_sha256'])) { $entry['to_sha256'] = [string]$item['to_sha256'] }
        [void]$discontinuitiesOut.Add($entry)
        $lastDiscontinuity = [int64]$at
    }
    return @{
        phaseMarkers = $markersOut
        clipCount = [int]$segments.Count
        discontinuities = $discontinuitiesOut
    }
}

function Wait-ForOwnedPhase {
    param([hashtable]$Context, [string]$Prompt)
    Write-Host $Prompt -ForegroundColor Cyan
    while ($true) {
        if ($Context['monitorClock'].Elapsed.TotalSeconds -gt [double]$Context['maxSeconds']) {
            throw "Maximum recording time of $($Context['maxSeconds']) seconds exceeded"
        }
        Update-OwnedCaptureState -Context $Context
        if ([bool]$Context['finishOnTargetLost']) { return }
        if ($null -ne $Context['hardStop']) {
            throw ("owned-window recording stopped ({0}): {1}" -f $Context['hardStop']['reason'], $Context['hardStop']['detail'])
        }
        if ([Console]::KeyAvailable) {
            $key = [Console]::ReadKey($true)
            if ($key.Key -eq [ConsoleKey]::Enter) { return }
            if ($key.Key -eq [ConsoleKey]::Escape -or ($key.Key -eq [ConsoleKey]::C -and (($key.Modifiers -band [ConsoleModifiers]::Control) -ne 0))) {
                throw 'Recording cancelled by operator'
            }
        }
        Start-Sleep -Milliseconds 100
    }
}

function Invoke-OwnedWindowRecording {
    param([hashtable]$Context)
    try {
        Write-Host 'Waiting for exactly one approved application window; only the approved window can be captured.' -ForegroundColor Green
        while ($null -eq $Context['activeSegment']) {
            if ($Context['monitorClock'].Elapsed.TotalSeconds -gt [double]$Context['maxSeconds']) {
                throw "Maximum recording time of $($Context['maxSeconds']) seconds exceeded before an approved window appeared"
            }
            Update-OwnedCaptureState -Context $Context
            if ($null -ne $Context['hardStop']) {
                throw ("owned-window recording stopped ({0}): {1}" -f $Context['hardStop']['reason'], $Context['hardStop']['detail'])
            }
            if ([Console]::KeyAvailable) {
                $key = [Console]::ReadKey($true)
                if ($key.Key -eq [ConsoleKey]::Escape -or ($key.Key -eq [ConsoleKey]::C -and (($key.Modifiers -band [ConsoleModifiers]::Control) -ne 0))) {
                    throw 'Recording cancelled by operator'
                }
            }
            if ($null -eq $Context['activeSegment']) { Start-Sleep -Milliseconds 100 }
        }
        $phases = @($Context['phases'])
        [void]$Context['phaseMarkers'].Add(@{ id = [string]$phases[0]['id']; label = [string]$phases[0]['label']; wall_ms = [int64]0 })
        for ($index = 1; $index -lt $phases.Count; $index++) {
            $phase = $phases[$index]
            Wait-ForOwnedPhase -Context $Context -Prompt "Press Enter when you begin the next phase '$($phase['id'])' ($($phase['label']))."
            $wall = [int64]0
            if ($null -ne $Context['clock']) { $wall = [int64]$Context['clock'].ElapsedMilliseconds }
            [void]$Context['phaseMarkers'].Add(@{ id = [string]$phase['id']; label = [string]$phase['label']; wall_ms = $wall })
        }
        $Context['awaitingFinal'] = $true
        Wait-ForOwnedPhase -Context $Context -Prompt 'Press Enter to finish the recording and run media verification.'
        $Context['awaitingFinal'] = $false
        Update-OwnedCaptureState -Context $Context
        if ($null -ne $Context['hardStop']) {
            throw ("owned-window recording stopped ({0}): {1}" -f $Context['hardStop']['reason'], $Context['hardStop']['detail'])
        }
        return (Complete-OwnedWindowClips -Context $Context)
    }
    catch {
        if ($null -ne $Context['activeSegment']) { Stop-OwnedCaptureSegment -Context $Context }
        Set-OwnedFailureDiagnostic -Context $Context -Stage 'terminal' -FailureClass 'recording_incomplete' -ExitCode -1
        Write-OwnedWindowStopRecord -Context $Context -Reason $_.Exception.Message
        throw
    }
}

# ===== Validate inputs and Windows guest prerequisites =====
Assert-Identifier -Value $Scenario -Name 'Scenario' -MaxLength 64
Assert-Identifier -Value $SyntheticProfile -Name 'SyntheticProfile' -MaxLength 64
Assert-SafeText -Value $ReleaseId -Name 'ReleaseId' -MaxLength 120
Assert-SafeText -Value $ReleaseVersion -Name 'ReleaseVersion' -MaxLength 80
if ($Kind -eq 'update') {
    if ([string]::IsNullOrWhiteSpace($PriorVersion)) { Stop-WithReason 'update recordings require -PriorVersion distinct from -ReleaseVersion' }
    Assert-SafeText -Value $PriorVersion -Name 'PriorVersion' -MaxLength 80
    if ($PriorVersion -eq $ReleaseVersion) { Stop-WithReason 'PriorVersion must be distinct from ReleaseVersion' }
}
elseif (-not [string]::IsNullOrWhiteSpace($PriorVersion)) {
    Stop-WithReason 'only update recordings may carry -PriorVersion'
}
if ([string]::IsNullOrWhiteSpace($GuestSubject) -ne [string]::IsNullOrWhiteSpace($GuestCaseDigest)) {
    Stop-WithReason 'GuestSubject and GuestCaseDigest must be supplied together or omitted together'
}
if (-not [string]::IsNullOrWhiteSpace($GuestSubject)) {
    Assert-Identifier -Value $GuestSubject -Name 'GuestSubject' -MaxLength 64
}
if (-not [string]::IsNullOrWhiteSpace($GuestCaseDigest) -and $GuestCaseDigest -notmatch '^sha256:[a-f0-9]{64}$') {
    Stop-WithReason 'GuestCaseDigest must be sha256:<64 lowercase hex>'
}
if ($Fps -lt 5 -or $Fps -gt 30) { Stop-WithReason 'Fps must be between 5 and 30' }
if ($MaxSeconds -lt 10 -or $MaxSeconds -gt 7200) { Stop-WithReason 'MaxSeconds must be between 10 and 7200' }
if ($OwnedWindowOnly -and [string]::IsNullOrWhiteSpace($WindowIdentityPath)) {
    Stop-WithReason '-OwnedWindowOnly requires -WindowIdentityPath pointing to owned-window-targets/v1 JSON'
}
if (-not $OwnedWindowOnly -and -not [string]::IsNullOrWhiteSpace($WindowIdentityPath)) {
    Stop-WithReason '-WindowIdentityPath is only accepted together with -OwnedWindowOnly'
}
if (-not $OwnedWindowOnly -and ($CaptureBackend -cne 'auto' -or $InstallerGdigrabHwnd)) {
    Stop-WithReason '-CaptureBackend and -InstallerGdigrabHwnd are only accepted together with -OwnedWindowOnly'
}
if ($InstallerGdigrabHwnd -and $Kind -ne 'install') {
    Stop-WithReason '-InstallerGdigrabHwnd is only accepted for install recordings'
}
if ([string]::IsNullOrWhiteSpace($HostKind)) {
    if ($OwnedWindowOnly) { $HostKind = $HostKindOwnerLaptop }
    else { $HostKind = $HostKindDisposableLab }
}
if ($HostKind -cne $HostKindDisposableLab -and $HostKind -cne $HostKindOwnerLaptop) {
    Stop-WithReason 'HostKind must be disposable_lab or owner_laptop'
}
if ($HostKind -ceq $HostKindOwnerLaptop -and -not $OwnedWindowOnly) {
    Stop-WithReason 'owner_laptop recordings require -OwnedWindowOnly and -WindowIdentityPath'
}
if ($HostKind -ceq $HostKindOwnerLaptop -and ([string]::IsNullOrWhiteSpace($GuestSubject) -or [string]::IsNullOrWhiteSpace($GuestCaseDigest))) {
    Stop-WithReason 'owner_laptop recordings require -GuestSubject and -GuestCaseDigest case binding'
}
# The guest CLI supplies a single argument across the native -File boundary.
# Interactive PowerShell callers can still pass a normal array to -Witness.
if ($PSBoundParameters.ContainsKey('WitnessList')) {
    if ($PSBoundParameters.ContainsKey('Witness') -or [string]::IsNullOrWhiteSpace($WitnessList)) {
        Stop-WithReason 'supply either -WitnessList or -Witness'
    }
    $Witness = $WitnessList.Split([char]'|')
}
$allowPendingOwnerInstall = ($OwnedWindowOnly -and $HostKind -ceq $HostKindOwnerLaptop -and $Kind -eq 'install')
if ($allowPendingOwnerInstall) {
    # The first frame shows the verified installer. Downloading occurs outside
    # the approved windows and is attested by the artifact digest separately.
    $Phases.install[0].label = 'Downloaded installer verified before capture'
}

if ($env:OS -ne 'Windows_NT') { Stop-WithReason 'this recorder runs only on Windows 11 x64' }
if (-not [Environment]::Is64BitOperatingSystem -or $env:PROCESSOR_ARCHITECTURE -ne 'AMD64') {
    Stop-WithReason 'a 64-bit x64 Windows guest and 64-bit PowerShell are required'
}
$recorderSessionId = [int](Get-Process -Id $PID).SessionId
if (-not [Environment]::UserInteractive -or $recorderSessionId -eq 0) {
    Stop-WithReason 'an interactive user desktop session is required'
}
Assert-DisplayAvailable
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
if (-not ((& $ffmpeg -hide_banner -encoders 2>&1 | Out-String) -match 'libx264')) {
    Stop-WithReason 'ffmpeg must include the libx264 encoder'
}
$ownedTargets = New-Object System.Collections.ArrayList
$ownedCapabilities = $null
if ($OwnedWindowOnly) {
    $ownedCapabilities = Assert-OwnedWindowFfmpegCapability -Ffmpeg $ffmpeg -RequestedBackend $CaptureBackend -NeedInstallerGdigrab ([bool]$InstallerGdigrabHwnd)
    $ownedTargets = Read-OwnedWindowTargets -Path $WindowIdentityPath -AllowFutureApplication $allowPendingOwnerInstall
    $blockedBeforeConsent = Get-OwnedBlockedReason -SessionId $recorderSessionId
    if ($blockedBeforeConsent -ne '') {
        Stop-WithReason "owned-window capture refused: $blockedBeforeConsent detected before consent; no files were captured"
    }
}
else {
    if (-not ((& $ffmpeg -hide_banner -devices 2>&1 | Out-String) -match 'gdigrab')) {
        Stop-WithReason 'ffmpeg must include the Windows gdigrab input device'
    }
}

$roles = Read-WitnessMap -Items $Witness -AllowPendingOwnerInstall $allowPendingOwnerInstall
$releaseDigest = Add-ReleaseArtifactWitness -Roles $roles -Path $ReleaseArtifact -RecordingKind $Kind
Assert-WitnessContract -Roles $roles -RecordingKind $Kind -ReleaseDigest $releaseDigest -AllowPendingOwnerInstall $allowPendingOwnerInstall
Assert-OwnerInstallPinnedIdentity -Roles $roles -Targets $ownedTargets -ReleaseDigest $releaseDigest
$installerCapturePath = ''
if ($InstallerGdigrabHwnd) {
    if (-not $roles.ContainsKey('installer') -or $roles['installer'].state -ne 'present') {
        Stop-WithReason '-InstallerGdigrabHwnd requires the verified installer witness'
    }
    $installerCapturePath = [string]$roles['installer'].path
    $installerMatched = $false
    foreach ($target in $ownedTargets) {
        if ($target['exists'] -and [string]$target['path'] -ieq $installerCapturePath -and [string]$target['sha256'] -ceq [string]$roles['installer'].sha256) {
            $installerMatched = $true
        }
    }
    if (-not $installerMatched) {
        Stop-WithReason '-InstallerGdigrabHwnd requires the installer witness path and sha256 to match an approved existing window target'
    }
}

# ===== Resolve pack identity without overwriting an existing run =====
$outputPath = [System.IO.Path]::GetFullPath($OutputDirectory)
$manifestPath = Join-Path $outputPath 'evidence.json'
$existingManifest = $null
function Test-HasProperty {
    param($Object, [string]$Name)
    if ($null -eq $Object) { return $false }
    return @($Object.PSObject.Properties.Name) -contains $Name
}

function Assert-ExistingManifest {
    param($Manifest)
    foreach ($field in @('schema_version', 'run_id', 'scenario', 'synthetic_profile', 'consent', 'os', 'target', 'producer', 'recordings')) {
        if (-not (Test-HasProperty -Object $Manifest -Name $field)) {
            Stop-WithReason "existing evidence.json is missing required field '$field'"
        }
    }
    if ([string]$Manifest.schema_version -ne $SchemaVersion) {
        Stop-WithReason 'existing evidence.json has an unsupported schema'
    }
    if ([string]$Manifest.scenario -ne $Scenario -or [string]$Manifest.synthetic_profile -ne $SyntheticProfile -or [string]$Manifest.target -ne 'windows-x64') {
        Stop-WithReason 'existing evidence.json belongs to another scenario, profile or target'
    }
    Assert-Identifier -Value ([string]$Manifest.run_id) -Name 'existing run_id' -MaxLength 64 -MinLength 3
    $osManifest = $Manifest.os
    foreach ($osField in @('family', 'version', 'build', 'architecture', 'edition')) {
        if (-not (Test-HasProperty -Object $osManifest -Name $osField) -or [string]$osManifest.$osField -ne [string]$osInfo[$osField]) {
            Stop-WithReason "existing evidence.json OS identity '$osField' does not match this guest"
        }
    }
    $manifestDisplay = ''
    if (Test-HasProperty -Object $osManifest -Name 'display_version') { $manifestDisplay = [string]$osManifest.display_version }
    $currentDisplay = ''
    if ($osInfo.Contains('display_version')) { $currentDisplay = [string]$osInfo['display_version'] }
    if ($manifestDisplay -ne $currentDisplay) {
        Stop-WithReason 'existing evidence.json Windows display version does not match this guest'
    }
    $consent = $Manifest.consent
    foreach ($consentField in @('opt_in', 'synthetic_profile_acknowledged', 'no_secrets_attested', 'interactive_session_attested', 'no_elevation_attested')) {
        if (-not (Test-HasProperty -Object $consent -Name $consentField) -or $consent.$consentField -ne $true) {
            Stop-WithReason "existing evidence.json consent attestation '$consentField' is missing or false"
        }
    }
    if (-not (Test-HasProperty -Object $Manifest.producer -Name 'tool') -or [string]$Manifest.producer.tool -ne 'vrooli-windows-lifecycle-recorder') {
        Stop-WithReason 'existing evidence.json producer tool is not this recorder'
    }
    $existingHasBinding = ((Test-HasProperty -Object $Manifest -Name 'subject') -and -not [string]::IsNullOrWhiteSpace([string]$Manifest.subject)) -or
        ((Test-HasProperty -Object $Manifest -Name 'case_sha256') -and -not [string]::IsNullOrWhiteSpace([string]$Manifest.case_sha256))
    $currentHasBinding = (-not [string]::IsNullOrWhiteSpace($GuestSubject)) -or (-not [string]::IsNullOrWhiteSpace($GuestCaseDigest))
    if ($existingHasBinding -or $currentHasBinding) {
        if (-not ((Test-HasProperty -Object $Manifest -Name 'subject') -and (Test-HasProperty -Object $Manifest -Name 'case_sha256'))) {
            Stop-WithReason 'existing evidence.json mixes bound and unbound guest identity fields'
        }
        if ([string]$Manifest.subject -ne $GuestSubject -or [string]$Manifest.case_sha256 -ne $GuestCaseDigest) {
            Stop-WithReason 'existing evidence.json guest subject or case digest does not match this run'
        }
    }
    $existingHostKind = ''
    if (Test-HasProperty -Object $Manifest -Name 'host_kind') { $existingHostKind = [string]$Manifest.host_kind }
    if ($existingHostKind -ne '' -and $existingHostKind -cne $HostKind) {
        Stop-WithReason 'existing evidence.json host_kind does not match this run'
    }
    $oldRecordings = @($Manifest.recordings)
    if ($oldRecordings.Count -ge 16) {
        Stop-WithReason 'existing evidence.json already contains the maximum 16 recordings'
    }
    $oldIds = @{}
    $oldPaths = @{}
    foreach ($oldRecording in $oldRecordings) {
        foreach ($field in @('id', 'kind', 'path', 'sha256', 'bytes', 'duration_ms', 'width', 'height', 'fps', 'continuous', 'marker_time_basis', 'release', 'phases', 'artifacts')) {
            if (-not (Test-HasProperty -Object $oldRecording -Name $field)) {
                Stop-WithReason "existing evidence.json recording is missing required field '$field'"
            }
        }
        if ($oldIds.ContainsKey([string]$oldRecording.id)) { Stop-WithReason "existing evidence.json has a duplicate recording id '$($oldRecording.id)'" }
        if ($oldPaths.ContainsKey([string]$oldRecording.path)) { Stop-WithReason "existing evidence.json has a duplicate recording path '$($oldRecording.path)'" }
        $oldIds[[string]$oldRecording.id] = $true
        $oldPaths[[string]$oldRecording.path] = $true
        if ([string]$oldRecording.kind -eq $Kind) {
            Stop-WithReason "evidence.json already contains a '$Kind' recording; use a new output directory for another run"
        }
        $oldCaptureMode = ''
        if (Test-HasProperty -Object $oldRecording -Name 'capture_mode') { $oldCaptureMode = [string]$oldRecording.capture_mode }
        if ($OwnedWindowOnly) {
            if ($oldCaptureMode -ne $OwnedWindowCaptureMode) {
                Stop-WithReason 'existing evidence.json uses display capture; refusing to mix it with owned-window capture'
            }
        }
        elseif ($oldCaptureMode -ne '') {
            Stop-WithReason 'existing evidence.json uses a non-default capture mode; refusing to mix capture modes'
        }
        if (-not (Test-HasProperty -Object $oldRecording.release -Name 'id') -or -not (Test-HasProperty -Object $oldRecording.release -Name 'version')) {
            Stop-WithReason 'existing evidence.json recording release identity is incomplete'
        }
    }
}

if (Test-Path -LiteralPath $manifestPath -PathType Leaf) {
    $existingManifest = Get-Content -Raw -LiteralPath $manifestPath | ConvertFrom-Json
    Assert-ExistingManifest -Manifest $existingManifest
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
        release = [ordered]@{ id = $ReleaseId; version = $ReleaseVersion; artifact_sha256 = $releaseDigest; prior_version = $PriorVersion }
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
    $preview['host_kind'] = $HostKind
    if ($OwnedWindowOnly) {
        $preview['capture_mode'] = $OwnedWindowCaptureMode
        $preview['capture_backend'] = [string]$ownedCapabilities['preferredBackend']
        if ($InstallerGdigrabHwnd) { $preview['installer_capture_backend'] = $OwnedWindowBackendGdigrab }
        $preview['owned_window_target_count'] = [int]$ownedTargets.Count
    }
    $preview | ConvertTo-Json -Depth 8
    return
}

if (-not $OptIn) {
    Stop-WithReason 'explicit -OptIn and the interactive RECORD confirmation are required; nothing was captured'
}

# ===== Explicit disclosure and interactive confirmation =====
Write-Host ''
Write-Host 'Vrooli private Windows lifecycle evidence recorder' -ForegroundColor Yellow
if ($OwnedWindowOnly) {
    Write-Host "This mode records ONLY approved application windows as MP4 video (no audio)."
    Write-Host "Approved executable targets: $($ownedTargets.Count) (matched by exact local path and SHA-256)."
    foreach ($approvedTarget in $ownedTargets) {
        Write-Host ("  - {0} ({1})" -f $approvedTarget['name'], $approvedTarget['sha256'])
    }
    Write-Host 'It never records the desktop, whole display, taskbar, notifications, unrelated applications or a browser.'
    Write-Host 'Unrelated files and applications on this machine are outside capture and must stay untouched.'
    Write-Host 'Use only the verified Vrooli installation; do not show non-Vrooli data, secrets or credentials.'
    Write-Host 'Do not accept UAC, license, consent or elevation prompts on the script''s behalf; the script stops on any security dialog or lock.'
    Write-Host 'The script never controls the mouse/keyboard, captures audio, or uses remote input. You perform every step.'
    Write-Host 'The recording starts after confirmation and continues until you finish the phase prompts.'
}
else {
    Write-Host "This will record the ENTIRE primary display and mouse pointer as an MP4 video (no audio)."
    Write-Host "Guest profile label: $SyntheticProfile | Target: Windows 11 x64"
    Write-Host 'Use only a disposable Windows 11 x64 guest with a synthetic profile.'
    Write-Host 'Close notifications, password managers, email and any real account before recording.'
    Write-Host 'Do not show secrets or credentials. Do not run an elevated installer or accept UAC.'
    Write-Host 'The script never controls the mouse/keyboard or another computer. You perform every step.'
    Write-Host 'The recording starts after confirmation and continues until you finish the phase prompts.'
}
Write-Host "Scenario: $Scenario | Release: $ReleaseId $ReleaseVersion | Kind: $Kind"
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
if ($null -ne $existingManifest) {
    foreach ($oldRecording in @($existingManifest.recordings)) {
        if ([string]$oldRecording.id -eq $recordingId -or [string]$oldRecording.path -eq $videoRelative) {
            Stop-WithReason 'new recording identity duplicates an existing evidence.json recording; refusing to mix identities'
        }
    }
}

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
$ownedContext = $null
$ownedResult = $null
$ownedClipCount = 0
$ownedDiscontinuities = @()

try {
    [Console]::TreatControlCAsInput = $true
    $treatControlC = $true
    if ($OwnedWindowOnly) {
        $ownedContext = @{
            kind = $Kind
            timestamp = $timestamp
            outputPath = $outputPath
            videoPath = $videoPath
            videoRelative = $videoRelative
            ffmpeg = $ffmpeg
            ffprobe = $ffprobe
            fps = $Fps
            preferredBackend = [string]$ownedCapabilities['preferredBackend']
            gfxcaptureSupported = [bool]$ownedCapabilities['gfxcaptureSupported']
            gdigrabSupported = [bool]$ownedCapabilities['gdigrabSupported']
            installerGdigrab = [bool]$InstallerGdigrabHwnd
            installerPath = $installerCapturePath
            targets = $ownedTargets
            sessionId = $recorderSessionId
            phases = @($Phases[$Kind])
            maxSeconds = $MaxSeconds
            graceMs = [int64]($OwnedWindowSwitchGraceSeconds * 1000)
            clock = $null
            monitorClock = [Diagnostics.Stopwatch]::StartNew()
            segments = New-Object System.Collections.ArrayList
            rawDiscontinuities = New-Object System.Collections.ArrayList
            phaseMarkers = New-Object System.Collections.ArrayList
            activeSegment = $null
            activeTarget = $null
            pendingReason = ''
            pendingFrom = ''
            pendingSinceMs = [int64]0
            hardStop = $null
            failure = $null
            captureRestarts = 0
            awaitingFinal = $false
            finishOnTargetLost = $false
            segmentCounter = 0
            lastCandidate = $null
            lastScanMs = [int64]-100000
        }
        $ownedResult = Invoke-OwnedWindowRecording -Context $ownedContext
        $phaseMarkers = $ownedResult['phaseMarkers']
        $ownedClipCount = [int]$ownedResult['clipCount']
        $ownedDiscontinuities = @($ownedResult['discontinuities'])
    }
    else {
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
}
catch {
    $recordingError = $_
}
finally {
    $stopwatch.Stop()
    if ($treatControlC) {
        try { [Console]::TreatControlCAsInput = $false } catch { }
    }
    if ($null -ne $ownedContext -and $null -ne $ownedContext['activeSegment']) {
        Stop-OwnedCaptureSegment -Context $ownedContext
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
    if ($OwnedWindowOnly) {
        Write-Host 'Preserving app-only clips and stop record; evidence.json was not modified.' -ForegroundColor Yellow
        if ($null -ne $ownedContext) {
            foreach ($clip in @($ownedContext['segments'])) {
                if (Test-Path -LiteralPath ([string]$clip['path']) -PathType Leaf) {
                    Write-Host "Preserved clip: $($clip['path'])"
                }
            }
        }
    }
    elseif (Test-Path -LiteralPath $videoPath -PathType Leaf) {
        Remove-Item -LiteralPath $videoPath -Force -ErrorAction SilentlyContinue
    }
    throw $recordingError
}
if (-not $OwnedWindowOnly) {
    if ($null -eq $processor) {
        Stop-WithReason 'recording process did not start'
    }
    if ($processor.ExitCode -ne 0 -and -not (Test-Path -LiteralPath $videoPath -PathType Leaf)) {
        $ffError = ''
        if ($null -ne $stderrTask) { $ffError = [string]$stderrTask.Result }
        if ($ffError.Length -gt 500) { $ffError = $ffError.Substring(0, 500) }
        Stop-WithReason "ffmpeg failed to finalize the recording: $ffError"
    }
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
    Resolve-OwnerInstallCompletionWitnesses -Roles $roles -Targets $ownedTargets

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
    if ($Kind -eq 'update') {
        $releaseObject['prior_version'] = $PriorVersion
    }
    if (-not [string]::IsNullOrWhiteSpace($releaseDigest)) {
        $releaseObject['artifact_sha256'] = $releaseDigest
    }
    $recordingContinuous = $true
    $recordingMarkerBasis = $MarkerTimeBasis
    if ($OwnedWindowOnly) {
        $recordingMarkerBasis = $OwnedWindowMarkerTimeBasis
        $recordingContinuous = (([int]$ownedClipCount -eq 1) -and (@($ownedDiscontinuities).Count -eq 0))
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
        continuous = $recordingContinuous
        marker_time_basis = $recordingMarkerBasis
        release = $releaseObject
        phases = @($phaseArray)
        artifacts = @($artifactArray)
    }
    if ($OwnedWindowOnly) {
        $recording['capture_mode'] = $OwnedWindowCaptureMode
        $recording['clip_count'] = [int]$ownedClipCount
        if (@($ownedDiscontinuities).Count -gt 0) {
            $recording['discontinuities'] = @($ownedDiscontinuities)
        }
    }

    $recordings = @()
    if ($null -ne $existingManifest) {
        $recordings = @($existingManifest.recordings)
    }
    $recordings = @($recordings) + @($recording)
    $pack = [ordered]@{
        schema_version = $SchemaVersion
        host_kind = $HostKind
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
    if (-not [string]::IsNullOrWhiteSpace($GuestSubject)) {
        $pack['subject'] = $GuestSubject
        $pack['case_sha256'] = $GuestCaseDigest
    }
    $json = $pack | ConvertTo-Json -Depth 12
    $tempManifest = Join-Path $outputPath ('evidence.json.tmp-' + [Guid]::NewGuid().ToString('N'))
    [System.IO.File]::WriteAllText($tempManifest, $json + [Environment]::NewLine, (New-Object System.Text.UTF8Encoding($false)))
    Move-Item -LiteralPath $tempManifest -Destination $manifestPath -Force
    $manifestCommitted = $true
}
catch {
    if ($OwnedWindowOnly) {
        if ($null -ne $ownedContext) {
            Write-OwnedWindowStopRecord -Context $ownedContext -Reason $_.Exception.Message
        }
        Write-Host 'Verification failed; preserving app-only clip files and raw segments for inspection.' -ForegroundColor Yellow
    }
    elseif (Test-Path -LiteralPath $videoPath -PathType Leaf) {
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
    $zipItems = New-Object System.Collections.ArrayList
    [void]$zipItems.Add($manifestPath)
    foreach ($manifestRecording in @($pack['recordings'])) {
        $relativePath = ([string]$manifestRecording['path']).Replace('/', '\')
        $recordingFilePath = Join-Path $outputPath $relativePath
        if (-not (Test-Path -LiteralPath $recordingFilePath -PathType Leaf)) {
            throw "referenced recording is missing from the pack: $relativePath"
        }
        [void]$zipItems.Add($recordingFilePath)
    }
    Compress-Archive -LiteralPath @($zipItems) -DestinationPath $zipPath -CompressionLevel Optimal -Force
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
