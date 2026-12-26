function Get-VrooliDefaultInstallDir {
	$homeDir = $env:HOME
	if (-not $homeDir) { $homeDir = $env:USERPROFILE }
	if (-not $homeDir) { $homeDir = [Environment]::GetFolderPath('UserProfile') }
	if (-not $homeDir) { throw 'Unable to resolve home directory for the Vrooli install path.' }
	return (Join-Path $homeDir '.vrooli/bin')
}

function Get-VrooliArchitecture {
	$arch = $env:PROCESSOR_ARCHITECTURE
	if ([Environment]::Is64BitOperatingSystem -and $env:PROCESSOR_ARCHITEW6432) {
		$arch = $env:PROCESSOR_ARCHITEW6432
	}
	switch -Regex ($arch) {
		'^(AMD64|x86_64)$' { return 'amd64' }
		'^(ARM64|aarch64)$' { return 'arm64' }
		default { throw "Unsupported Windows architecture: $arch" }
	}
}

function Invoke-VrooliDownload([string]$Uri, [string]$OutFile) {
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

function Get-VrooliExpectedChecksum([string]$Manifest, [string]$Asset) {
	foreach ($line in Get-Content -LiteralPath $Manifest) {
		$parts = $line -split '\s+', 2
		if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $Asset) { return $parts[0] }
	}
	throw "Release checksum manifest does not contain $Asset"
}

function Test-VrooliChecksum([string]$Manifest, [string]$Asset, [string]$Path) {
	$expected = Get-VrooliExpectedChecksum $Manifest $Asset
	$actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
	if ($actual -ne $expected.ToLowerInvariant()) {
		throw "Checksum mismatch for $Asset (expected $expected, got $actual)"
	}
}
