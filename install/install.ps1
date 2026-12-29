param(
	[ValidatePattern('^[A-Za-z0-9][A-Za-z0-9._+-]*$')]
	[string]$Version = $env:VROOLI_VERSION,
	[string]$InstallDir = $env:VROOLI_INSTALL_DIR,
	[string]$ReleaseBaseUrl = $env:VROOLI_RELEASE_BASE_URL,
	[string]$ReleasePublicKeyFile = $env:VROOLI_RELEASE_PUBLIC_KEY_FILE,
	[Alias('Profile')]
	[string]$SetupProfile,
	[switch]$RunSetup,
	[switch]$NoSource,
	[switch]$NoResources,
	[switch]$CliOnly,
	[switch]$Runtime,
	[switch]$Repair,
	[string]$RuntimeFiles,
	[ValidatePattern('^[0-9a-f]{64}$')]
	[string]$ReviewedSHA256,
	[string]$Repository = $env:VROOLI_GITHUB_REPOSITORY
)

# Authenticated Vrooli release installer for native Windows PowerShell.
#
# The script owns only the pre-execution trust boundary: it authenticates the
# release manifest, downloads and verifies the CLI binary plus freshness
# sidecar, then hands those verified files to `vrooli node install-release`.
# Source extraction, node bundle, managed-service artifacts, and setup handoff
# are shared Go code used by both the POSIX and Windows installers.
$ErrorActionPreference = 'Stop'
$profileSpecified = $PSBoundParameters.ContainsKey('SetupProfile') -or $PSBoundParameters.ContainsKey('Profile')
if ($profileSpecified -and -not $SetupProfile) { throw 'SetupProfile must not be empty.' }
$releasePublicModulus = 'zTHpnCxVTVn7wSr/ZCplJ5U07JXI5BLwpXoz2HVljpD4Rxv3A++PQ3E6Yje0C/F7AKH6+KAToETwPxiFxOQZVuU9ZYJXDMOIxEvOqu0yBKaQC2o2sv+JTmoWCCmxf4ADk2JQ/zMvHZpy9tO0Z1Tg1dGORGV9UaKd7l5Lm7Aam0VtJ6NDXuzwbTb+Ag+98xiM88MJX1RcJVdM5auwExKgqmHsBiFIL48jRCaJYMDtk5uB7UkFw9QsqbG4PM2J7lGnf5UgyIcM7KXH5HU009rqapqFy9dt6BlAS4xByEpOB0uf7v79zdNqRiKPhC0Zu3rT4mfslhz9TQj2q1C/zfOHXflKh/DY9qvhlD6rXbRCrIf31PP1ZVzu4sryQxxrPEAfNsdns4mmmSSGwVkKIn+/dOCvbCEAy83Mxt5XN66Yn94rKO/8Z2V3qer7789Fq39fJC4fkbngFkLqpG9HxSl5xOWW4L6Cfs7uecjvPUcxOqWkcpFR3PTM9gcGdqonbagL'

function Invoke-InstallDownload([string]$Uri, [string]$OutFile) {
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

# A managed release may already be on local media. File names come from
# this installer. The media is never a trust anchor or a script search path.
function Get-InstallAsset([string]$Name, [string]$OutFile, [switch]$UseHelper) {
	if ($RuntimeFiles) {
		$item = Get-Item -Force -LiteralPath (Join-Path $RuntimeFiles $Name)
		if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
			throw "Expected a regular release file for $Name."
		}
		[IO.File]::Copy($item.FullName, $OutFile, $false)
		return
	}
	if ($UseHelper) { Invoke-VrooliDownload "$ReleaseBaseUrl/$Name" $OutFile }
	else { Invoke-InstallDownload "$ReleaseBaseUrl/$Name" $OutFile }
}

function Read-DerLength([byte[]]$Data, [ref]$Offset) {
	if ($Offset.Value -ge $Data.Length) { throw 'Release public key is truncated.' }
	$first = [int]$Data[$Offset.Value]
	$Offset.Value++
	if ($first -lt 0x80) { return $first }
	$count = $first -band 0x7f
	if ($count -eq 0 -or $count -gt 4 -or ($Offset.Value + $count) -gt $Data.Length) { throw 'Release public key has an invalid DER length.' }
	$length = 0
	for ($i = 0; $i -lt $count; $i++) {
		$length = ($length -shl 8) -bor [int]$Data[$Offset.Value]
		$Offset.Value++
	}
	return $length
}

