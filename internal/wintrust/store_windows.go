//go:build windows

package wintrust

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// The helper is a fixed, noninteractive Windows PowerShell script. It never
// changes execution policy, never loads a script from disk, and never
// interpolates the candidate path into script text. The candidate path is
// validated and locked by Go before the helper starts; the helper only reads
// the current user's WinRT Package objects and the validated package's own
// block map and manifest.
const storeSandboxHelperScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$WarningPreference = 'SilentlyContinue'
$VerbosePreference = 'SilentlyContinue'
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
$schema = 'vrooli-windows-store-sandbox/v1'
$stage = 'assembly'
try {
  Add-Type -AssemblyName System.Runtime.WindowsRuntime
  $stage = 'identity'
  $name = [string]$env:VROOLI_WINTRUST_PACKAGE_NAME
  $family = [string]$env:VROOLI_WINTRUST_PACKAGE_FAMILY
  if ([string]::IsNullOrWhiteSpace($name) -or [string]::IsNullOrWhiteSpace($family)) { throw 'input' }
  $sid = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
  if ([string]::IsNullOrWhiteSpace($sid)) { throw 'user' }
  $stage = 'async-binding'
  $asTask = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and
    $_.IsGenericMethodDefinition -and
    $_.GetGenericArguments().Count -eq 1 -and
    $_.GetParameters().Count -eq 1 -and
    $_.GetParameters()[0].ParameterType.Name -eq ('IAsyncOperation' + [char]96 + '1')
  } | Select-Object -First 1
  if ($null -eq $asTask) { throw 'async' }
  $stage = 'package-query'
  $null = [Windows.ApplicationModel.Package, Windows.ApplicationModel, ContentType=WindowsRuntime]
  $null = [Windows.ApplicationModel.PackageStatus, Windows.ApplicationModel, ContentType=WindowsRuntime]
  $null = [Windows.ApplicationModel.PackageSignatureKind, Windows.ApplicationModel, ContentType=WindowsRuntime]
  $pm = [Windows.Management.Deployment.PackageManager, Windows.Management.Deployment, ContentType=WindowsRuntime]::new()
  $packages = $pm.FindPackagesForUser($sid, $family)
  $records = @()
  foreach ($pkg in $packages) {
    $stage = 'package-status'
    $pName = [string]$pkg.Id.Name
    $pFamily = [string]$pkg.Id.FamilyName
    $sig = $pkg.SignatureKind
    $statusOK = [bool]$pkg.Status.VerifyIsOK()
    $checked = $false
    $integrity = $false
    try {
      $op = $pkg.VerifyContentIntegrityAsync()
      $task = $asTask.MakeGenericMethod([bool]).Invoke($null, @($op))
      if (-not $task.Wait(30000)) { throw 'timeout' }
      $integrity = [bool]$task.Result
      $checked = $true
    } catch {
      $checked = $false
      $integrity = $false
    }
    $metadataRead = $false
    $blockMapMember = $false
    $blockMapHashMethod = ''
    $blockMapSize = 0
    $blockMapBlocks = @()
    $manifestExecutable = $false
    $manifestAlias = $false
    if ($checked -and $integrity) {
      $location = [string]$pkg.InstalledLocation.Path
      if ([string]::IsNullOrWhiteSpace($location)) { throw 'location' }
      $settings = New-Object System.Xml.XmlReaderSettings
      $settings.DtdProcessing = [System.Xml.DtdProcessing]::Prohibit
      $settings.XmlResolver = $null
      $settings.MaxCharactersInDocument = 33554432
      $stage = 'block-map'
      $blockPath = [System.IO.Path]::Combine($location, 'AppxBlockMap.xml')
      $manifestPath = [System.IO.Path]::Combine($location, 'AppxManifest.xml')
      $reader = [System.Xml.XmlReader]::Create($blockPath, $settings)
      try {
        $blockDoc = New-Object System.Xml.XmlDocument
        $blockDoc.XmlResolver = $null
        $blockDoc.Load($reader)
      } finally { $reader.Close() }
      $blockMapHashMethod = [string]$blockDoc.DocumentElement.GetAttribute('HashMethod')
      $blockMatches = @()
      foreach ($fileNode in $blockDoc.SelectNodes("/*[local-name()='BlockMap']/*[local-name()='File']")) {
        $entry = [string]$fileNode.GetAttribute('Name')
        if ($entry) {
          $entry = $entry.Replace('\', '/')
          if ([string]::Equals($entry, 'wsb.exe', [StringComparison]::OrdinalIgnoreCase)) { $blockMatches += $fileNode }
        }
      }
      if ($blockMatches.Count -gt 1) { throw 'blockmap' }
      if ($blockMatches.Count -eq 1) {
        $blockMapMember = $true
        $entryNode = $blockMatches[0]
        $sizeText = [string]$entryNode.GetAttribute('Size')
        if (-not [string]::IsNullOrWhiteSpace($sizeText)) { $blockMapSize = [long]$sizeText }
        $blockNodes = @($entryNode.SelectNodes("./*[local-name()='Block']"))
        if ($blockNodes.Count -gt 4096) { throw 'blockmap' }
        $blockList = @()
        foreach ($blockNode in $blockNodes) {
          $hash = [string]$blockNode.GetAttribute('Hash')
          $blockSizeText = [string]$blockNode.GetAttribute('Size')
          $blockSize = 0
          if (-not [string]::IsNullOrWhiteSpace($blockSizeText)) { $blockSize = [long]$blockSizeText }
          $blockList += [pscustomobject][ordered]@{ hash = $hash; size = $blockSize }
        }
        $blockMapBlocks = @($blockList)
      }
      $stage = 'manifest'
      $reader = [System.Xml.XmlReader]::Create($manifestPath, $settings)
      try {
        $manifestDoc = New-Object System.Xml.XmlDocument
        $manifestDoc.XmlResolver = $null
        $manifestDoc.Load($reader)
      } finally { $reader.Close() }
      foreach ($execNode in $manifestDoc.SelectNodes("//*[@Executable or @Alias]")) {
        $entry = [string]$execNode.GetAttribute('Executable')
        if ($entry) {
          $entry = $entry.Replace('\', '/').TrimStart('/')
          if ([string]::Equals($entry, 'wsb.exe', [StringComparison]::OrdinalIgnoreCase)) { $manifestExecutable = $true }
        }
        $alias = [string]$execNode.GetAttribute('Alias')
        if ($alias) {
          $alias = $alias.Replace('\', '/').TrimStart('/')
          if ([string]::Equals($alias, 'wsb.exe', [StringComparison]::OrdinalIgnoreCase)) { $manifestAlias = $true }
        }
      }
      $metadataRead = $true
    }
    $stage = 'metadata'
    $packageVersion = $pkg.Id.Version
    $version = "$($packageVersion.Major).$($packageVersion.Minor).$($packageVersion.Build).$($packageVersion.Revision)"
    $records += [pscustomobject][ordered]@{
      id_name = $pName
      id_family_name = $pFamily
      id_full_name = [string]$pkg.Id.FullName
      id_publisher = [string]$pkg.Id.Publisher
      id_publisher_id = [string]$pkg.Id.PublisherId
      version = $version
      signature_kind = [string]$sig
      signature_kind_id = [int]$sig
      status_ok = $statusOK
      is_development_mode = [bool]$pkg.IsDevelopmentMode
      installed_location = [string]$pkg.InstalledLocation.Path
      content_integrity_checked = $checked
      content_integrity = $integrity
      content_metadata_read = $metadataRead
      block_map_member = $blockMapMember
      block_map_hash_method = $blockMapHashMethod
      block_map_size = $blockMapSize
      block_map_blocks = @($blockMapBlocks)
      manifest_executable = $manifestExecutable
      manifest_alias = $manifestAlias
    }
  }
  $stage = 'serialization'
  $result = [pscustomobject][ordered]@{
    schema = $schema
    ok = $true
    failure = ''
    packages = @($records)
  }
  [Console]::Out.Write((ConvertTo-Json -InputObject $result -Compress -Depth 8))
  exit 0
} catch {
  $result = [pscustomobject][ordered]@{
    schema = $schema
    ok = $false
    failure = $stage
    packages = @()
  }
  [Console]::Out.Write((ConvertTo-Json -InputObject $result -Compress -Depth 8))
  exit 1
}
`

var encodedStoreSandboxHelper = encodePowerShellScript(storeSandboxHelperScript)

func encodePowerShellScript(script string) string {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, len(units)*2)
	for index, unit := range units {
		binary.LittleEndian.PutUint16(raw[index*2:], unit)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// OpenSandboxLauncher holds one read-only, non-write-shared Windows handle
// from the physical path check through trust verification and caller use.
// The caller must retain the file until every session operation is finished.
func OpenSandboxLauncher(ctx context.Context, path string) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, fmt.Errorf("resolve Windows system directory: %w", err)
	}
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return nil, fmt.Errorf("resolve Program Files: %w", err)
	}
	root := filepath.Join(programs, "WindowsApps")
	origin, err := sandboxOriginAt(path, system, root)
	if err != nil {
		return nil, err
	}
	handle, err := openLockedCandidate(path)
	if err != nil {
		return nil, err
	}
	switch origin {
	case systemOrigin:
		if e := VerifyMicrosoftPublisher(path, "Microsoft Corporation", "Microsoft Windows"); e != nil {
			err = fmt.Errorf("Windows Sandbox system publisher verification failed: %w", e)
		}
	case storeOrigin:
		err = verifyLockedStoreLauncher(ctx, handle, path, root)
	default:
		err = errors.New("unknown Windows Sandbox installation origin")
	}
	if err == nil {
		_, err = windows.Seek(handle, 0, 0)
	}
	if err != nil {
		windows.CloseHandle(handle)
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

func verifyLockedStoreLauncher(ctx context.Context, handle windows.Handle, canonical, root string) error {
	if err := verifyPackageDirectory(root); err != nil {
		return fmt.Errorf("WindowsApps directory check: %w", err)
	}
	observation, err := inspectStoreSandboxPackages(ctx, WindowsSandboxStoreIdentity)
	if err != nil {
		return err
	}
	if len(observation.Packages) == 1 {
		if err := verifyPackageDirectory(observation.Packages[0].InstalledLocation); err != nil {
			return err
		}
	}
	if err := EvaluateStoreSandboxObservation(observation, canonical, root, WindowsSandboxStoreIdentity); err != nil {
		return err
	}
	return verifyStoreSandboxBlockMap(ctx, handle, observation.Packages[0])
}

func verifyStoreSandboxBlockMap(ctx context.Context, handle windows.Handle, pkg StoreSandboxPackage) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return fmt.Errorf("inspect locked candidate size: %w", err)
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	if size != pkg.BlockMapSize {
		return errors.New("locked candidate size does not match the validated package block map")
	}
	if _, err := windows.Seek(handle, 0, 0); err != nil {
		return fmt.Errorf("seek locked candidate: %w", err)
	}
	return verifyStoreSandboxBlockMapContent(ctx, pkg, func(offset int64, buffer []byte) error {
		if _, err := windows.Seek(handle, offset, 0); err != nil {
			return err
		}
		done := uint32(0)
		if err := windows.ReadFile(handle, buffer, &done, nil); err != nil {
			return err
		}
		if int(done) != len(buffer) {
			return errors.New("short read from locked candidate")
		}
		return nil
	})
}

func verifyPackageDirectory(location string) error {
	canonical, err := canonicalWindowsPath(location)
	if err != nil {
		return fmt.Errorf("package installed location is not canonical: %w", err)
	}
	attrs, err := windowsFileAttributes(canonical)
	if err != nil {
		return fmt.Errorf("inspect package installed location: %w", err)
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return errors.New("package installed location is not a plain directory")
	}
	return nil
}

func openLockedCandidate(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, fmt.Errorf("Windows Sandbox launcher read lock: %w", err)
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		_ = windows.CloseHandle(handle)
		return 0, fmt.Errorf("inspect locked candidate: %w", err)
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		_ = windows.CloseHandle(handle)
		return 0, errors.New("candidate Windows Sandbox executable is a reparse point or directory")
	}
	final, err := finalPathByHandle(handle)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return 0, err
	}
	if !strings.EqualFold(final, path) {
		_ = windows.CloseHandle(handle)
		return 0, errors.New("candidate Windows Sandbox executable does not match its canonical final path")
	}
	return handle, nil
}

func finalPathByHandle(handle windows.Handle) (string, error) {
	buffer := make([]uint16, 32768)
	count, err := windows.GetFinalPathNameByHandle(handle, &buffer[0], uint32(len(buffer)), 0)
	if err != nil {
		return "", fmt.Errorf("resolve locked candidate path: %w", err)
	}
	if count == 0 || int(count) >= len(buffer) {
		return "", errors.New("resolve locked candidate path: result too long")
	}
	value := windows.UTF16ToString(buffer[:count])
	if strings.HasPrefix(value, `\\?\UNC\`) {
		value = `\\` + strings.TrimPrefix(value, `\\?\UNC\`)
	} else if strings.HasPrefix(value, `\\?\`) {
		value = strings.TrimPrefix(value, `\\?\`)
	} else {
		return "", errors.New("locked candidate path is not a normalized drive path")
	}
	return canonicalWindowsPath(value)
}

func windowsFileAttributes(path string) (uint32, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.GetFileAttributes(name)
}

func inspectStoreSandboxPackages(ctx context.Context, expected StorePackageIdentity) (StoreSandboxObservation, error) {
	if expected.Name == "" || expected.FamilyName == "" {
		return StoreSandboxObservation{}, errors.New("Store package expected identity is incomplete")
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return StoreSandboxObservation{}, fmt.Errorf("resolve Windows system directory: %w", err)
	}
	windowsDir, err := windows.GetWindowsDirectory()
	if err != nil {
		return StoreSandboxObservation{}, fmt.Errorf("resolve Windows directory: %w", err)
	}
	helper := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	if err := verifyFixedHelper(helper, system); err != nil {
		return StoreSandboxObservation{}, err
	}
	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, helper, "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodedStoreSandboxHelper)
	cmd.Dir = system
	cmd.Env = []string{
		"PATH=" + system,
		"SystemRoot=" + windowsDir,
		"windir=" + windowsDir,
		"TEMP=" + filepath.Join(windowsDir, "Temp"),
		"TMP=" + filepath.Join(windowsDir, "Temp"),
		"VROOLI_WINTRUST_PACKAGE_NAME=" + expected.Name,
		"VROOLI_WINTRUST_PACKAGE_FAMILY=" + expected.FamilyName,
	}
	for _, name := range []string{"SystemDrive", "ProgramData", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "CommonProgramFiles", "CommonProgramFiles(x86)", "CommonProgramW6432", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "LOCALAPPDATA", "APPDATA", "COMPUTERNAME", "USERNAME"} {
		if value := os.Getenv(name); value != "" {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	cmd.WaitDelay = 2 * time.Second
	stdout := &cappedBuffer{limit: 1 << 20}
	stderr := &cappedBuffer{limit: 64 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return StoreSandboxObservation{}, ctx.Err()
	}
	if runCtx.Err() != nil {
		return StoreSandboxObservation{}, errors.New("Microsoft Store package inspection timed out")
	}
	if stdout.overflow {
		return StoreSandboxObservation{}, errors.New("Microsoft Store package inspection output exceeded its limit")
	}
	if err != nil {
		if len(stdout.bytes()) != 0 {
			if _, parseErr := ParseStoreSandboxObservation(stdout.bytes()); parseErr != nil {
				return StoreSandboxObservation{}, parseErr
			}
		}
		return StoreSandboxObservation{}, fmt.Errorf("Microsoft Store package inspection failed: %w", err)
	}
	return ParseStoreSandboxObservation(stdout.bytes())
}

func verifyFixedHelper(helper, system string) error {
	rel, err := filepath.Rel(system, helper)
	if err != nil || !filepath.IsLocal(rel) {
		return errors.New("fixed Windows PowerShell helper is outside the system directory")
	}
	attrs, err := windowsFileAttributes(helper)
	if err != nil {
		return errors.New("fixed Windows PowerShell helper is unavailable")
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return errors.New("fixed Windows PowerShell helper is a reparse point or directory")
	}
	physical, err := filepath.EvalSymlinks(helper)
	if err != nil || !strings.EqualFold(physical, helper) {
		return errors.New("fixed Windows PowerShell helper is not canonical")
	}
	return nil
}

type cappedBuffer struct {
	data     []byte
	limit    int
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - len(b.data)
	if remaining > 0 {
		if len(p) > remaining {
			b.data = append(b.data, p[:remaining]...)
			b.overflow = true
		} else {
			b.data = append(b.data, p...)
		}
	} else if len(p) > 0 {
		b.overflow = true
	}
	return len(p), nil
}

func (b *cappedBuffer) bytes() []byte {
	return b.data
}
