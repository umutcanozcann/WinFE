<#
Belirtilen USB diski SILER, tek FAT32 bolum olusturur, dist\medya icerigini kopyalar,
BIOS onyukleme kodunu yazar. YONETICI gerekir. Disk numarasi + seri + USB + <=32 GB denetlenir.
  .\tools\Flash-Olustur.ps1 -DiskNo 3 -Seri <disk-serial>
#>
param(
    [Parameter(Mandatory)][int]$DiskNo,
    [Parameter(Mandatory)][string]$Seri,
    [string]$Kok = (Split-Path $PSScriptRoot -Parent)
)
$ErrorActionPreference = 'Stop'
$kayit = Join-Path $Kok 'work\flash-olustur-kaydi.txt'
Start-Transcript -Path $kayit | Out-Null
try {
    $medya = Join-Path $Kok 'dist\medya'
    if (-not (Test-Path "$medya\sources\boot.wim")) { throw "Ortam yok: $medya" }
    $d = Get-Disk -Number $DiskNo
    if ($d.SerialNumber.Trim() -ne $Seri) { throw "Seri uyusmuyor: $($d.SerialNumber)" }
    if ($d.BusType -ne 'USB') { throw "USB disk degil: $($d.BusType)" }
    if ($d.Size -gt 32GB) { throw "Disk 32 GB'tan buyuk: $($d.Size)" }
    if ($d.IsBoot -or $d.IsSystem) { throw 'Sistem/onyukleme diski!' }
    "HEDEF: Disk $DiskNo $($d.FriendlyName) seri=$Seri boyut=$($d.Size)"

    "select disk $DiskNo`nclean`ncreate partition primary`nformat fs=fat32 quick label=WINFE`nactive`nassign" | diskpart.exe | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "diskpart cikis kodu $LASTEXITCODE" }
    Start-Sleep 3
    $harf = (Get-Partition -DiskNumber $DiskNo | Where-Object DriveLetter | Select-Object -First 1).DriveLetter
    if (-not $harf) { throw 'Yeni bolume harf atanmadi' }
    $v = Get-Volume -DriveLetter $harf
    if ($v.FileSystem -ne 'FAT32' -or $v.FileSystemLabel -ne 'WINFE') { throw "Beklenmeyen birim: $($v.FileSystem) $($v.FileSystemLabel)" }
    "BIRIM: ${harf}: $($v.FileSystem) $($v.Size) bayt"

    & robocopy.exe $medya "${harf}:\" /E /R:1 /W:1 /NFL /NDL /NP | Select-String 'Files :|Bytes :|Dirs :'
    if ($LASTEXITCODE -ge 8) { throw "robocopy cikis kodu $LASTEXITCODE" }
    & bootsect.exe /nt60 "${harf}:" /force /mbr
    "bootsect cikis kodu: $LASTEXITCODE"
    "BITTI harf=$harf"
}
catch {
    "HATA $($_.Exception.Message)"
    Stop-Transcript | Out-Null
    exit 1
}
Stop-Transcript | Out-Null
