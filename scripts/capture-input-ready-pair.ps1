#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$OutputDirectory,
    [ValidateRange(1, 30)][int]$WaitMinutes = 17
)

$ErrorActionPreference = 'Stop'
$output = (New-Item -ItemType Directory -Path $OutputDirectory).FullName
$temporary = (New-Item -ItemType Directory -Path (Join-Path $output 'recording')).FullName
$diagnostics = Join-Path $env:LOCALAPPDATA 'Krasis/diagnostics'
$wpr = Join-Path $env:WINDIR 'System32/wpr.exe'
$profile = (Join-Path $PSScriptRoot 'input-ready.wprp') + '!InputReadyPair'
$instance = 'KrasisReadyPair'
$etl = Join-Path $output 'input-ready.etl'
$saved = @{
    runtime_trace_ready_wts_saved = 'wts'
    runtime_trace_ready_release_preinstall_saved = 'release-preinstall'
}
$captures = @{}
$run = $null
$agentPID = $null

$started = [DateTimeOffset]::UtcNow
& $wpr -start $profile -filemode -recordtempto $temporary -instancename $instance
if ($LASTEXITCODE -ne 0) { throw "WPR start failed ($LASTEXITCODE)." }
$armed = [DateTimeOffset]::UtcNow
Write-Host 'WPR is recording. Start the diagnostic build with KRASIS_RUNTIME_TRACE=1 in your normal desktop session.'
try {
    $deadline = $armed.AddMinutes($WaitMinutes)
    while ([DateTimeOffset]::UtcNow -lt $deadline -and $captures.Count -lt $saved.Count) {
        foreach ($log in @('agent.previous.jsonl', 'agent.jsonl')) {
            $path = Join-Path $diagnostics $log
            try { $lines = Get-Content -LiteralPath $path -ErrorAction Stop }
            catch [System.IO.IOException] { continue }
            catch [System.Management.Automation.ItemNotFoundException] { continue }
            foreach ($line in $lines) {
                if ($line -notmatch '"code"\s*:\s*"runtime_trace_(enabled|ready_(wts|release_preinstall)_saved)"') { continue }
                try { $event = ConvertFrom-Json -InputObject $line -ErrorAction Stop }
                catch { continue }
                if (-not $event.time -or -not $event.run -or -not $event.pid) { continue }
                $at = [DateTimeOffset]$event.time
                if ($at -lt $armed) { continue }
                if ($event.code -eq 'runtime_trace_enabled' -and -not $run) {
                    $run = $event.run
                    $agentPID = $event.pid
                    continue
                }
                if ($run -ne $event.run -or $agentPID -ne $event.pid -or -not $saved.ContainsKey($event.code)) { continue }
                $stage = $saved[$event.code]
                if ($captures.ContainsKey($stage)) { continue }
                $name = "runtime-ready-$stage.trace"
                $source = Get-Item -LiteralPath (Join-Path $diagnostics $name) -ErrorAction SilentlyContinue
                if (-not $source -or $source.Length -eq 0 -or $source.LastWriteTimeUtc -lt $armed.UtcDateTime -or $source.LastWriteTimeUtc -gt $at.UtcDateTime) { continue }
                $target = Join-Path $output $name
                try { Copy-Item -LiteralPath $source.FullName -Destination $target -ErrorAction Stop }
                catch [System.IO.IOException] { continue }
                if ((Get-Item -LiteralPath $target).LastWriteTimeUtc -ne $source.LastWriteTimeUtc) {
                    Remove-Item -LiteralPath $target
                    continue
                }
                $captures[$stage] = [ordered]@{
                    trace = $name
                    marker = "agent-ready-snapshot-$stage"
                    agentPID = $agentPID
                    agentRun = $run
                    savedAt = $at.ToString('o')
                }
                Write-Host "Saved Go trace for $stage."
            }
        }
        if ($captures.Count -lt $saved.Count) { Start-Sleep -Seconds 1 }
    }
} finally {
    & $wpr -stop $etl -skipPdbGen -instancename $instance
    if ($LASTEXITCODE -ne 0) { throw "WPR save failed ($LASTEXITCODE)." }
    [ordered]@{
        etl = 'input-ready.etl'
        startedAt = $started.ToString('o')
        captures = $captures
    } | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $output 'capture.json') -Encoding utf8
}
