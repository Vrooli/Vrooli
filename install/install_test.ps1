# Behavioral contract tests for the native Windows release installer shim.
#
# Mirrors install/install_test.sh: the shim owns the release trust boundary
# (manifest signature, helper checksum, CLI checksum) and forwards the verified
# files to `vrooli node install-release`. This fixture uses a local HTTP release
# server, an explicit fixture public key, and a tiny Go fixture executable so
# the real PowerShell script runs end-to-end on Windows.
$ErrorActionPreference = 'Stop'

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$Tmp = Join-Path ([IO.Path]::GetTempPath()) ("vrooli-install-test-" + [Guid]::NewGuid().ToString('N'))
$Release = Join-Path $Tmp 'release'
$Record = Join-Path $Tmp 'cli.record'
$PublicKeyFile = Join-Path $Tmp 'public-modulus.txt'
$Installer = Join-Path $Root 'install/install.ps1'
New-Item -ItemType Directory -Path $Release -Force | Out-Null

function Write-Utf8NoBom([string]$Path, [string]$Content) {
    [IO.File]::WriteAllText($Path, $Content, (New-Object System.Text.UTF8Encoding -ArgumentList $false))
}

function Get-FreePort {
    $listener = New-Object System.Net.Sockets.TcpListener -ArgumentList ([System.Net.IPAddress]::Loopback), 0
    $listener.Start()
    try { return $listener.LocalEndpoint.Port } finally { $listener.Stop() }
}

function Wait-ForPort([int]$Port) {
    for ($attempt = 0; $attempt -lt 100; $attempt++) {
        $client = $null
        try {
            $client = New-Object System.Net.Sockets.TcpClient
            $client.Connect('127.0.0.1', $Port)
            return
        } catch {
            Start-Sleep -Milliseconds 100
        } finally {
            if ($client) { $client.Close() }
        }
    }
    throw "fixture release server did not start on port $Port"
}

