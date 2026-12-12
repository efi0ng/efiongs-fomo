# efiongs-fomo-pm: one read-only check (section 5, steps 1 to 3), so a check is one command that one
# allow rule covers and never stops at a permission prompt. Changes nothing anywhere.
# Project facts come in as parameters (from the project's pm card or AGENTS.md); nothing project-specific lives here.
# PowerShell 7 (pwsh): Windows only for now (the owner does not use PowerShell on macOS or Linux); a portable form is still to do.
param(
    [Parameter(Mandatory)] [string] $Space,      # Herdr space name: sessions whose `where` starts "<Space> / "
    [Parameter(Mandatory)] [string] $Checkout,   # the project's checkout: git fetch/log there, the Linear client runs from it
    [string] $Branch = 'master',                 # the default branch
    [string] $Repo,                              # GitHub owner/name for gh; omit to use the checkout's own
    [string] $Python = 'python',                 # interpreter for the Linear client
    [string] $Client = (Join-Path $PSScriptRoot '../../efiongs-fomo-linear/scripts/linear.py'),  # the sibling skill's client
    [string] $Team,                              # Linear team key; omit to skip the Linear lists
    [string] $Label,                             # optional label every list filters on
    [string[]] $Status = @('In Progress', 'In Review')
)
$ErrorActionPreference = 'Continue'

# Runs the Linear client and returns its output lines. After a failure (a command that cannot start, or
# a non-zero exit) it sets $script:Failed to FAILED with a one-line reason, so an empty list never hides
# that Linear was not reached, and one failed list never stops the next.
function Invoke-Linear([string] $Python, [string] $Client, [string[]] $ClientArgs) {
    $global:LASTEXITCODE = 0
    $script:Failed = $null
    try {
        $all = @(& $Python $Client @ClientArgs 2>&1)
        if ($LASTEXITCODE -ne 0) {
            $errText = @($all | Where-Object { $_ -is [System.Management.Automation.ErrorRecord] } | ForEach-Object { "$_" })
            $reason = "client exit $LASTEXITCODE" + $(if ($errText) { ": $($errText[-1])" } else { '' })
        }
    } catch {
        $reason = $_.Exception.Message
    }
    if ($reason) { $script:Failed = "FAILED: $(($reason -split "`r?`n")[0])"; return }
    $all | Where-Object { $_ -isnot [System.Management.Automation.ErrorRecord] }
}

# Prints a client list; the client's own text says "(no issues)" when empty.
function Show-List([string] $Python, [string] $Client, [string[]] $ClientArgs) {
    $lines = Invoke-Linear -Python $Python -Client $Client -ClientArgs $ClientArgs
    if ($script:Failed) { $script:Failed } else { $lines }
}

"== sessions"
(hc ls --json | ConvertFrom-Json).terminals | Where-Object { $_.where -like "$Space / *" } | ForEach-Object {
    $g = hc get $_.address --json | ConvertFrom-Json
    "$($_.address) $($_.status) $($_.where) pm=$($g.labels.pm)"
}

"== $Branch"
git -C $Checkout fetch -q origin
git -C $Checkout log --oneline -3 "origin/$Branch"

"== open PRs"
if ($Repo) { gh pr list --state open --repo $Repo } else { Push-Location $Checkout; try { gh pr list --state open } finally { Pop-Location } }

if ($Team) {
    Push-Location $Checkout
    try {
        $env:PYTHONIOENCODING = 'utf-8'
        foreach ($s in $Status) {
            "== $s"
            $listArgs = @('list', '--team', $Team, '--status', $s)
            if ($Label) { $listArgs += @('--label', $Label) }
            Show-List -Python $Python -Client $Client -ClientArgs $listArgs
        }

        # Ready to start: Refined plans, without their steps.
        "== Refined"
        $listArgs = @('list', '--team', $Team, '--status', 'Refined', '--top-level')
        if ($Label) { $listArgs += @('--label', $Label) }
        Show-List -Python $Python -Client $Client -ClientArgs $listArgs

        # Waits on the owner: the client takes one --label, so ask for that label alone and filter here.
        "== needs owner"
        $lines = Invoke-Linear -Python $Python -Client $Client -ClientArgs @('--json', 'list', '--team', $Team, '--label', 'needs owner')
        if ($script:Failed) { $script:Failed } else {
            try {
                $issues = @(($lines -join "`n") | ConvertFrom-Json -ErrorAction Stop)
                $rows = foreach ($i in $issues) {
                    $names = @($i.labels.nodes | ForEach-Object { $_.name })
                    if ($i.state.name -in 'Done', 'Canceled') { continue }
                    if ($Label -and ($names -notcontains $Label)) { continue }
                    $row = "$($i.identifier)  [$($i.state.name)]  $($i.title)"
                    if ($names) { $row += "  ($($names -join ', '))" }
                    if ($i.projectMilestone) { $row += "  [milestone: $($i.projectMilestone.name)]" }
                    $row
                }
                if ($rows) { $rows } else { '(no issues)' }
            } catch {
                "FAILED: unreadable client output"
            }
        }
    } finally { Pop-Location }
}
