# WinFE build script: builds the target/examiner app, then the installer that embeds it.
# The published release files are built with exactly these flags (-trimpath, no VCS stamp).
# Usage:  powershell -ExecutionPolicy Bypass -File build.ps1
# Requires: Go 1.24+ on PATH. Optional: Python 3 (embeds the program icon).

$ErrorActionPreference = "Stop"
$root = $PSScriptRoot
$app  = Join-Path $root "src\winfe-usbdisk"
$kur  = Join-Path $root "src\winfe-kurulum"
$yuk  = Join-Path $kur "yuk"
$env:CGO_ENABLED = "0"; $env:GOOS = "windows"; $env:GOARCH = "amd64"

function Build($dir, $ldflags, $out) {
    Push-Location $dir
    try { go build -trimpath -buildvcs=false -ldflags $ldflags -o $out .; if ($LASTEXITCODE -ne 0) { throw "go build failed: $out" } }
    finally { Pop-Location }
}

Write-Host "1/4  Icon resource..."
$py = Get-Command python -ErrorAction SilentlyContinue
if ($py) {
    & $py.Source (Join-Path $root "tools\ikon_syso.py") (Join-Path $app "winfe.ico") (Join-Path $app "rsrc_windows_amd64.syso")
    if ($LASTEXITCODE -ne 0) { throw "ikon_syso.py failed" }
    Copy-Item (Join-Path $app "rsrc_windows_amd64.syso") $kur -Force
} else { Write-Host "     Python not found: building without an icon" }

Write-Host "2/4  Building winfe-usbdisk..."
Build $app "-s -w" "winfe-usbdisk.exe"

Write-Host "3/4  Preparing installer payload..."
New-Item -ItemType Directory -Force -Path $yuk | Out-Null
Copy-Item (Join-Path $app "winfe-usbdisk.exe") $yuk -Force
Copy-Item (Join-Path $root "LICENSE"), (Join-Path $root "THIRD-PARTY-NOTICES.md") $yuk -Force

Write-Host "4/4  Building winfe-kurulum (installer)..."
Build $kur "-s -w -H windowsgui" "WinFE-UzakDisk-Kurulum.exe"

Write-Host "OK:"
Write-Host "  src\winfe-usbdisk\winfe-usbdisk.exe"
Write-Host "  src\winfe-kurulum\WinFE-UzakDisk-Kurulum.exe"
