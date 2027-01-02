param(
    [string]$ControlPlaneUrl = $env:BRIDGE_CONTROL_PLANE_URL,
    [string]$NodeName = $env:BRIDGE_NODE_NAME,
    [Alias('Profile')]
    [string]$SetupProfile = $env:BRIDGE_SETUP_PROFILE,
    [string]$InstallScriptUrl = $env:VROOLI_INSTALL_SCRIPT_URL,
    [ValidatePattern('^[A-Za-z0-9][A-Za-z0-9._+-]*$')]
    [string]$Version = $env:VROOLI_VERSION,
    [string]$Repository = $env:VROOLI_GITHUB_REPOSITORY,
    [string]$InstallDir = $env:VROOLI_INSTALL_DIR,
    [string]$ReleaseBaseUrl = $env:VROOLI_RELEASE_BASE_URL,
    [string]$ReleasePublicKeyFile = $env:VROOLI_RELEASE_PUBLIC_KEY_FILE,
    [switch]$NoResources,
    [switch]$NoElevate,
    [ValidateSet('look-only', 'operate', 'full-control')]
    [string]$Limit,
    [string]$ExpectedUserSid,
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$JoinArgs
)

# One-command machine-side Bridge node join for native Windows PowerShell.
# Thin wrapper: runs the signed installer, then delegates setup, no-code
# pairing, Task Scheduler service install, and ONLINE verification to the
# shared `vrooli node join` engine.
$ErrorActionPreference = 'Stop'
$profileSpecified = $PSBoundParameters.ContainsKey('SetupProfile') -or $PSBoundParameters.ContainsKey('Profile')
if ($profileSpecified -and -not $SetupProfile) { throw 'SetupProfile must not be empty.' }
if (-not $SetupProfile) { $SetupProfile = 'production' }
# Default to the signed rolling edge release built from the latest main
# commit. Set VROOLI_VERSION to a tag or "latest" for a published release.
$resolvedVersion = if ($Version) { $Version } else { 'edge' }
$scriptRef = if ($resolvedVersion -in @('edge', 'latest')) { 'main' } elseif ($resolvedVersion.StartsWith('v')) { $resolvedVersion } else { "v$resolvedVersion" }
$nonInteractiveRequested = $env:VROOLI_NONINTERACTIVE -match '^(?i:1|true|yes)$'

