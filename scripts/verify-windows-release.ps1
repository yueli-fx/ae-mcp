[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Archive,
    [Parameter(Mandatory)][string]$Tag,
    [Parameter(Mandatory)][string]$WorkDir
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$archivePath = (Resolve-Path -LiteralPath $Archive).Path
if ($Tag -cnotmatch '^v\d+\.\d+\.\d+$') { throw 'Expected vMAJOR.MINOR.PATCH' }
$commit = git -C $root rev-parse HEAD
if ($LASTEXITCODE) { throw 'Cannot identify the release commit' }

# Update this pair only after verifying the new native binary in After Effects.
$nativeTree = '4210cd4090f26f5a79541895da72ce4a0ecb218b'
$pluginHash = 'e3da9964c0099b721ca0e6d2a9caa945fae609fc1e41ed80278f7019d4305d39'
if ((git -C $root rev-parse HEAD:native) -cne $nativeTree) { throw 'The tested plugin does not cover this native source tree' }
if ((Get-Content "$root\internal\server\tools.go" -Raw) -notmatch 'const Version = "([0-9.]+)"' -or
    "v$($Matches[1])" -cne $Tag) { throw 'Tag and server version differ' }
if ((Get-Content "$root\native\CMakeLists.txt" -Raw) -notmatch 'project\(YueliAEMCP VERSION ([0-9.]+) ') { throw 'Missing plugin version' }
$pluginVersion = $Matches[1]
if ("v$pluginVersion" -cne $Tag) { throw 'Tag, server and plugin versions must match' }

$base = 'ae-mcp-windows-x64'
if ([IO.Path]::GetFileName($archivePath) -cne "$base.zip") { throw 'Unexpected archive name' }
$files = @('ae-mcp.exe','YueliAEMCP.aex','Yueli-AE-MCP-Manager.exe','Install-Windows.ps1','README.md','LICENSE','THIRD_PARTY_NOTICES.txt')
$dir = Join-Path $WorkDir 'verified'
if (Test-Path -LiteralPath $dir) { throw 'Use a fresh verification directory' }
$zip = [IO.Compression.ZipFile]::OpenRead($archivePath)
try {
    if ($zip.Entries.Count -ne $files.Count) { throw 'Unexpected number of package entries' }
    [void][IO.Directory]::CreateDirectory($dir)
    foreach ($name in $files) {
        $entry = $zip.GetEntry("$base/$name")
        if (!$entry -or $entry.Length -le 0 -or $entry.Length -gt 64MB) { throw "Invalid package entry: $name" }
        [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, "$dir\$name")
    }
} finally { $zip.Dispose() }

foreach ($path in 'README.md','LICENSE','THIRD_PARTY_NOTICES.txt','scripts\Install-Windows.ps1') {
    $name = Split-Path -Leaf $path
    if ((Get-FileHash "$dir\$name").Hash -ne (Get-FileHash "$root\$path").Hash) { throw "Stale file: $name" }
}
if ((Get-FileHash "$dir\YueliAEMCP.aex").Hash -ne $pluginHash) { throw 'Unverified native plugin' }
$manager = [Reflection.Assembly]::Load([IO.File]::ReadAllBytes("$dir\Yueli-AE-MCP-Manager.exe"))
if ($manager.GetName().Version.ToString(3) -ne $pluginVersion) { throw 'Manager version does not match CMake' }
$embedded = $manager.GetManifestResourceStream('YueliAEMCP.aex')
if (!$embedded) { throw 'Missing embedded plugin' }
try {
    if ((Get-FileHash -InputStream $embedded).Hash -ne $pluginHash) { throw 'Manager embeds another plugin' }
} finally { $embedded.Dispose() }

$server = "$dir\ae-mcp.exe"
$info = go version -m $server
if ($LASTEXITCODE -or !($info -match "vcs\.revision=$commit$") -or !($info -match 'vcs\.modified=false$') -or
    !($info -match 'GOOS=windows$') -or !($info -match 'GOARCH=amd64$')) { throw 'Server must be built from the clean release commit for Windows x64' }
$version = & $server --version
if ($LASTEXITCODE -or "v$version" -cne $Tag) { throw 'Packaged server version mismatch' }
$hash = (Get-FileHash -LiteralPath $archivePath).Hash.ToLowerInvariant()
"$hash  $base.zip" | Set-Content -LiteralPath "$dir\SHA256SUMS.txt" -Encoding ascii
Write-Output "Verified $Tag for $commit with native plugin $pluginVersion ($hash)"
