<#
.SYNOPSIS
    Starts FD Datalink from the folder of this script (Windows x64).
.EXAMPLE
    .\run.ps1                       start
.EXAMPLE
    .\run.ps1 check                 only look for the binary; exit 1 if it is missing
.EXAMPLE
    .\run.ps1 run -- -listen :8092  arguments after -- go to the receiver

  ASCII only: Windows PowerShell 5.1 reads this file as ANSI.
#>
[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [ValidateSet('run', 'check')]
    [string]$Command = 'run',
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$AppArgs = @()
)
$ErrorActionPreference = 'Stop'
$bin = $null
foreach ($c in @('fd-datalink-windows-amd64.exe', 'fd-datalink.exe')) {
    foreach ($d in @($PSScriptRoot, (Split-Path $PSScriptRoot -Parent))) {
        $p = Join-Path $d $c
        if (Test-Path $p) { $bin = $p; break }
    }
    if ($bin) { break }
}
if (-not $bin) { [Console]::Error.WriteLine('error: fd-datalink-windows-amd64.exe not found beside this script'); exit 1 }
if ($Command -eq 'check') { Write-Output "binary: $bin"; exit 0 }
$rest = @($AppArgs | Where-Object { $_ -ne '--' })
& $bin -config (Join-Path $PSScriptRoot 'datalink.json') @rest
exit $LASTEXITCODE
