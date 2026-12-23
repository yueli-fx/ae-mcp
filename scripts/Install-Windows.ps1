[CmdletBinding(SupportsShouldProcess)]
param(
    [Parameter(Mandatory)][string[]]$AfterFX,
    [string]$ServerDir = (Join-Path $env:ProgramFiles 'Yueli\YueliAEMCP')
)
$ErrorActionPreference = 'Stop'
$manager = Join-Path $PSScriptRoot 'Yueli-AE-MCP-Manager.exe'
if (!(Test-Path -LiteralPath $manager -PathType Leaf)) { throw "Missing $manager" }
$ServerDir = [IO.Path]::GetFullPath($ServerDir)
$pending = @()
foreach ($name in 'ae-mcp.exe','LICENSE','THIRD_PARTY_NOTICES.txt') {
    $src = Join-Path $PSScriptRoot $name
    $dest = Join-Path $ServerDir $name
    $hash = (Get-FileHash -LiteralPath $src).Hash
    if (Test-Path -LiteralPath $dest) {
        if ((Get-FileHash -LiteralPath $dest).Hash -ne $hash) {
            throw "Existing server file differs. Quit all clients using it and move the previous version aside first: $dest"
        }
    } else {
        $pending += $name
    }
}
if (!$PSCmdlet.ShouldProcess("$ServerDir and $($AfterFX -join ', ')", 'Install server and manage AE plugins')) { return }
foreach ($name in $pending) {
    [void][IO.Directory]::CreateDirectory($ServerDir)
    $src = Join-Path $PSScriptRoot $name
    $dest = Join-Path $ServerDir $name
    [IO.File]::Copy($src, $dest, $false)
    if ((Get-FileHash -LiteralPath $src).Hash -ne (Get-FileHash -LiteralPath $dest).Hash) { throw "File verification failed: $dest" }
}
& $manager --install @AfterFX | Out-Host
if ($LASTEXITCODE) { throw 'Some AE plugins were not installed. See the per-version results above.' }
Write-Output "Start the selected After Effects versions, then run & '$ServerDir\ae-mcp.exe' --doctor"
