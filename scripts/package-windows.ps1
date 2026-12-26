[CmdletBinding()]
param([Parameter(Mandatory)][string]$WorkDir)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$work = (Resolve-Path -LiteralPath $WorkDir).Path
$dest = Join-Path $work 'ae-mcp-windows-x64'
$manager = Join-Path $root 'manager\windows'
$compiler = Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
foreach ($file in 'YueliAEMCP.aex','ae-mcp.exe') {
    if (!(Test-Path -LiteralPath "$dest\$file" -PathType Leaf)) { throw "Missing $dest\$file" }
}
if (Test-Path -LiteralPath "$dest.zip") { throw "Package already exists at $dest.zip" }
$cmake = Get-Content -LiteralPath "$root\native\CMakeLists.txt" -Raw
if ($cmake -notmatch 'project\(YueliAEMCP VERSION (\d+\.\d+\.\d+) ') { throw 'Missing plugin version' }
$version = $Matches[1]
$serverVersion = & "$dest\ae-mcp.exe" --version
if ($LASTEXITCODE -or $serverVersion -cne $version) { throw 'Server and plugin versions must match' }
@"
using System.Reflection;
[assembly:AssemblyProduct("Yueli AE MCP")]
[assembly:AssemblyTitle("AE MCP Manager")]
[assembly:AssemblyVersion("$version.0")]
[assembly:AssemblyInformationalVersion("$version")]
"@ | Set-Content -LiteralPath "$work\Version.cs" -Encoding Ascii
& $compiler /nologo /target:winexe /platform:x64 /optimize+ /codepage:65001 `
    /reference:System.Core.dll /reference:System.Drawing.dll /reference:System.Windows.Forms.dll `
    "/win32manifest:$manager\app.manifest" "/resource:$dest\YueliAEMCP.aex,YueliAEMCP.aex" `
    "/out:$dest\Yueli-AE-MCP-Manager.exe" "$manager\Plugin.cs" "$manager\Manager.cs" "$work\Version.cs"
if ($LASTEXITCODE) { throw 'AE MCP manager build failed' }
Copy-Item -LiteralPath "$PSScriptRoot\Install-Windows.ps1","$root\README.md","$root\LICENSE","$root\THIRD_PARTY_NOTICES.txt" -Destination $dest
Compress-Archive -LiteralPath $dest -DestinationPath "$dest.zip"
Get-FileHash -LiteralPath "$dest.zip" -Algorithm SHA256
