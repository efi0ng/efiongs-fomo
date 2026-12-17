# fomo-session.ps1 HARNESS -PromptFile FILE [-Products "NAME=DIR|NAME=DIR"] [-Cwd DIR] [-ProgressToken FILE]
# One agent session on a Windows target, with each product's session hooks around it. Placed by dev-pod, run by PowerShell 7:
#   pwsh -NoProfile -File fomo-session.ps1 claude -PromptFile F -Products "repo:.=C:\clone" -Cwd C:\clone
#   -Products   the products' clones (NAME is repo:root, DIR the clone on this machine), in the order the hooks run; "|" cannot be
#               in a Windows path, so it separates them
#   -Cwd        where the harness starts (default: the first product's clone)
#   -ProgressToken  a file the session's progress reporting reads: exported as FOMO_PROGRESS_TOKEN_FILE
# The hooks are the [account] table of each product's factory.toml, read through `fomo-agents hook`: each runs as a process of its
# own in the product's clone with FOMO_PLACE=target, session_before in the products' order before the harness and session_after
# in the reverse order when it exits, whatever its exit (a console window closed by hand ends the launcher with no chance to run it).
# A failing hook warns and the session goes on. Variables here never share a name with a parameter: PowerShell ignores case.
param(
    [Parameter(Mandatory, Position = 0)][ValidateSet('claude', 'pi', 'opencode')][string]$Harness,
    [Parameter(Mandatory)][string]$PromptFile,
    [string]$Products,
    [string]$Cwd,
    [string]$ProgressToken
)
$ErrorActionPreference = 'Stop'
$PSNativeCommandArgumentPassing = 'Standard'
$modelFile = __MODEL_FILE__
$pathFirst = @(__PATH_FIRST__)
$tempFolder = __TEMP__
$env:FOMO_PLACE = 'target'

function Write-Say([string]$Line) { [Console]::Error.WriteLine("fomo-session: $Line") }

$entries = @()
foreach ($item in ($Products -split '\|')) {
    if ($item -eq '') { continue }
    $at = $item.IndexOf('=')
    if ($at -lt 0) { Write-Say "-Products takes NAME=DIR entries, not '$item'"; exit 2 }
    $entries += [pscustomobject]@{ Name = $item.Substring(0, $at); Dir = $item.Substring($at + 1) }
}
if ($entries.Count -eq 0) { Write-Say 'no product: give -Products NAME=DIR'; exit 2 }
$reversed = @($entries[($entries.Count - 1)..0])
$work = if ($Cwd) { $Cwd } else { $entries[0].Dir }
if (-not (Test-Path -LiteralPath $work -PathType Container)) { Write-Say "the folder $work does not exist"; exit 1 }
Set-Location -LiteralPath $work
# The target's pinned harnesses first, so an updated one is the one that starts.
$env:PATH = (@($pathFirst) + @($env:PATH) | Where-Object { $_ }) -join ';'
New-Item -ItemType Directory -Force -Path $tempFolder | Out-Null
$env:TEMP = $env:TMP = $tempFolder
if ($ProgressToken) { $env:FOMO_PROGRESS_TOKEN_FILE = $ProgressToken }
if (-not (Get-Command fomo-agents -ErrorAction SilentlyContinue)) { Write-Say 'fomo-agents is not on the PATH'; exit 1 }
if (-not (Test-Path -LiteralPath $PromptFile)) { Write-Say "no first prompt at $PromptFile"; exit 1 }
# How an agent asks the owner: the placed skill's file, appended to the system prompt.
$format = Join-Path $work '.fomo\skills\efiongs-fomo-linear\references\needs-you-format.md'
if (-not (Test-Path -LiteralPath $format)) { Write-Say "$format is missing: place it with: fomo-agents install"; exit 1 }
$formatText = Get-Content -Raw -Encoding utf8 -LiteralPath $format
$first = Get-Content -Raw -Encoding utf8 -LiteralPath $PromptFile
$shell = (Get-Process -Id $PID).Path

# The model file's KEY=VALUE lines go into the environment for the harness only: hooks run before and after, without them.
$loaded = [ordered]@{}
function Use-ModelFile {
    if (-not (Test-Path -LiteralPath $modelFile)) { return }
    foreach ($row in [IO.File]::ReadAllLines($modelFile)) {
        if ($row -match '^([A-Za-z_][A-Za-z0-9_]*)=(.*)$') {
            if (-not $loaded.Contains($Matches[1])) { $loaded[$Matches[1]] = [Environment]::GetEnvironmentVariable($Matches[1]) }
            [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2])
        }
    }
}
function Clear-ModelFile {
    foreach ($key in @($loaded.Keys)) { [Environment]::SetEnvironmentVariable($key, $loaded[$key]) }
    $loaded.Clear()
}

if ($Harness -eq 'opencode') {
    # Without its model list OpenCode quietly takes another model: stop when the list lacks the one factory.toml names
    # (written without a ":level" suffix, which the list does not show).
    $model = & fomo-agents model opencode
    if ($LASTEXITCODE -ne 0) { exit 1 }
    $model = ("$model" -split ':')[0].Trim()
    if ($model) {
        Use-ModelFile
        try { $listed = @(& opencode models --standalone) } finally { Clear-ModelFile }
        if ($listed -notcontains $model) { Write-Say "OpenCode does not list $model"; exit 1 }
    }
}

# One product's hook, run in its clone as a process of its own with no input. A failure only warns.
function Invoke-Hook([string]$Name, $Product) {
    $of = if ($Product.Name) { " of $($Product.Name)" } else { '' }
    if (-not (Test-Path -LiteralPath $Product.Dir -PathType Container)) { Write-Say "warning: the clone $($Product.Dir) does not exist, so the $Name hook$of did not run"; return }
    try {
        Push-Location -LiteralPath $Product.Dir
        try {
            $command = & fomo-agents hook $Name --config (Join-Path $Product.Dir 'factory.toml')
            if ($LASTEXITCODE -ne 0) { Write-Say "warning: the $Name hook$of could not be read; the session goes on"; return }
            $command = ($command -join "`n").Trim()
            if (-not $command) { return }
            $null | & $shell -NoProfile -NonInteractive -Command $command | Out-Host
            if ($LASTEXITCODE -ne 0) { Write-Say "warning: the $Name hook$of failed (exit $LASTEXITCODE); the session goes on" }
        } finally { Pop-Location }
    } catch { Write-Say "warning: the $Name hook$of did not run ($($_.Exception.GetType().Name)); the session goes on" }
}

$fomoFolder = Join-Path $HOME '.fomo'
try {
    New-Item -ItemType Directory -Force -Path $fomoFolder | Out-Null
    [IO.File]::WriteAllText((Join-Path $fomoFolder 'session-harness'), "$Harness`n")
} catch { Write-Say 'warning: the harness file could not be written' }
$status = 1
try {
    foreach ($product in $entries) { Invoke-Hook 'session_before' $product }
    Use-ModelFile
    switch ($Harness) {
        # --disallowedTools takes a list: with the "=" it cannot swallow the prompt.
        'claude' { & fomo-agents run claude -- --permission-mode auto --append-system-prompt $formatText '--disallowedTools=AskUserQuestion' $first }
        'pi' { & fomo-agents run pi -- --approve --append-system-prompt $formatText $first }
        'opencode' { & fomo-agents run opencode -- --standalone --prompt $first }
    }
    $status = $LASTEXITCODE
} finally {
    Clear-ModelFile
    foreach ($product in $reversed) { Invoke-Hook 'session_after' $product }
}
exit $status
