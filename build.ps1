# WinFE build script: builds the target/examiner app, then the installer
# that embeds it. Uses -trimpath so no local source paths are embedded.
# Usage:  powershell -ExecutionPolicy Bypass -File build.ps1
# Requires: Go 1.24+ on PATH.

$ErrorActionPreference = "Stop"
$root = $PSScriptRoot
$app  = Join-Path $root "src\winfe-usbdisk"
$kur  = Join-Path $root "src\winfe-kurulum"
$yuk  = Join-Path $kur "yuk"

Write-Host "1/4  Building winfe-usbdisk..."
Push-Location $app
try { go build -trimpath -o winfe-usbdisk.exe . } finally { Pop-Location }

Write-Host "2/4  Preparing yuk directory..."
New-Item -ItemType Directory -Force -Path $yuk | Out-Null

Write-Host "3/4  Copying winfe-usbdisk.exe into installer yuk/..."
Copy-Item (Join-Path $app "winfe-usbdisk.exe") (Join-Path $yuk "winfe-usbdisk.exe") -Force

Write-Host "4/4  Building winfe-kurulum (installer)..."
Push-Location $kur
try { go build -trimpath -o WinFE-UzakDisk-Kurulum.exe . } finally { Pop-Location }

Write-Host ""
Write-Host "OK:"
Write-Host "  src\winfe-usbdisk\winfe-usbdisk.exe"
Write-Host "  src\winfe-kurulum\WinFE-UzakDisk-Kurulum.exe"
