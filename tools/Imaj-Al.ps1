<#
Bir fiziksel diskin ham (dd) imajini alir, okurken SHA-256 hesaplar. YONETICI gerekir.
Disk yalniz okuma erisimiyle acilir. Ilerleme satirlari -Ilerleme dosyasina yazilir.
  .\tools\Imaj-Al.ps1 -DiskNo 3 -Seri <disk-serial> -Cikti D:\...\flash.dd
#>
param(
    [Parameter(Mandatory)][int]$DiskNo,
    [Parameter(Mandatory)][string]$Seri,      # yanlis diski okumamak icin beklenen seri no
    [Parameter(Mandatory)][string]$Cikti,
    [string]$Ilerleme = "$Cikti.ilerleme.txt"
)
$ErrorActionPreference = 'Stop'
function Yaz($m) { Add-Content -Path $Ilerleme -Value ("{0} {1}" -f (Get-Date -Format 'HH:mm:ss'), $m) -Encoding ascii }
Set-Content -Path $Ilerleme -Value '' -Encoding ascii
try {
    $d = Get-Disk -Number $DiskNo
    if ($d.SerialNumber.Trim() -ne $Seri) { throw "Seri uyusmuyor: beklenen $Seri, bulunan $($d.SerialNumber)" }
    if (Test-Path $Cikti) { throw "Cikti zaten var: $Cikti" }
    $toplam = [int64]$d.Size
    Yaz "BASLADI disk=$DiskNo model=$($d.FriendlyName) seri=$Seri boyut=$toplam"
    $in = New-Object IO.FileStream("\\.\PhysicalDrive$DiskNo", [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite, 4MB)
    $out = New-Object IO.FileStream($Cikti, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::Read, 4MB)
    $sha = [Security.Cryptography.SHA256]::Create()
    $buf = New-Object byte[] (4MB)
    $okunan = [int64]0; $sonYuzde = -1; $sw = [Diagnostics.Stopwatch]::StartNew()
    while ($okunan -lt $toplam) {
        $iste = [int][Math]::Min([int64]$buf.Length, [int64]($toplam - $okunan))
        $n = $in.Read($buf, 0, $iste)
        if ($n -le 0) { throw "Beklenmeyen okuma sonu: $okunan / $toplam" }
        $out.Write($buf, 0, $n)
        [void]$sha.TransformBlock($buf, 0, $n, $null, 0)
        $okunan += $n
        $y = [int](100 * $okunan / $toplam)
        if ($y -ge $sonYuzde + 5 -or $okunan -eq $toplam) {
            $sonYuzde = $y
            $hiz = $okunan / 1MB / [Math]::Max(0.001, $sw.Elapsed.TotalSeconds)
            $kalan = [int](($toplam - $okunan) / 1MB / [Math]::Max(0.001, $hiz))
            Yaz ("ILERLEME {0} / {1} bayt (%{2}) hiz={3:N1} MiB/sn kalan={4} sn" -f $okunan, $toplam, $y, $hiz, $kalan)
        }
    }
    [void]$sha.TransformFinalBlock($buf, 0, 0)
    $in.Close(); $out.Close()
    $ozet = -join ($sha.Hash | ForEach-Object { $_.ToString('x2') })
    "$ozet *$(Split-Path $Cikti -Leaf)" | Set-Content "$Cikti.sha256" -Encoding ascii
    Yaz ("BITTI bayt={0} sure={1} sn sha256={2}" -f $okunan, [int]$sw.Elapsed.TotalSeconds, $ozet)
}
catch {
    Yaz "HATA $($_.Exception.Message)"
    exit 1
}
