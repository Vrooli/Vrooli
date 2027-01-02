param(
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$BootstrapArgs
)

# Native Windows launcher for `vrooli node join`. The shared Go engine owns
# setup, pairing, Task Scheduler service install, install record, and ONLINE
# verification. This script only locates an explicit prebuilt CLI or the
# signed release CLI, installs that CLI from the authenticated release when
# absent, and delegates with the untouched arguments.
$ErrorActionPreference = 'Stop'
$MarkerVersion = 1

function Write-Log([string]$Message) {
    [Console]::Error.WriteLine($Message)
}

function Invoke-DownloadWithRetry([string]$Uri, [string]$OutFile) {
    $lastError = $null
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        try {
            Invoke-WebRequest -UseBasicParsing -Uri $Uri -OutFile $OutFile
            return
        }
        catch {
            $lastError = $_
            if ($attempt -lt 3) { Start-Sleep -Seconds $attempt }
        }
    }
    throw $lastError
}

function Write-Marker([string]$Event, [string]$Step = '', [string]$Detail = '') {
    $line = "VBOOTSTRAP v=$MarkerVersion event=$Event"
    if ($Step) { $line += " step=$Step" }
    if ($Detail) {
        $safe = $Detail.Replace('"', "'").Replace("`r", ' ').Replace("`n", ' ')
        $line += (' detail="' + $safe + '"')
    }
    Write-Output $line
}

function Stop-Acquisition([string]$Step, [int]$Code, [string]$Detail) {
    Write-Marker 'run-start' '' 'vrooli-bridge node bootstrap'
    if ($Step) {
        Write-Marker 'step-start' $Step ''
        Write-Marker 'step-fail' $Step $Detail
    }
    Write-Marker 'run-fail' '' $Detail
    Write-Log "    FAIL: ${Step}: ${Detail}"
    exit $Code
}

function Import-PairingCodeFromStdin {
    # The remote onboarding transport writes the pairing code as the first stdin
    # line; export it so the shared engine never receives it on argv. An explicit
    # environment code already wins and leaves stdin untouched for the engine.
    if (-not $env:BRIDGE_PAIRING_CODE -and [Console]::IsInputRedirected) {
        $line = [Console]::In.ReadLine()
        if ($null -ne $line -and $line.Length -gt 0) { $env:BRIDGE_PAIRING_CODE = $line }
    }
}

function Show-Usage([switch]$ToError) {
    $text = @'
Usage: bootstrap.ps1 --control-plane-url URL [options]

Thin launcher for `vrooli node join`. It uses an explicit --vrooli-bin or the
signed release CLI at %USERPROFILE%\.vrooli\bin\vrooli.exe, installing that CLI
from the authenticated release when absent, then delegates every setup, pairing,
Task Scheduler service, and verification step to the shared Go engine.

Run `vrooli node join --help` for the complete flag surface.
'@
    if ($ToError) { [Console]::Error.WriteLine($text) } else { Write-Output $text }
}

$arch = ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture).ToString().ToLowerInvariant()
if ($arch -eq 'x64' -or $arch -eq 'amd64') { $arch = 'amd64' }
if ($arch -ne 'amd64' -and $arch -ne 'arm64') {
    Stop-Acquisition 'detect-os' 3 "unsupported Windows architecture $arch"
}

$controlPlaneUrl = $env:BRIDGE_CONTROL_PLANE_URL
$vrooliBinArg = $env:BRIDGE_VROOLI_BIN
$help = $false

for ($i = 0; $i -lt $BootstrapArgs.Count; $i++) {
    $arg = [string]$BootstrapArgs[$i]
    if ($arg -eq '-h' -or $arg -eq '--help') { $help = $true; continue }
    if ($arg -eq '--control-plane-url') {
        if ($i + 1 -ge $BootstrapArgs.Count) {
            Write-Log 'error: --control-plane-url requires a value'
            Show-Usage -ToError
            exit 2
        }
        $i++
        $controlPlaneUrl = [string]$BootstrapArgs[$i]
        continue
    }
    if ($arg.StartsWith('--control-plane-url=')) { $controlPlaneUrl = $arg.Substring($arg.IndexOf('=') + 1); continue }
    if ($arg -eq '--source-dir') {
        if ($i + 1 -ge $BootstrapArgs.Count) {
            Write-Log 'error: --source-dir requires a value'
            Show-Usage -ToError
            exit 2
        }
        $i++
        $env:VROOLI_SOURCE_ROOT = [string]$BootstrapArgs[$i]
        continue
    }
    if ($arg.StartsWith('--source-dir=')) { $env:VROOLI_SOURCE_ROOT = $arg.Substring($arg.IndexOf('=') + 1); continue }
    if ($arg -eq '--vrooli-bin') {
        if ($i + 1 -ge $BootstrapArgs.Count) {
            Write-Log 'error: --vrooli-bin requires a value'
            Show-Usage -ToError
            exit 2
        }
        $i++
        $vrooliBinArg = [string]$BootstrapArgs[$i]
        continue
    }
    if ($arg.StartsWith('--vrooli-bin=')) { $vrooliBinArg = $arg.Substring($arg.IndexOf('=') + 1); continue }
}

