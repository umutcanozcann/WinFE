<#
WINFE flash'inin iceriginden, baska flash disklere (boyut farkli olabilir) yazilabilen paket uretir.
Sektor imaji DEGIL: dosyalar + ozet listesi + 7z (LZMA2 en yuksek) + yazma betigi.
Yalniz okur; flash'a yazmaz. Yonetici gerekmez.
  .\tools\Paket-Olustur.ps1 -Harf I -Seri <disk-serial>
#>
param(
    [Parameter(Mandatory)][string]$Harf,
    [Parameter(Mandatory)][string]$Seri,
    [string]$Kok = (Split-Path $PSScriptRoot -Parent),
    [string]$Yedizr = 'C:\Program Files\Docker\Docker\7zr.exe'
)
$ErrorActionPreference = 'Stop'
$src = "${Harf}:\"
$p = Get-Partition -DriveLetter $Harf
$d = Get-Disk -Number $p.DiskNumber
if ($d.SerialNumber.Trim() -ne $Seri) { throw "Seri uyusmuyor: $($d.SerialNumber)" }
$v = Get-Volume -DriveLetter $Harf
if ($v.FileSystemLabel -ne 'WINFE') { throw "Etiket WINFE degil: $($v.FileSystemLabel)" }
"KAYNAK ${Harf}: $($d.FriendlyName) seri=$Seri boyut=$($d.Size)"

$paket = Join-Path $Kok 'dist\paket\WinFE-Flash'
New-Item -ItemType Directory -Force $paket | Out-Null
$arsiv = Join-Path $paket 'winfe-flash.7z'
if (Test-Path $arsiv) { Remove-Item $arsiv -Force }

# 1) Ozet listesi (flash'tan)
$dosyalar = Get-ChildItem $src -Recurse -File -Force | Where-Object { $_.FullName -notlike "${Harf}:\System Volume Information*" } | Sort-Object FullName
$toplam = ($dosyalar | Measure-Object Length -Sum).Sum
$sb = New-Object System.Text.StringBuilder
$i = 0; $okunan = 0
foreach ($f in $dosyalar) {
    $i++; $okunan += $f.Length
    $h = (Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256).Hash.ToLower()
    [void]$sb.Append("$h`t$($f.Length)`t$($f.FullName.Substring(3))`r`n")
    if ($i % 40 -eq 0 -or $i -eq $dosyalar.Count) { "OZET islenen/toplam: $i / $($dosyalar.Count) dosya  ($okunan / $toplam bayt)" }
}
$liste = Join-Path $paket 'ozetler.sha256'
[IO.File]::WriteAllText($liste, $sb.ToString(), (New-Object System.Text.UTF8Encoding($false)))
"OZET LISTESI: $($dosyalar.Count) dosya, $toplam bayt"

# 2) dist\medya ile karsilastir
$medya = Join-Path $Kok 'dist\medya'
$fark = 0
$flashAd = @{}
foreach ($s in ($sb.ToString() -split "`r`n" | Where-Object { $_ })) { $a = $s -split "`t"; $flashAd[$a[2]] = $a[0] }
$medyaD = Get-ChildItem $medya -Recurse -File -Force
foreach ($m in $medyaD) {
    $g = $m.FullName.Substring($medya.Length + 1)
    if (-not $flashAd.ContainsKey($g)) { "FARK yalniz medyada: $g"; $fark++; continue }
    if ((Get-FileHash -LiteralPath $m.FullName -Algorithm SHA256).Hash.ToLower() -ne $flashAd[$g]) { "FARK ozet: $g"; $fark++ }
}
$medyaAd = @{}; foreach ($m in $medyaD) { $medyaAd[$m.FullName.Substring($medya.Length + 1)] = 1 }
foreach ($k in $flashAd.Keys) { if (-not $medyaAd.ContainsKey($k)) { "FARK yalniz flashta: $k"; $fark++ } }
"MEDYA KARSILASTIRMA: fark=$fark (flash $($flashAd.Count) dosya, medya $($medyaD.Count) dosya)"

# 3) 7z LZMA2 en yuksek
Copy-Item $Yedizr (Join-Path $paket '7zr.exe') -Force
Push-Location $src
try {
    & $Yedizr a -t7z -m0=lzma2 -mx=9 -md=256m -mfb=273 -ms=on -mmt=4 -bsp1 -bso1 '-xr!System Volume Information' $arsiv * 2>&1 |
        ForEach-Object { $t = "$_".Trim(); if ($t -match '^\d+%' ) { if ($t -match '^(\d+)%' -and ([int]$Matches[1] % 5 -eq 0) -and $Matches[1] -ne $son) { $son = $Matches[1]; "SIKISTIRMA islenen/toplam: %$son / %100" } } elseif ($t) { $t } }
    if ($LASTEXITCODE -ne 0) { throw "7zr cikis kodu $LASTEXITCODE" }
} finally { Pop-Location }
$a = Get-Item $arsiv
"ARSIV: $($a.Length) bayt  oran=%$([math]::Round(100.0 * $a.Length / $toplam, 1))  SHA-256 $((Get-FileHash $arsiv -Algorithm SHA256).Hash)"
"BITTI"