function Get-RsaModulusBase64FromSpki([string]$Pem) {
	$base64 = ($Pem -replace '-----[^-]+-----', '' -replace '\s', '')
	$der = [Convert]::FromBase64String($base64)
	$offset = 0
	if ($der[$offset] -ne 0x30) { throw 'Release public key is not an ASN.1 SEQUENCE.' }
	$offset++
	[void](Read-DerLength $der ([ref]$offset))
	if ($der[$offset] -ne 0x30) { throw 'Release public key is missing its algorithm identifier.' }
	$offset++
	$algorithmLength = Read-DerLength $der ([ref]$offset)
	$offset += $algorithmLength
	if ($der[$offset] -ne 0x03) { throw 'Release public key is missing its bit string.' }
	$offset++
	[void](Read-DerLength $der ([ref]$offset))
	$offset++
	if ($der[$offset] -ne 0x30) { throw 'Release public key is missing its RSA sequence.' }
	$offset++
	[void](Read-DerLength $der ([ref]$offset))
	if ($der[$offset] -ne 0x02) { throw 'Release public key is missing its modulus.' }
	$offset++
	$modulusLength = Read-DerLength $der ([ref]$offset)
	if ($offset + $modulusLength -gt $der.Length) { throw 'Release public key modulus is truncated.' }
	return [Convert]::ToBase64String($der, $offset, $modulusLength)
}

function Test-EmbeddedManifestSignature([string]$Manifest, [string]$SignatureBase64, [string]$PublicKeyFile) {
	$modulusBase64 = $releasePublicModulus
	# Explicit key files exist for fixture/CI verification; production installs
	# keep verifying against the embedded release public key.
	if ($PublicKeyFile) {
		if (-not (Test-Path -LiteralPath $PublicKeyFile -PathType Leaf)) { throw "Release public key file not found: $PublicKeyFile" }
		$rawKey = (Get-Content -Raw -LiteralPath $PublicKeyFile).Trim()
		if ($rawKey -match 'BEGIN PUBLIC KEY') {
			$modulusBase64 = Get-RsaModulusBase64FromSpki $rawKey
		} elseif ($rawKey) {
			$modulusBase64 = ($rawKey -replace '\s', '')
		} else {
			throw 'Release public key file is empty.'
		}
	}
	$rsa = New-Object System.Security.Cryptography.RSACryptoServiceProvider
	try {
		$params = New-Object System.Security.Cryptography.RSAParameters
		$params.Modulus = [Convert]::FromBase64String($modulusBase64)
		$params.Exponent = [byte[]](1, 0, 1)
		$rsa.ImportParameters($params)
		$data = [IO.File]::ReadAllBytes($Manifest)
		$signature = [Convert]::FromBase64String((Get-Content -Raw -LiteralPath $SignatureBase64).Trim())
		if (-not $rsa.VerifyData($data, 'SHA256', $signature)) { throw 'Release signature verification failed.' }
	}
	finally { $rsa.Dispose() }
}

function Get-EmbeddedExpectedChecksum([string]$Manifest, [string]$Asset) {
	foreach ($line in Get-Content -LiteralPath $Manifest) {
		$parts = $line -split '\s+', 2
		if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $Asset) { return $parts[0] }
	}
	throw "Release checksum manifest does not contain $Asset"
}

function Test-EmbeddedChecksum([string]$Manifest, [string]$Asset, [string]$Path) {
	$expected = Get-EmbeddedExpectedChecksum $Manifest $Asset
	$actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash
	if ($actual -ne $expected) { throw "Installer checksum mismatch for $Asset." }
}

