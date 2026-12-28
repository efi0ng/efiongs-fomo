# The Factory's first download, for a checkout with no .fomo-bin\fomo.exe. Save it to a file, then run the file, so a
# failed download fails the caller:
#
#   Invoke-WebRequest -UseBasicParsing https://github.com/efi0ng/efiongs-fomo/releases/latest/download/first-download.ps1 -OutFile first-download.ps1
#   powershell -NoProfile -ExecutionPolicy Bypass -File first-download.ps1 [CHECKOUT]     (or pwsh)
#
# It fetches `fomo` of the newest suite release, refuses it unless its sha256 is the one in that release's manifest.json,
# and runs `fomo fomo-agents install [CHECKOUT]`, which places .fomo\ and .fomo-bin\fomo.exe. With no CHECKOUT that is
# the git top level of the current folder; a checkout with no .git has to be named. Any failure is a terminating error.
param([string]$Checkout)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$releases = 'https://github.com/efi0ng/efiongs-fomo/releases'

$arguments = @('fomo-agents', 'install')
if ($Checkout) {
    # Without a trailing separator: Windows PowerShell would pass one before the closing quote of a path with spaces.
    $arguments += (Resolve-Path -LiteralPath $Checkout).ProviderPath.TrimEnd('\', '/')
}
if ($env:PROCESSOR_ARCHITECTURE -ne 'AMD64') { throw "first-download: no fomo for $env:PROCESSOR_ARCHITECTURE" }

$content = (Invoke-WebRequest -UseBasicParsing "$releases/latest/download/manifest.json").Content
if ($content -is [byte[]]) { $content = [Text.Encoding]::UTF8.GetString($content) }
$manifest = $content | ConvertFrom-Json
$file = $manifest.tools.fomo.files.'windows-amd64'
if (-not $file) { throw "first-download: suite $($manifest.suite) has no fomo for windows-amd64" }

$work = Join-Path ([IO.Path]::GetTempPath()) ('fomo-' + [guid]::NewGuid().ToString('N'))
$program = Join-Path $work 'bin\fomo.exe'
New-Item -ItemType Directory -Path (Split-Path $program) | Out-Null
try {
    Invoke-WebRequest -UseBasicParsing "$releases/download/$($manifest.suite)/$($file.name)" -OutFile $program
    # Not Get-FileHash: Windows PowerShell started from PowerShell 7 can fail to load it.
    $bytes = [IO.File]::ReadAllBytes($program)
    $got = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($bytes)).Replace('-', '').ToLowerInvariant()
    if ($got -ne $file.sha256) { throw "first-download: refused $($file.name): its sha256 is $got, the manifest says $($file.sha256)" }
    # Continue: with Stop, Windows PowerShell ends the script at the program's first redirected line on stderr.
    $ErrorActionPreference = 'Continue'
    & $program @arguments
    if ($LASTEXITCODE -ne 0) { throw "first-download: fomo-agents install exited $LASTEXITCODE" }
}
finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}