$installDir = if ($env:VROOLI_INSTALL_DIR) { $env:VROOLI_INSTALL_DIR } else { Join-Path $HOME '.vrooli\bin' }
$releaseBin = Join-Path $installDir 'vrooli.exe'
$candidate = $null

if ($help) {
    if ($vrooliBinArg -and (Test-Path -LiteralPath $vrooliBinArg -PathType Leaf)) {
        & $vrooliBinArg node join --help
        exit $LASTEXITCODE
    }
    if (-not $vrooliBinArg -and (Test-Path -LiteralPath $releaseBin -PathType Leaf)) {
        & $releaseBin node join --help
        exit $LASTEXITCODE
    }
    Show-Usage
    exit 0
}

if (-not $controlPlaneUrl) {
    Write-Log 'error: --control-plane-url (or $BRIDGE_CONTROL_PLANE_URL) is required'
    Show-Usage -ToError
    exit 2
}

Import-PairingCodeFromStdin

if ($vrooliBinArg) {
    if (-not (Test-Path -LiteralPath $vrooliBinArg -PathType Leaf)) {
        Stop-Acquisition 'prebuilt-artifacts' 1 "received prebuilt binary is missing: $vrooliBinArg"
    }
    $candidate = $vrooliBinArg
} else {
    if (-not (Test-Path -LiteralPath $releaseBin -PathType Leaf)) {
        $repository = if ($env:VROOLI_GITHUB_REPOSITORY) { $env:VROOLI_GITHUB_REPOSITORY } else { 'Vrooli/Vrooli' }
        $installUrl = if ($env:VROOLI_INSTALL_SCRIPT_URL) { $env:VROOLI_INSTALL_SCRIPT_URL } else { "https://raw.githubusercontent.com/$repository/main/install/install.ps1" }
        $workDir = Join-Path ([IO.Path]::GetTempPath()) ("vrooli-bootstrap-cli-" + [Guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Force -Path $workDir | Out-Null
        try {
            $installer = Join-Path $workDir 'install.ps1'
            $installLog = Join-Path $workDir 'install.log'
            Write-Log "    Vrooli CLI not found at $releaseBin; installing from the signed release"
            try {
                Invoke-DownloadWithRetry $installUrl $installer
                $previousVersion = $env:VROOLI_VERSION
                if (-not $previousVersion) { $env:VROOLI_VERSION = 'edge' }
                try {
                    & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $installer -CliOnly *> $installLog
                    $installExit = if ($null -eq $LASTEXITCODE) { 0 } else { [int]$LASTEXITCODE }
                }
                finally {
                    if ($null -eq $previousVersion) { Remove-Item Env:VROOLI_VERSION -ErrorAction SilentlyContinue }
                    else { $env:VROOLI_VERSION = $previousVersion }
                }
            }
            catch {
                if (Test-Path -LiteralPath $installLog -PathType Leaf) {
                    Get-Content -LiteralPath $installLog | ForEach-Object { Write-Log ([string]$_) }
                }
                Stop-Acquisition 'prebuilt-artifacts' 1 "could not install the signed Vrooli CLI: $($_.Exception.Message) (set VROOLI_INSTALL_SCRIPT_URL or install it manually, then re-run)"
            }
            if (Test-Path -LiteralPath $installLog -PathType Leaf) {
                Get-Content -LiteralPath $installLog | ForEach-Object { Write-Log ([string]$_) }
            }
            if ($installExit -ne 0) {
                Stop-Acquisition 'prebuilt-artifacts' 1 'could not install the signed Vrooli CLI (set VROOLI_INSTALL_SCRIPT_URL or install it manually, then re-run)'
            }
        }
        finally {
            Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $workDir
        }
        if (-not (Test-Path -LiteralPath $releaseBin -PathType Leaf)) {
            Stop-Acquisition 'prebuilt-artifacts' 1 "installer completed but the Vrooli CLI is missing at $releaseBin"
        }
    }
    $candidate = $releaseBin
}

try {
    & $candidate node join @BootstrapArgs
    $joinExit = if ($null -eq $LASTEXITCODE) { 0 } else { [int]$LASTEXITCODE }
}
catch {
    Stop-Acquisition 'prebuilt-artifacts' 1 "could not start the Vrooli CLI at $candidate`: $($_.Exception.Message)"
}
exit $joinExit
