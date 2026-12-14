[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$SDK,
    [Parameter(Mandatory)][string]$WorkDir,
    [string]$CMake = 'cmake'
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$work = [IO.Path]::GetFullPath($WorkDir)
$sdkPath = (Resolve-Path -LiteralPath $SDK).Path
$dest = Join-Path $work 'ae-mcp-windows-x64'
$archive = "$dest.zip"
if ((Test-Path -LiteralPath $dest) -or (Test-Path -LiteralPath $archive)) {
    throw "Use a new output directory. Package already present at $dest."
}
$previous = $env:TargetPath
Push-Location -LiteralPath $root
try {
    # Ambient MSBuild properties must never select the output of a different project.
    $env:TargetPath = $null
    & $CMake -S native -B "$work\native" -G 'Visual Studio 17 2022' -A x64 "-DAE_SDK=$sdkPath"
    if ($LASTEXITCODE) { throw 'CMake configuration failed' }
    & $CMake --build "$work\native" --config Release --parallel
    if ($LASTEXITCODE) { throw 'Plugin build failed' }
    & $CMake --install "$work\native" --config Release --prefix $dest
    if ($LASTEXITCODE -or !(Test-Path -LiteralPath "$dest\YueliAEMCP.aex")) { throw 'Missing native plugin' }
    go build -trimpath -ldflags="-s -w" -o "$dest\ae-mcp.exe" ./cmd/ae-mcp
    if ($LASTEXITCODE) { throw 'MCP server build failed' }
    & "$dest\ae-mcp.exe" --version
    if ($LASTEXITCODE) { throw 'MCP server failed to start' }
    & "$PSScriptRoot\package-windows.ps1" -WorkDir $work
} finally {
    Pop-Location
    $env:TargetPath = $previous
}
