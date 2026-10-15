# Builds a self-contained release zip for Windows x64.
#
#   pwsh scripts/release.ps1 -Version v0.1.0
#
# Output: dist/typed-<version>-windows-amd64.zip containing typed.exe,
# setup.cmd, setup.ps1 and 시작하기.txt. Requires Go and MinGW-w64 GCC on PATH.
param(
    [Parameter(Mandatory)] [string] $Version,
    [switch] $SkipTests
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$env:CGO_ENABLED = '1'

if (-not $SkipTests) {
    go vet ./...
    if ($LASTEXITCODE) { throw 'go vet failed' }
    go test -count=1 ./...
    if ($LASTEXITCODE) { throw 'go test failed' }
}

$stage = Join-Path $root "dist/typed-$Version-windows-amd64"
if (Test-Path $stage) { Remove-Item $stage -Recurse -Force }
New-Item -ItemType Directory -Force $stage | Out-Null

go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=$Version" -o (Join-Path $stage 'typed.exe') ./cmd/typed
if ($LASTEXITCODE) { throw 'go build failed' }

# Windows PowerShell 5.1 and Notepad need a BOM and CRLF to read Korean
# text reliably, so normalize the packaging files on the way out.
$bomUtf8 = New-Object System.Text.UTF8Encoding $true
$ansi = [System.Text.Encoding]::ASCII
foreach ($f in @(
    @{ Name = 'setup.ps1';     Encoding = $bomUtf8 },
    @{ Name = '시작하기.txt';  Encoding = $bomUtf8 },
    @{ Name = 'setup.cmd';     Encoding = $ansi })) {
    $text = [System.IO.File]::ReadAllText((Join-Path $root "packaging/$($f.Name)"))
    $text = ($text -replace "`r`n", "`n") -replace "`n", "`r`n"
    [System.IO.File]::WriteAllText((Join-Path $stage $f.Name), $text, $f.Encoding)
}

$zip = "$stage.zip"
if (Test-Path $zip) { Remove-Item $zip -Force }
Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip
$hash = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLower()
Write-Host "built $zip"
Write-Host "sha256 $hash"
