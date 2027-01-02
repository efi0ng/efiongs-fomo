<#
One-time set-up of the local account that runs agent sessions on this Windows machine, carried and run by
`dev-pod target new-account`. Run in an elevated PowerShell 7 window; safe to run again: each part checks before it changes
anything. -DryRun needs no administrator and changes nothing. It never prints the password or a key, and it removes nothing.
It makes only the account, its profile, the work folder and the two key files, and changes no rights on a folder or file it did
not make. Its last lines are FOMO-ENTRY lines that dev-pod turns into the machine file's [[targets]] entry.
#>
param(
    [Parameter(Mandatory)][string]$UserName,
    [Parameter(Mandatory)][string]$WorkRoot,
    [switch]$ExcludeFromDefender,
    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# The key goes in the Factory's keys folder, keys/<target> (the target is named after the user), which the deny rules cover.
$KeyFile = Join-Path $env:LOCALAPPDATA "efiongs-fomo\keys\$UserName"
# The last check's one ssh login pins the host in a file of its own, removed after it: sessions use the machine file's.
$KnownHosts = Join-Path ([IO.Path]::GetTempPath()) "new-account-known_hosts-$([guid]::NewGuid().ToString('N'))"
$Owner = [Security.Principal.WindowsIdentity]::GetCurrent().Name
$IsAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
$Problems = [System.Collections.Generic.List[string]]::new()
$SshDir = Join-Path $env:ProgramData 'ssh'
$HostKeyFile = Join-Path $SshDir 'ssh_host_ed25519_key.pub'

function Invoke-Change([string]$What, [scriptblock]$Action) {
    if ($DryRun) { Write-Host "  would: $What"; return }
    Write-Host "  doing: $What"
    & $Action
}

function Invoke-IcaclsCommand([string[]]$Arguments) {
    $out = & icacls.exe @Arguments 2>&1
    if ($LASTEXITCODE -ne 0) { throw "icacls $($Arguments -join ' ') failed: $($out | Select-Object -Last 2)" }
}

function Get-AccountSid {
    try { ([Security.Principal.NTAccount]"$env:COMPUTERNAME\$UserName").Translate([Security.Principal.SecurityIdentifier]).Value } catch { $null }
}

function Get-ProfilePath([string]$Sid, [int]$Tries = 1) {
    # The account's profile folder, or $null when Windows has none for it yet (the registry, not WMI).
    if (-not $Sid) { return $null }
    for ($i = 1; $i -le $Tries; $i++) {
        $entry = Get-ItemProperty -Path "HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\$Sid" -Name ProfileImagePath -ErrorAction SilentlyContinue
        if ($entry) { return $entry.ProfileImagePath }
        if ($i -lt $Tries) { Start-Sleep -Seconds 1 }
    }
    return $null
}

function Get-RandomPassword {
    $bytes = [byte[]]::new(36)
    [Security.Cryptography.RandomNumberGenerator]::Fill($bytes)
    return ([Convert]::ToBase64String($bytes) -replace '[+/=]', 'x') + 'aA1!'
}

function Get-SshPort {
    $config = Join-Path $SshDir 'sshd_config'
    if (Test-Path -LiteralPath $config) {
        $line = Select-String -LiteralPath $config -Pattern '^\s*Port\s+(\d+)\s*$' | Select-Object -First 1
        if ($line) { return [int]$line.Matches[0].Groups[1].Value }
    }
    return 22
}

if (-not $DryRun -and -not $IsAdmin) { throw 'Run this in an elevated PowerShell window (Run as administrator), or add --dry-run to see what it would do.' }
Write-Host "Account set-up: user $UserName, work folder $WorkRoot, owner $Owner$(if ($DryRun) { ' (dry run: nothing changes)' })"

# 0. The account is a standard user: an existing one that is an administrator is refused before anything changes.
$existing = Get-AccountSid
if ($existing -and (Get-LocalGroupMember -SID 'S-1-5-32-544' -ErrorAction Stop | Where-Object { $_.SID.Value -eq $existing })) {
    throw "$UserName is a member of the Administrators group; agent sessions run as a standard user. Use another account name, or take it out of the group yourself."
}

# 1. The ssh server.
Write-Host '1. OpenSSH server'
$sshd = Get-Service sshd -ErrorAction SilentlyContinue
if (-not $sshd) {
    if (-not $DryRun) { throw 'The OpenSSH Server service (sshd) is not installed: Settings > System > Optional features > OpenSSH Server.' }
    Write-Host '  would: stop here, the OpenSSH Server service (sshd) is not installed (Settings > System > Optional features > OpenSSH Server)'
}
elseif ($sshd.Status -ne 'Running') {
    Invoke-Change 'start sshd and set it to start automatically' { Set-Service sshd -StartupType Automatic; Start-Service sshd }
}
else { Write-Host '  ok: sshd is running' }

# 2. The owner's key for the account.
Write-Host '2. ssh key'
if (Test-Path -LiteralPath $KeyFile) { Write-Host "  ok: $KeyFile exists" }
else {
    Invoke-Change "make $KeyFile (ed25519, no passphrase) readable by $Owner only" {
        New-Item -ItemType Directory -Force -Path (Split-Path $KeyFile) | Out-Null
        & ssh-keygen.exe -q -t ed25519 -N '' -C $UserName -f $KeyFile
        if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $KeyFile)) { throw 'ssh-keygen did not make the key' }
        Invoke-IcaclsCommand @($KeyFile, '/inheritance:r', '/grant:r', "${Owner}:F")
        Invoke-IcaclsCommand @($KeyFile, '/setowner', $Owner)
    }
}

