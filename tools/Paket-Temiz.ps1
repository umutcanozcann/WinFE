<#
Paket-Olustur.ps1'den sonra calisir: flash'in birebir arsivini work\ altina tasir, paketi dist\medya'dan
(flash ile tek farki: imzasi gecerli IsoBuster.dll) yeniden sikistirir, ozet listesinde o satiri degistirir.
#>
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$paket = "$kok\dist\paket\WinFE-Flash"
$medya = "$kok\dist\medya"
$yedi = "$paket\7zr.exe"
$arsiv = "$paket\winfe-flash.7z"
$liste = "$paket\ozetler.sha256"
$ad = 'FTK Imager\IsoBuster.dll'

Move-Item $arsiv "$kok\work\winfe-flash_birebir_DEGISMIS-IsoBuster.7z" -Force
Copy-Item $liste "$kok\work\ozetler_flash-birebir.sha256" -Force

$temiz = Get-Item -LiteralPath "$medya\$ad"
if ((Get-AuthenticodeSignature -LiteralPath $temiz.FullName).Status -ne 'Valid') { throw 'Temiz kopyanin imzasi gecerli degil' }
$ozet = (Get-FileHash -LiteralPath $temiz.FullName -Algorithm SHA256).Hash.ToLower()
$yeni = foreach ($s in [IO.File]::ReadAllLines($liste)) {
    $a = $s -split "`t"
    if ($a[2] -eq $ad) { "$ozet`t$($temiz.Length)`t$ad" } else { $s }
}
[IO.File]::WriteAllText($liste, (($yeni -join "`r`n") + "`r`n"), (New-Object System.Text.UTF8Encoding($false)))
"OZET LISTESI guncellendi: $ad -> $ozet $($temiz.Length)"

# medya'nin her dosyasi listeyle ayni mi (sikistirmadan once)
$hata = 0; $n = 0; $toplam = 0
foreach ($s in $yeni) {
    $a = $s -split "`t"; $n++; $toplam += [int64]$a[1]
    if ((Get-FileHash -LiteralPath "$medya\$($a[2])" -Algorithm SHA256).Hash.ToLower() -ne $a[0]) { "UYUSMUYOR: $($a[2])"; $hata++ }
}
$medyaSay = @(Get-ChildItem $medya -Recurse -File -Force).Count
"KAYNAK DENETIMI: $n dosya, hata=$hata, medyadaki dosya=$medyaSay"
if ($hata -ne 0 -or $medyaSay -ne $n) { throw 'Kaynak ozet listesiyle ayni degil' }

Push-Location $medya
try {
    & $yedi a -t7z -m0=lzma2 -mx=9 -md=256m -mfb=273 -ms=on -mmt=4 -bsp1 -bso1 $arsiv * 2>&1 |
        ForEach-Object { $t = "$_".Trim(); if ($t -match '^(\d+)%') { if (([int]$Matches[1] % 5 -eq 0) -and $Matches[1] -ne $son) { $son = $Matches[1]; "SIKISTIRMA islenen/toplam: %$son / %100" } } elseif ($t) { $t } }
    if ($LASTEXITCODE -ne 0) { throw "7zr cikis kodu $LASTEXITCODE" }
} finally { Pop-Location }
& $yedi t $arsiv -bso0 -bsp0
"7zr sinama cikis kodu: $LASTEXITCODE"
$a = Get-Item $arsiv
"ARSIV: $($a.Length) bayt  oran=%$([math]::Round(100.0 * $a.Length / $toplam, 1))  SHA-256 $((Get-FileHash $arsiv -Algorithm SHA256).Hash)"
"BITTI"