function Invoke-ScriptFile([string]$Script, [string[]]$Arguments, [hashtable]$Environment = @{}) {
    $saved = @{}
    foreach ($key in $Environment.Keys) {
        $saved[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
        [Environment]::SetEnvironmentVariable($key, $Environment[$key], 'Process')
    }
    try {
        # Windows PowerShell 5 treats a child's redirected stderr as errors.
        # Negative tests need the exit status, including for an expected throw.
        $ErrorActionPreference = 'Continue'
        $global:LASTEXITCODE = $null
        $output = & powershell.exe -NoProfile -NonInteractive -File $Script @Arguments 2>&1 | Out-String
        $ErrorActionPreference = 'Stop'
        if ($null -eq $LASTEXITCODE) { throw "Could not start $Script" }
        $code = [int]$LASTEXITCODE
        if ($output) { Write-Host $output.TrimEnd() }
        return $code
    } finally {
        foreach ($key in $saved.Keys) {
            [Environment]::SetEnvironmentVariable($key, $saved[$key], 'Process')
        }
    }
}

function Invoke-Installer([string[]]$Arguments, [hashtable]$Environment = @{}) {
    return Invoke-ScriptFile -Script $Installer -Arguments $Arguments -Environment $Environment
}

function Assert-Contains([string]$Text, [string]$Needle) {
    if (-not $Text.Contains($Needle)) { throw "expected '$Needle' in: $Text" }
}

$serverJob = $null
$rsa = $null
try {
    Copy-Item -LiteralPath (Join-Path $Root 'packages/cli-core/install/Platform.ps1') -Destination (Join-Path $Release 'vrooli-install-lib.ps1')
    Copy-Item -LiteralPath $Installer -Destination (Join-Path $Release 'install.ps1')

    $fixtureSource = Join-Path $Tmp 'fixture.go'
    Write-Utf8NoBom $fixtureSource @'
package main

import (
	"os"
	"path/filepath"
	"strings"
)

func main() {
	record := os.Getenv("FAKE_CLI_RECORD")
	if record == "" {
		return
	}
	data := "argv=" + strings.Join(os.Args[1:], " ") + "\n" +
		"version=" + os.Getenv("VROOLI_VERSION") + "\n" +
		"install_dir=" + os.Getenv("VROOLI_INSTALL_DIR") + "\n"
	_ = os.WriteFile(record, []byte(data), 0o644)
	if os.Getenv("FAKE_CLI_EXIT") == "4" {
		os.Exit(4)
	}
	// The wrapper invokes the installed copy after the installer cleans up
	// the staging directory. The fixture never writes outside its own home.
	if dest := os.Getenv("FAKE_CLI_DEST"); dest != "" && len(os.Args) > 2 && os.Args[2] == "install-release" {
		src, err := os.Executable()
		if err != nil { panic(err) }
		image, err := os.ReadFile(src)
		if err != nil { panic(err) }
		if err := os.MkdirAll(dest, 0700); err != nil { panic(err) }
		if err := os.WriteFile(filepath.Join(dest, "vrooli.exe"), image, 0700); err != nil { panic(err) }
	}
}
'@
    $fixtureExe = Join-Path $Release 'vrooli_windows_amd64.exe'
    Push-Location $Tmp
    try {
        & go build -o $fixtureExe $fixtureSource
        if ($LASTEXITCODE -ne 0) { throw 'failed to build fixture executable' }
    } finally { Pop-Location }
    Write-Utf8NoBom (Join-Path $Release 'vrooli_windows_amd64.exe.fp') "fixture-fingerprint`n"
    Write-Utf8NoBom (Join-Path $Release 'vrooli-release.pub') "fixture-public-key`n"
    $infoPath = Join-Path $Release 'release-info.json'
    $releaseInfo = '{"schema_version":1,"channel":"release","version":"v1.2.3","dirty":false,"targets":["windows/amd64"]}'
    Write-Utf8NoBom $infoPath $releaseInfo
    Write-Utf8NoBom (Join-Path $Release 'vrooli-runtime-windows-amd64-v1.json') '{}'

    $rsa = New-Object System.Security.Cryptography.RSACryptoServiceProvider -ArgumentList 2048
    $keyParams = $rsa.ExportParameters($false)
    Write-Utf8NoBom $PublicKeyFile ([Convert]::ToBase64String($keyParams.Modulus))

    function Sign-Release {
        $assets = @(
            'vrooli-install-lib.ps1',
            'release-info.json',
            'vrooli-runtime-windows-amd64-v1.json',
            'vrooli_windows_amd64.exe',
            'vrooli_windows_amd64.exe.fp',
            'vrooli-release.pub'
        )
        $lines = foreach ($asset in $assets) {
            $path = Join-Path $Release $asset
            $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $path).Hash.ToLowerInvariant()
            "$hash  $asset"
        }
        $manifestPath = Join-Path $Release 'SHA256SUMS'
        Write-Utf8NoBom $manifestPath (($lines -join "`n") + "`n")
        $sha = [System.Security.Cryptography.SHA256]::Create()
        try {
            $signature = $rsa.SignData([IO.File]::ReadAllBytes($manifestPath), $sha)
        } finally { $sha.Dispose() }
        Write-Utf8NoBom (Join-Path $Release 'SHA256SUMS.sig') ([Convert]::ToBase64String($signature))
    }
    Sign-Release

    $port = Get-FreePort
    $serverJob = Start-Job -ArgumentList @($Release, $port) -ScriptBlock {
        param([string]$Root, [int]$Port)
        $listener = New-Object System.Net.Sockets.TcpListener -ArgumentList ([System.Net.IPAddress]::Loopback), $Port
        $listener.Start()
        try {
            while ($true) {
                $client = $listener.AcceptTcpClient()
                try {
                    $stream = $client.GetStream()
                    $reader = New-Object System.IO.StreamReader -ArgumentList $stream
                    $requestLine = $reader.ReadLine()
                    if ([string]::IsNullOrWhiteSpace($requestLine)) { continue }
                    while (($line = $reader.ReadLine()) -ne $null -and $line -ne '') {}
                    $target = (($requestLine -split '\s+')[1]).TrimStart('/')
                    $path = Join-Path $Root $target
                    if ($target -and (Test-Path -LiteralPath $path -PathType Leaf)) {
                        $bytes = [IO.File]::ReadAllBytes($path)
                        $status = '200 OK'
                    } else {
                        $bytes = [Text.Encoding]::ASCII.GetBytes('not found')
                        $status = '404 Not Found'
                    }
                    $header = "HTTP/1.1 $status`r`nContent-Length: $($bytes.Length)`r`nConnection: close`r`n`r`n"
                    $headerBytes = [Text.Encoding]::ASCII.GetBytes($header)
                    $stream.Write($headerBytes, 0, $headerBytes.Length)
                    $stream.Write($bytes, 0, $bytes.Length)
                    $stream.Flush()
                } finally {
                    $client.Close()
                }
            }
        } finally {
            $listener.Stop()
        }
    }
    Wait-ForPort $port
    $baseUrl = "http://127.0.0.1:$port"
    $commonEnv = @{
        VROOLI_VERSION = 'latest'
        VROOLI_RELEASE_BASE_URL = $baseUrl
        VROOLI_RELEASE_PUBLIC_KEY_FILE = $PublicKeyFile
        VROOLI_NO_PATH_UPDATE = '1'
        FAKE_CLI_RECORD = $Record
        FAKE_CLI_DEST = ''
    }

    # Default handoff: verified files are passed to node install-release.
    Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
    $installDir = Join-Path $Tmp 'home-default'
    $envDefault = $commonEnv.Clone()
    $envDefault['VROOLI_INSTALL_DIR'] = $installDir
    $code = Invoke-Installer -Arguments @() -Environment $envDefault
    if ($code -ne 0) { throw "default install exited $code" }
    $recordText = Get-Content -Raw -LiteralPath $Record
    Assert-Contains $recordText 'argv=node install-release '
    Assert-Contains $recordText ' --release-base-url '
    Assert-Contains $recordText ' --manifest '
    Assert-Contains $recordText ' --signature '
    Assert-Contains $recordText ' --public-key '
    Assert-Contains $recordText ' --binary '
    Assert-Contains $recordText ' --sidecar '
    Assert-Contains $recordText ' --install-dir '
    if ($recordText -match '--no-source|--no-resources|--cli-only|--run-setup|--profile') {
        throw "default invocation forwarded unexpected flags: $recordText"
    }

    # A mirror cannot satisfy a fixed version with a different signed release,
    # and its metadata must authenticate before running even the helper.
    Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
    $code = Invoke-Installer -Arguments @('-Version', 'v1.2.4') -Environment $envDefault
    if ($code -eq 0 -or (Test-Path -LiteralPath $Record)) { throw 'different signed release was accepted' }
    Write-Utf8NoBom $infoPath ($releaseInfo -replace '1.2.3', '1.2.4')
    $code = Invoke-Installer -Arguments @('-Version', 'v1.2.4') -Environment $envDefault
    if ($code -eq 0 -or (Test-Path -LiteralPath $Record)) { throw 'tampered release metadata was accepted' }
    foreach ($invalidInfo in @(($releaseInfo.Replace('"release"', '"edge"')), ($releaseInfo.Replace('false', 'true')))) {
        Write-Utf8NoBom $infoPath $invalidInfo
        Sign-Release
        $code = Invoke-Installer -Arguments @('-Version', 'v1.2.3') -Environment $envDefault
        if ($code -eq 0 -or (Test-Path -LiteralPath $Record)) { throw 'edge or dirty build was accepted as a pinned release' }
    }
    Write-Utf8NoBom $infoPath $releaseInfo
    Sign-Release

    # The real runtime installer may never take a caller's key. Give an
    # isolated copy the test public modulus in place of its compiled pin.
    $runtimeInstaller = Join-Path $Tmp 'runtime-installer.ps1'
    $original = Get-Content -Raw -LiteralPath $Installer
    $pin = [regex]::Match($original, '(?m)^\$releasePublicModulus = ''([A-Za-z0-9+/=]+)''')
    if (-not $pin.Success) { throw 'could not identify the embedded test pin location' }
    Write-Utf8NoBom $runtimeInstaller ($original.Replace($pin.Groups[1].Value, [Convert]::ToBase64String($keyParams.Modulus)))
    $runtimeEnv = $envDefault.Clone()
    $runtimeEnv['VROOLI_RELEASE_BASE_URL'] = $null
    $runtimeEnv['VROOLI_RELEASE_PUBLIC_KEY_FILE'] = $null
    $runtimeArgs = @('-Runtime', '-Version', 'v1.2.3', '-RuntimeFiles', $Release)
    $reviewHash = 'a' * 64
    foreach ($bad in @(
        @{ Args = @('-Runtime', '-RuntimeFiles', $Release) },
        @{ Args = $runtimeArgs + @('-CliOnly') },
        @{ Args = $runtimeArgs + @('-RunSetup') },
        @{ Args = $runtimeArgs + @('-Profile', 'full') },
        @{ Args = $runtimeArgs + @('-ReleaseBaseUrl', $baseUrl) },
        @{ Args = $runtimeArgs + @('-ReleasePublicKeyFile', $PublicKeyFile) },
        @{ Args = @('-Runtime', '-Version', 'v1.2.3', '-ReleaseBaseUrl', $baseUrl) },
        @{ Args = @('-RuntimeFiles', $Release) },
        @{ Args = @('-ReviewedSHA256', $reviewHash) },
        @{ Args = @('-Repair') }
    )) {
        Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
        $code = Invoke-ScriptFile -Script $runtimeInstaller -Arguments $bad.Args -Environment $runtimeEnv
        if ($code -eq 0 -or (Test-Path -LiteralPath $Record)) { throw "unsafe runtime flags reached the CLI: $($bad.Args)" }
    }
    $code = Invoke-Installer -Arguments $runtimeArgs -Environment $runtimeEnv
    if ($code -eq 0 -or (Test-Path -LiteralPath $Record)) { throw 'production installer accepted a private fixture key' }
    foreach ($reviewed in @($false, $true)) {
        Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
        $selection = $runtimeArgs
        if ($reviewed) { $selection += @('-ReviewedSHA256', $reviewHash) }
        $code = Invoke-ScriptFile -Script $runtimeInstaller -Arguments $selection -Environment $runtimeEnv
        if ($code -ne 0) { throw "local runtime handoff exited $code" }
        $recordText = Get-Content -Raw -LiteralPath $Record
        Assert-Contains $recordText "--runtime-files $Release"
        Assert-Contains $recordText '--runtime-target windows/amd64 --release-tag v1.2.3'
        Assert-Contains $recordText '--no-source'
        if ($recordText -match '--release-base-url|--run-setup|--cli-only') { throw 'runtime selected a different installation mode' }
        if ($reviewed) {
            Assert-Contains $recordText "--reviewed-sha256 $reviewHash"
            if ($recordText -match '--review-runtime') { throw 'confirmed selection still in preview' }
        } else {
            Assert-Contains $recordText '--review-runtime'
            if ($recordText -match '--reviewed-sha256') { throw 'preview sent an approval' }
        }
    }

    # Repair keeps the same fixed release and requires the flag on both review
    # and confirmation. It never changes the version or downgrades.
    foreach ($reviewed in @($false, $true)) {
        Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
        $selection = $runtimeArgs + @('-Repair')
        if ($reviewed) { $selection += @('-ReviewedSHA256', $reviewHash) }
        $code = Invoke-ScriptFile -Script $runtimeInstaller -Arguments $selection -Environment $runtimeEnv
        if ($code -ne 0) { throw "repair handoff exited $code" }
        $recordText = Get-Content -Raw -LiteralPath $Record
        Assert-Contains $recordText '--repair-runtime'
        Assert-Contains $recordText "--runtime-files $Release"
        Assert-Contains $recordText '--release-tag v1.2.3'
        if ($reviewed) {
            Assert-Contains $recordText "--reviewed-sha256 $reviewHash"
            if ($recordText -match '--review-runtime') { throw 'confirmed repair still in preview' }
        } else {
            Assert-Contains $recordText '--review-runtime'
            if ($recordText -match '--reviewed-sha256') { throw 'repair preview sent an approval' }
        }
    }

    # Documented flags and profile pass-through.
    Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
    $code = Invoke-Installer -Arguments @('-RunSetup', '-Profile', 'minimal') -Environment $envDefault
    if ($code -ne 0) { throw "flag install exited $code" }
    $recordText = Get-Content -Raw -LiteralPath $Record
    Assert-Contains $recordText '--run-setup'
    Assert-Contains $recordText '--profile minimal'

    Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
    $code = Invoke-Installer -Arguments @('-NoResources') -Environment $envDefault
    if ($code -ne 0) { throw "no-resources install exited $code" }
    Assert-Contains (Get-Content -Raw -LiteralPath $Record) '--no-resources'

    # Exit code propagation from the installed CLI.
    Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
    $envExit = $envDefault.Clone()
    $envExit['FAKE_CLI_EXIT'] = '4'
    $code = Invoke-Installer -Arguments @() -Environment $envExit
    if ($code -ne 4) { throw "expected exit code 4, got $code" }

    # Tampered CLI is rejected before execution.
    $originalBinary = [IO.File]::ReadAllBytes($fixtureExe)
    [IO.File]::WriteAllBytes($fixtureExe, ($originalBinary + [Text.Encoding]::ASCII.GetBytes("tampered`n")))
    Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
    $code = Invoke-Installer -Arguments @() -Environment $envDefault
    if ($code -eq 0 -or (Test-Path -LiteralPath $Record)) { throw 'tampered CLI was accepted' }
    [IO.File]::WriteAllBytes($fixtureExe, $originalBinary)

    # Bad signature is rejected before execution.
    Write-Utf8NoBom (Join-Path $Release 'SHA256SUMS.sig') 'not-a-valid-signature'
    Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
    $code = Invoke-Installer -Arguments @() -Environment $envDefault
    if ($code -eq 0 -or (Test-Path -LiteralPath $Record)) { throw 'bad signature was accepted' }
    Sign-Release

    # Incompatible flags fail before executing anything.
    Remove-Item -LiteralPath $Record -ErrorAction SilentlyContinue
    $code = Invoke-Installer -Arguments @('-RunSetup', '-NoSource') -Environment $envDefault
    if ($code -eq 0 -or (Test-Path -LiteralPath $Record)) { throw 'conflicting flags were accepted' }

    # bridge-node.ps1 forwards explicit installer inputs and join flags without
    # triggering interactive elevation (`-NoElevate`).
    $bridgeScript = Join-Path $Root 'install/bridge-node.ps1'
    $bridgeRecord = Join-Path $Tmp 'bridge.record'
    $bridgeInstallDir = Join-Path $Tmp 'home bridge'
    $bridgeEnv = @{
        FAKE_CLI_RECORD = $bridgeRecord
        FAKE_CLI_DEST = $bridgeInstallDir
        VROOLI_VERSION = 'v1.2.4' # The explicit -Version must override this in the installer, too.
        VROOLI_INSTALL_SCRIPT_URL = "$baseUrl/install.ps1"
        VROOLI_NO_PATH_UPDATE = '1'
    }
    Remove-Item -LiteralPath $bridgeRecord -ErrorAction SilentlyContinue
    $bridgeArgs = @(
        '-ControlPlaneUrl', 'http://cp:18767',
        '-Profile', 'minimal',
        '-NodeName', 'win box',
        '-Version', 'v1.2.3',
        '-Limit', 'look-only',
        '-InstallDir', $bridgeInstallDir,
        '-ReleaseBaseUrl', $baseUrl,
        '-ReleasePublicKeyFile', $PublicKeyFile,
        '-NoElevate'
    )
    $code = Invoke-ScriptFile -Script $bridgeScript -Arguments ($bridgeArgs + @('-ExpectedUserSid', 'wrong-user')) -Environment $bridgeEnv
    if ($code -eq 0 -or (Test-Path -LiteralPath $bridgeRecord)) { throw 'elevation as a different user was accepted' }
    $withoutSource = $bridgeEnv.Clone()
    $withoutSource['VROOLI_INSTALL_SOURCE'] = '0'
    $code = Invoke-ScriptFile -Script $bridgeScript -Arguments $bridgeArgs -Environment $withoutSource
    if ($code -eq 0 -or (Test-Path -LiteralPath $bridgeRecord)) { throw 'source-free join was accepted' }
    $sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    $code = Invoke-ScriptFile -Script $bridgeScript -Arguments ($bridgeArgs + @('-ExpectedUserSid', $sid)) -Environment $bridgeEnv
    if ($code -ne 0) { throw "bridge-node wrapper exited $code" }
    $recordText = Get-Content -Raw -LiteralPath $bridgeRecord
    Assert-Contains $recordText 'argv=node join --control-plane-url http://cp:18767 --setup-profile minimal --node-name win box --limit look-only'

    Write-Output 'installer PowerShell tests passed'
} finally {
    if ($serverJob) {
        Stop-Job -Job $serverJob -ErrorAction SilentlyContinue
        Remove-Job -Job $serverJob -Force -ErrorAction SilentlyContinue
    }
    if ($rsa) { $rsa.Dispose() }
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $Tmp
}
