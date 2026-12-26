#Requires -RunAsAdministrator
#Requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$AgentSID,
    [Parameter(Mandatory)][ValidateRange(1024,65535)][int]$Port,
    [switch]$Install
)
$ErrorActionPreference = "Stop"
if (-not $Install) { throw "Explicit -Install is required to create the service account." }
$account = 'VrooliVault'
$taskName = 'Vrooli Private Vault'
$root = Join-Path $env:ProgramFiles 'VrooliVault'
$statePath = Join-Path $root 'state'
$binary = Join-Path $root 'secrets-manager-api.exe'
$agent = [System.Security.Principal.SecurityIdentifier]::new($AgentSID)
$null = $agent.Translate([System.Security.Principal.NTAccount])
if ((Test-Path $root) -or (Get-LocalUser -Name $account -ErrorAction SilentlyContinue) -or (Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue)) {
    throw 'Use a clean installation. Preserve existing accounts and data.'
}
if (!(Test-Path "$PSScriptRoot\secrets-manager-api.exe") -or !(Test-Path "$PSScriptRoot\ui\index.html")) { throw 'Build the full package first.' }
if (Get-ChildItem $PSScriptRoot -Recurse -Attributes ReparsePoint) { throw 'Links in the package are forbidden.' }
$first = Read-Host 'New vault passphrase (12 to 72 UTF-8 bytes)' -AsSecureString
$again = Read-Host 'Repeat passphrase' -AsSecureString
$phrase = [System.Net.NetworkCredential]::new('', $first).Password
if ($phrase -cne [System.Net.NetworkCredential]::new('', $again).Password -or [Text.Encoding]::UTF8.GetByteCount($phrase.Trim()) -lt 12 -or [Text.Encoding]::UTF8.GetByteCount($phrase) -gt 72) {
    throw 'Passphrase mismatch or invalid length.'
}
$bytes = New-Object byte[] 32
$rng = [Security.Cryptography.RandomNumberGenerator]::Create()
$rng.GetBytes($bytes)
$rng.Dispose()
$random = [Convert]::ToBase64String($bytes) + 'aA1!'
$password = ConvertTo-SecureString -AsPlainText $random -Force
$user = New-LocalUser -Name $account -Password $password -AccountNeverExpires -PasswordNeverExpires -UserMayNotChangePassword
$sid = $user.SID.Value
$null = New-Item -ItemType Directory -Path $root
Copy-Item "$PSScriptRoot\secrets-manager-api.exe" $binary
Copy-Item "$PSScriptRoot\ui" "$root\ui" -Recurse
$null = New-Item -ItemType Directory -Path $statePath
$acl = [Security.AccessControl.DirectorySecurity]::new()
$acl.SetAccessRuleProtection($true,$false)
foreach ($principal in @($user.SID,[System.Security.Principal.SecurityIdentifier]::new('S-1-5-18'))) {
    $acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($principal,'FullControl','ContainerInherit,ObjectInherit','None','Allow'))
}
$acl.SetOwner($user.SID)
Set-Acl -Path $statePath -AclObject $acl
$environment = @{
    APP_DATA_DIR = $statePath
    API_PORT = "$Port"
    SECRETS_MANAGER_VAULT_UI = "$root\ui"
    SECRETS_MANAGER_VAULT_ACCOUNT = $sid
    SECRETS_MANAGER_AGENT_ACCOUNT = $AgentSID
}
# Create the custody file under the service SID. The phrase travels only by pipe.
$info = [Diagnostics.ProcessStartInfo]::new($binary,'vault-init')
$info.UserName = $account
$info.Domain = $env:COMPUTERNAME
$info.Password = $password
$info.WorkingDirectory = $root
$info.UseShellExecute = $false
$info.RedirectStandardInput = $true
$info.LoadUserProfile = $true
foreach ($entry in $environment.GetEnumerator()) { $info.EnvironmentVariables[$entry.Key] = $entry.Value }
$process = [Diagnostics.Process]::Start($info)
$payload = [Text.Encoding]::UTF8.GetBytes($phrase)
$process.StandardInput.BaseStream.Write($payload,0,$payload.Length)
$process.StandardInput.Close()
[Array]::Clear($payload,0,$payload.Length)
$phrase = $null
$process.WaitForExit()
if ($process.ExitCode -ne 0) { throw 'Initialization failed. Preserve any partial state and review its permissions.' }
$lines = foreach ($entry in $environment.GetEnumerator()) {
    '$env:' + $entry.Key + " = '" + $entry.Value.Replace("'","''") + "'"
}
$lines += '& "$PSScriptRoot\secrets-manager-api.exe" vault-serve'
$lines += 'exit $LASTEXITCODE'
$lines | Set-Content -Encoding UTF8 "$root\start.ps1"
$action = New-ScheduledTaskAction -Execute "$PSHOME\powershell.exe" -Argument ('-NonInteractive -NoProfile -File "' + $root + '\start.ps1"') -WorkingDirectory $root
$trigger = New-ScheduledTaskTrigger -AtStartup
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartInterval (New-TimeSpan -Minutes 1) -RestartCount 3
$null = Register-ScheduledTask -TaskName $taskName -Action $action -Settings $settings -Trigger $trigger -User "$env:COMPUTERNAME\$account" -Password $random -RunLevel Limited
$random = $null
Start-ScheduledTask -TaskName $taskName
Write-Output "Check http://127.0.0.1:$Port/health before opening http://127.0.0.1:$Port/"