function Add-VrooliToUserPath([string]$Directory) {
	# Keep PATH idempotent and user-scoped: the installer runs as the user and
	# never writes machine-wide environment state. This also updates the current
	# PowerShell process so an immediate follow-up command resolves vrooli.
	if ($env:VROOLI_NO_PATH_UPDATE -eq '1') { return $false }
	$changed = $false
	$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
	$entries = @()
	if ($userPath) { $entries = $userPath.Split(';') | Where-Object { $_ } }
	if (-not ($entries | Where-Object { $_.TrimEnd('\') -ieq $Directory.TrimEnd('\') })) {
		$newPath = if ($userPath) { $userPath.TrimEnd(';') + ';' + $Directory } else { $Directory }
		[Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
		$changed = $true
	}
	$processEntries = @($env:Path.Split(';') | Where-Object { $_ })
	if (-not ($processEntries | Where-Object { $_.TrimEnd('\') -ieq $Directory.TrimEnd('\') })) {
		$env:Path = "$Directory;$env:Path"
	}
	return $changed
}

$shouldRunSetup = $RunSetup.IsPresent
$installSource = -not $NoSource.IsPresent
if ($env:VROOLI_INSTALL_SOURCE -eq '0') { $installSource = $false }
if ($shouldRunSetup -and (-not $installSource -or $CliOnly.IsPresent)) {
	throw '-RunSetup requires source installation (do not combine it with -NoSource or -CliOnly).'
}

if (-not $Repository) { $Repository = 'Vrooli/Vrooli' }
if (-not $Version) { $Version = 'latest' }
$pinned = $Version -notin @('latest', 'edge')
$tag = if ($pinned -and -not $Version.StartsWith('v')) { "v$Version" } else { $Version }
if ($Runtime) {
	if (-not $pinned -or $tag -cnotmatch '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$') {
		throw 'Choose a fixed Windows release, such as -Version v1.2.3.'
	}
	if ($ReleasePublicKeyFile) { throw 'The managed runtime requires the built-in release key.' }
	if ($shouldRunSetup -or $CliOnly -or ($SetupProfile -and $SetupProfile -cne 'minimal')) {
		throw 'The managed runtime installs the minimal connection. Setup and pairing are separate.'
	}
	if ($RuntimeFiles) {
		if ($ReleaseBaseUrl -or $RuntimeFiles -notmatch '^[A-Za-z]:[\\/]') {
			throw 'Choose one absolute local release folder or a release address.'
		}
		$media = Get-Item -LiteralPath ([IO.Path]::GetFullPath($RuntimeFiles)) -Force
		if (-not $media.PSIsContainer) { throw 'Choose a local release folder.' }
		$RuntimeFiles = $media.FullName
		while ($null -ne $media) {
			if ($media.Attributes -band [IO.FileAttributes]::ReparsePoint) {
				throw 'The release folder must not be redirected.'
			}
			$media = $media.Parent
		}
	}
	$installSource = $false
} elseif ($RuntimeFiles -or $ReviewedSHA256 -or $Repair) {
	throw '-RuntimeFiles, -ReviewedSHA256 and -Repair require -Runtime.'
}
if (-not $ReleaseBaseUrl -and -not $RuntimeFiles) {
	if ($Version -eq 'latest') { $ReleaseBaseUrl = "https://github.com/$Repository/releases/latest/download" }
	else { $ReleaseBaseUrl = "https://github.com/$Repository/releases/download/$tag" }
}
if (-not $RuntimeFiles) {
	$ReleaseBaseUrl = $ReleaseBaseUrl.TrimEnd('/')
	if ($Runtime) {
		$address = [Uri]$ReleaseBaseUrl
		if ($address.Scheme -ne 'https' -or $address.UserInfo -or $address.Query -or $address.Fragment) {
			throw 'Choose a credential-free HTTPS release address.'
		}
	}
}
$workDir = Join-Path ([IO.Path]::GetTempPath()) ("vrooli-install-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $workDir | Out-Null
try {
	$helperAsset = 'vrooli-install-lib.ps1'
	$manifestAsset = 'SHA256SUMS'
	$signatureAsset = 'SHA256SUMS.sig'
	$helper = Join-Path $workDir $helperAsset
	$manifest = Join-Path $workDir $manifestAsset
	$signature = Join-Path $workDir $signatureAsset
	Get-InstallAsset $helperAsset $helper
	Get-InstallAsset $manifestAsset $manifest
	Get-InstallAsset $signatureAsset $signature

	# A pinned request must match the signed release itself, even on a mirror.
	# Check it before running any code from that release.
	Test-EmbeddedManifestSignature $manifest $signature $ReleasePublicKeyFile
	if ($pinned) {
		$infoAsset = 'release-info.json'
		$infoPath = Join-Path $workDir $infoAsset
		Get-InstallAsset $infoAsset $infoPath
		Test-EmbeddedChecksum $manifest $infoAsset $infoPath
		$info = Get-Content -Raw -LiteralPath $infoPath | ConvertFrom-Json
		if ($info.schema_version -ne 1 -or $info.channel -cne 'release' -or $info.version -cne $tag -or $info.dirty) {
			throw "Expected a clean signed release matching $tag."
		}
	}
	Test-EmbeddedChecksum $manifest $helperAsset $helper
	. $helper

	$arch = Get-VrooliArchitecture
	if ($Runtime) {
		if ($arch -ne 'amd64' -or 'windows/amd64' -cnotin $info.targets) {
			throw 'This runtime requires a Windows x64 release.'
		}
		[void](Get-EmbeddedExpectedChecksum $manifest 'vrooli-runtime-windows-amd64-v1.json')
	}
	$asset = "vrooli_windows_$arch.exe"
	$sidecarAsset = "$asset.fp"
	$binary = Join-Path $workDir $asset
	$sidecar = Join-Path $workDir $sidecarAsset
	$publicKeyAsset = 'vrooli-release.pub'
	$publicKey = Join-Path $workDir $publicKeyAsset
	Get-InstallAsset -UseHelper $asset $binary
	Get-InstallAsset -UseHelper $sidecarAsset $sidecar
	Get-InstallAsset -UseHelper $publicKeyAsset $publicKey
	Test-VrooliChecksum $manifest $asset $binary
	Test-VrooliChecksum $manifest $sidecarAsset $sidecar
	Test-VrooliChecksum $manifest $publicKeyAsset $publicKey

	if (-not $InstallDir) { $InstallDir = Get-VrooliDefaultInstallDir }
	$installArgs = @(
		'node', 'install-release',
		'--manifest', $manifest,
		'--signature', $signature,
		'--public-key', $publicKey,
		'--binary', $binary,
		'--sidecar', $sidecar,
		'--install-dir', $InstallDir
	)
	if ($RuntimeFiles) { $installArgs += @('--runtime-files', $RuntimeFiles) }
	else { $installArgs += @('--release-base-url', $ReleaseBaseUrl) }
	if ($Runtime) {
		$installArgs += @('--runtime-target', "windows/$arch", '--release-tag', $tag)
		if ($ReviewedSHA256) { $installArgs += @('--reviewed-sha256', $ReviewedSHA256) }
		else { $installArgs += '--review-runtime' }
		if ($Repair) { $installArgs += '--repair-runtime' }
	}
	if (-not $installSource) { $installArgs += '--no-source' }
	if ($NoResources.IsPresent) { $installArgs += '--no-resources' }
	if ($CliOnly.IsPresent) { $installArgs += '--cli-only' }
	if ($SetupProfile) { $installArgs += @('--profile', $SetupProfile) }
	if ($shouldRunSetup) { $installArgs += '--run-setup' }

	$global:LASTEXITCODE = 0
	& $binary @installArgs
	$installExit = if ($null -eq $LASTEXITCODE) { 0 } else { [int]$LASTEXITCODE }
	if ($installExit -ne 0) { exit $installExit }
	# A review changes no user PATH. A confirmed runtime selects one
	# immutable generation via its receipt, without retargeting the shell.
	if ($Runtime) { return }
	$pathChanged = Add-VrooliToUserPath $InstallDir
	if ($env:VROOLI_NO_PATH_UPDATE -eq '1') {
		Write-Output "Installed Vrooli CLI to $InstallDir (user PATH update skipped by VROOLI_NO_PATH_UPDATE)."
	} elseif ($pathChanged) {
		Write-Output "Added $InstallDir to the user PATH."
	} else {
		Write-Output "$InstallDir is already on the user PATH."
	}
}
finally {
	Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $workDir
}