# 3. The account and its profile.
Write-Host '3. Account'
$sid = Get-AccountSid
$password = $null
if ($sid) { Write-Host "  ok: $UserName exists" }
else {
    Invoke-Change "create standard user $UserName (a random password, never shown), password never expires" {
        $script:password = Get-RandomPassword
        $computer = [ADSI]"WinNT://$env:COMPUTERNAME,computer"
        $user = $computer.Create('User', $UserName)
        $user.SetPassword($script:password)
        $user.Put('Description', 'Agent sessions; ssh key logins only')
        $user.SetInfo()
        $user.Put('UserFlags', [int]$user.UserFlags.Value -bor 0x10000 -bor 0x40)  # password never expires, cannot change it
        $user.SetInfo()
        $usersGroup = ([Security.Principal.SecurityIdentifier]'S-1-5-32-545').Translate([Security.Principal.NTAccount]).Value.Split('\')[-1]
        $group = [ADSI]"WinNT://$env:COMPUTERNAME/$usersGroup,group"
        if (-not ($group.Invoke('Members') | Where-Object { $_.GetType().InvokeMember('Name', 'GetProperty', $null, $_, $null) -eq $UserName })) {
            $group.Add("WinNT://$env:COMPUTERNAME/$UserName,user")
        }
    }
    $sid = Get-AccountSid
}
$hideKey = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon\SpecialAccounts\UserList'
$hidden = [bool](Get-ItemProperty -Path $hideKey -Name $UserName -ErrorAction SilentlyContinue)
if ($hidden) { Write-Host '  ok: hidden from the sign-in screen' }
else {
    Invoke-Change 'hide it from the sign-in screen' {
        if (-not (Test-Path -LiteralPath $hideKey)) { New-Item -Path $hideKey | Out-Null }  # -Force on a key that exists would empty it of the other accounts' values
        New-ItemProperty -Path $hideKey -Name $UserName -PropertyType DWord -Value 0 -Force | Out-Null
    }
}
$profilePath = Get-ProfilePath $sid
if ($profilePath) { Write-Host "  ok: profile $profilePath" }
else {
    Invoke-Change "create its profile (one hidden sign-in as $UserName)" {
        if (-not $script:password) {  # an account made earlier: its password is unknown, so it gets a new random one
            $script:password = Get-RandomPassword
            ([ADSI]"WinNT://$env:COMPUTERNAME/$UserName,user").SetPassword($script:password)
        }
        $cred = [pscredential]::new("$env:COMPUTERNAME\$UserName", [Net.NetworkCredential]::new('', $script:password).SecurePassword)
        Start-Process -FilePath "$env:SystemRoot\System32\cmd.exe" -ArgumentList '/c', 'exit' -Credential $cred -LoadUserProfile -WorkingDirectory $env:SystemRoot -WindowStyle Hidden -Wait
        $script:profilePath = Get-ProfilePath $sid -Tries 10
        if (-not $script:profilePath) { throw "Windows did not create a profile for $UserName" }
    }
}
$script:password = $null

# 4. authorized_keys.
Write-Host '4. authorized_keys'
if (-not $profilePath) { Write-Host '  would: put the key in .ssh\authorized_keys once the profile exists' }
else {
    $userSsh = Join-Path $profilePath '.ssh'
    $authorized = Join-Path $userSsh 'authorized_keys'
    $publicKey = if (Test-Path -LiteralPath "$KeyFile.pub") { (Get-Content -LiteralPath "$KeyFile.pub" -Raw).Trim() } else { $null }
    $present = $null  # $null: the file cannot be read without admin rights (a dry run)
    try { $present = $publicKey -and (Test-Path -LiteralPath $authorized) -and ((Get-Content -LiteralPath $authorized -ErrorAction Stop) -contains $publicKey) }
    catch [UnauthorizedAccessException] { if (-not $DryRun) { throw } }
    if ($null -eq $present) { Write-Host '  skip: cannot read authorized_keys without admin rights' }
    elseif ($present) { Write-Host '  ok: key present' }
    else {
        Invoke-Change "put the key's public half in $authorized (rights for the account, SYSTEM and Administrators only, on what it makes)" {
            $publicKey = (Get-Content -LiteralPath "$KeyFile.pub" -Raw).Trim()
            $newDir = -not (Test-Path -LiteralPath $userSsh)
            $newFile = -not (Test-Path -LiteralPath $authorized)
            if ($newDir) { New-Item -ItemType Directory -Force -Path $userSsh | Out-Null }
            if ($newFile) { Set-Content -LiteralPath $authorized -Value $publicKey -Encoding ascii }
            else { Add-Content -LiteralPath $authorized -Value $publicKey -Encoding ascii }  # an older key stays; its rights are not touched
            foreach ($p in @(@($userSsh, $newDir), @($authorized, $newFile))) {
                if (-not $p[1]) { continue }
                Invoke-IcaclsCommand @($p[0], '/inheritance:r', '/grant:r', "${UserName}:F", '*S-1-5-18:F', '*S-1-5-32-544:F')
                Invoke-IcaclsCommand @($p[0], '/setowner', $UserName)
            }
        }
    }
}

# 5. The work folder.
Write-Host '5. Work folder'
if (Test-Path -LiteralPath $WorkRoot) { Write-Host "  ok: $WorkRoot exists (left as it is)" }
else { Invoke-Change "make ${WorkRoot}: full rights for $UserName, SYSTEM and Administrators, read for $Owner, nothing inherited" {
    New-Item -ItemType Directory -Force -Path $WorkRoot | Out-Null
    Invoke-IcaclsCommand @($WorkRoot, '/inheritance:r', '/grant:r', "${UserName}:(OI)(CI)F", '*S-1-5-18:(OI)(CI)F', '*S-1-5-32-544:(OI)(CI)F', "${Owner}:(OI)(CI)RX")
    Invoke-IcaclsCommand @($WorkRoot, '/setowner', $UserName)
} }
$excluded = $false
try { $excluded = @((Get-MpPreference -ErrorAction Stop).ExclusionPath) -contains $WorkRoot } catch { $excluded = $false }  # Defender absent: the exclusion below then fails by name when asked for
if ($excluded) { Write-Host "  ok: $WorkRoot is excluded from Defender scans" }
elseif ($ExcludeFromDefender) { Invoke-Change "exclude $WorkRoot from Defender scans" { Add-MpPreference -ExclusionPath $WorkRoot } }
else { Write-Host "  note: $WorkRoot is scanned by Defender; --exclude-defender excludes it (builds and tests run much slower scanned)" }

# 6. Checks.
Write-Host '6. Checks'
$port = Get-SshPort
if ($DryRun) { Write-Host '  would: log in by ssh as the account' }
else {
    # ssh splits this option's value at spaces: the path is in double quotes inside it (a user name can hold a space).
    $ssh = @('-i', $KeyFile, '-p', $port, '-o', 'BatchMode=yes', '-o', 'IdentitiesOnly=yes', '-o', 'StrictHostKeyChecking=accept-new', '-o', 'LogLevel=ERROR', '-o', "UserKnownHostsFile=`"$($KnownHosts -replace '\\', '/')`"", "$UserName@localhost")
    try { $who = & ssh.exe @ssh 'whoami' 2>&1 }
    finally { Remove-Item -LiteralPath $KnownHosts -Force -ErrorAction SilentlyContinue }
    if ($LASTEXITCODE -eq 0 -and "$who".Trim().EndsWith("\$UserName")) { Write-Host "  ok: ssh login answers as $("$who".Trim())" }
    else { $Problems.Add("ssh login as $UserName failed: $("$who" | Select-Object -Last 1)") }
}

# The machine file's entry: dev-pod reads these lines. The host key is the public half of the ssh server's own key.
$hostKey = $null
if (Test-Path -LiteralPath $HostKeyFile) {
    try { $hostKey = ((Get-Content -LiteralPath $HostKeyFile -Raw -ErrorAction Stop).Trim() -split '\s+' | Select-Object -First 2) -join ' ' }
    catch [UnauthorizedAccessException] {
        if (-not $DryRun) { throw }
        Write-Host "  skip: cannot read the ssh server's host key without admin rights; the real run prints it"
    }
}
[Console]::Out.WriteLine("FOMO-ENTRY`taddress`t$([Net.Dns]::GetHostName())")
[Console]::Out.WriteLine("FOMO-ENTRY`tport`t$port")
[Console]::Out.WriteLine("FOMO-ENTRY`tkey_file`t$KeyFile")
if ($hostKey) { [Console]::Out.WriteLine("FOMO-ENTRY`thost_key`t$hostKey") }

if ($Problems.Count) {
    Write-Host 'Done, with problems:'
    $Problems | ForEach-Object { Write-Host "  - $_" }
    exit 1
}
Write-Host "Done$(if ($DryRun) { ' (dry run)' })."