function Test-IsAdministrator {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Invoke-BridgeNodeDownload([string]$Uri, [string]$OutFile) {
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

function Quote-WindowsCommandLineArgument([string]$Value) {
    # Standard Windows CreateProcess quoting: escape backslashes only when they
    # precede a quote, and double trailing backslashes before the closing quote.
    if ($null -eq $Value) { $Value = '' }
    $builder = New-Object System.Text.StringBuilder
    [void]$builder.Append('"')
    $slashes = 0
    foreach ($character in $Value.ToCharArray()) {
        if ($character -eq '\') { $slashes++; continue }
        if ($character -eq '"') {
            [void]$builder.Append('\' * (($slashes * 2) + 1))
            [void]$builder.Append('"')
        } else {
            if ($slashes -gt 0) { [void]$builder.Append('\' * $slashes) }
            [void]$builder.Append($character)
        }
        $slashes = 0
    }
    if ($slashes -gt 0) { [void]$builder.Append('\' * ($slashes * 2)) }
    [void]$builder.Append('"')
    return $builder.ToString()
}

if (-not $ControlPlaneUrl) {
    throw 'ControlPlaneUrl (or BRIDGE_CONTROL_PLANE_URL) is required.'
}
$resolvedRepository = if ($Repository) { $Repository } else { 'Vrooli/Vrooli' }
$scriptBase = "https://raw.githubusercontent.com/$resolvedRepository/$scriptRef/install"
$installUrl = if ($InstallScriptUrl) { $InstallScriptUrl } else { "$scriptBase/install.ps1" }
if ($ExpectedUserSid -and $ExpectedUserSid -ne [Security.Principal.WindowsIdentity]::GetCurrent().User.Value) {
    throw 'Elevation changed the Windows user. Run setup as the account that will own this node.'
}
if ($env:VROOLI_INSTALL_SOURCE -eq '0') {
    throw 'Bridge requires the matching source and command manifests. Remove VROOLI_INSTALL_SOURCE=0 before joining.'
}

if (-not $NoElevate -and -not (Test-IsAdministrator)) {
    if ($nonInteractiveRequested) {
        throw 'Vrooli Bridge node setup requires an elevated Administrator PowerShell; VROOLI_NONINTERACTIVE disables the UAC prompt. Run from an Administrator PowerShell or unset VROOLI_NONINTERACTIVE.'
    }
    if (-not $PSCommandPath) {
        throw "Elevation requires running a saved script file. Save $scriptBase/bridge-node.ps1 and run that file."
    }
    # Elevate once with the same user so the service principal, state directory,
    # and user PATH remain the interactive user's.
    $arguments = @(
        '-NoProfile', '-File', (Quote-WindowsCommandLineArgument $PSCommandPath),
        '-ExpectedUserSid', [Security.Principal.WindowsIdentity]::GetCurrent().User.Value,
        '-ControlPlaneUrl', (Quote-WindowsCommandLineArgument $ControlPlaneUrl),
        '-Profile', (Quote-WindowsCommandLineArgument $SetupProfile),
        '-Version', (Quote-WindowsCommandLineArgument $resolvedVersion),
        '-NoElevate'
    )
    if ($NodeName) { $arguments += @('-NodeName', (Quote-WindowsCommandLineArgument $NodeName)) }
    if ($Limit) { $arguments += @('-Limit', (Quote-WindowsCommandLineArgument $Limit)) }
    # Forward release-source inputs explicitly: a UAC-elevated child process
    # may not inherit the caller's process environment, so relying on env alone
    # could silently fall back to the upstream repository/release channel.
    if ($InstallScriptUrl) { $arguments += @('-InstallScriptUrl', (Quote-WindowsCommandLineArgument $InstallScriptUrl)) }
    if ($Repository) { $arguments += @('-Repository', (Quote-WindowsCommandLineArgument $Repository)) }
    if ($InstallDir) { $arguments += @('-InstallDir', (Quote-WindowsCommandLineArgument $InstallDir)) }
    if ($ReleaseBaseUrl) { $arguments += @('-ReleaseBaseUrl', (Quote-WindowsCommandLineArgument $ReleaseBaseUrl)) }
    if ($ReleasePublicKeyFile) { $arguments += @('-ReleasePublicKeyFile', (Quote-WindowsCommandLineArgument $ReleasePublicKeyFile)) }
    if ($NoResources.IsPresent) { $arguments += '-NoResources' }
    foreach ($arg in $JoinArgs) { $arguments += (Quote-WindowsCommandLineArgument $arg) }
    Write-Host 'Vrooli Bridge node setup needs administrator rights; approving the Windows UAC prompt...'
    $process = Start-Process -FilePath 'powershell.exe' -Verb RunAs -ArgumentList $arguments -Wait -PassThru
    exit $process.ExitCode
}
$workDir = Join-Path ([IO.Path]::GetTempPath()) ("vrooli-bridge-node-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $workDir | Out-Null
try {
    $localInstall = Join-Path $PSScriptRoot 'install.ps1'
    # An explicitly selected installer takes precedence over unrelated files
    # next to a downloaded wrapper (often the user's shared temp directory).
    if (-not $InstallScriptUrl -and $PSCommandPath -and (Test-Path -LiteralPath $localInstall -PathType Leaf)) {
        $installer = $localInstall
    } else {
        $installer = Join-Path $workDir 'install.ps1'
        Invoke-BridgeNodeDownload $installUrl $installer
    }

    $installerArgs = @('-Profile', $SetupProfile, '-Version', $resolvedVersion)
    if ($Repository) { $installerArgs += @('-Repository', $Repository) }
    if ($ReleaseBaseUrl) { $installerArgs += @('-ReleaseBaseUrl', $ReleaseBaseUrl) }
    if ($InstallDir) { $installerArgs += @('-InstallDir', $InstallDir) }
    if ($ReleasePublicKeyFile) { $installerArgs += @('-ReleasePublicKeyFile', $ReleasePublicKeyFile) }
    if ($NoResources.IsPresent) { $installerArgs += '-NoResources' }
    & powershell.exe -NoProfile -NonInteractive -File $installer @installerArgs
    $installExit = if ($null -eq $LASTEXITCODE) { 0 } else { [int]$LASTEXITCODE }
    if ($installExit -ne 0) { throw "Vrooli installer failed with exit code $installExit." }
}
finally {
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $workDir
}

# Match the installer's Get-VrooliDefaultInstallDir and the Go CLI's HOME
# preference. PowerShell's automatic $HOME can point to a different profile.
if (-not $InstallDir) {
    $homeDir = if ($env:HOME) { $env:HOME } elseif ($env:USERPROFILE) { $env:USERPROFILE } else { [Environment]::GetFolderPath('UserProfile') }
    $InstallDir = Join-Path $homeDir '.vrooli\bin'
}
$vrooliBin = Join-Path $InstallDir 'vrooli.exe'
if (-not (Test-Path -LiteralPath $vrooliBin -PathType Leaf)) {
    throw "Installed Vrooli CLI is missing at $vrooliBin; rerun the installer."
}

$joinCommandArgs = @('node', 'join', '--control-plane-url', $ControlPlaneUrl, '--setup-profile', $SetupProfile)
if ($NodeName) { $joinCommandArgs += @('--node-name', $NodeName) }
if ($JoinArgs) { $joinCommandArgs += $JoinArgs }
if ($Limit) { $joinCommandArgs += @('--limit', $Limit.ToLowerInvariant()) }
& $vrooliBin @joinCommandArgs
$joinExit = if ($null -eq $LASTEXITCODE) { 0 } else { [int]$LASTEXITCODE }
exit $joinExit
