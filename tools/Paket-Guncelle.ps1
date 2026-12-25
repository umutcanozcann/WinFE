<#
dist\paket\WinFE-Flash paketini dist\medya'dan yeniden uretir (yonetici gerekmez, flash'a YAZMAZ).
  1) dist\medya flash icerigiyle esitlenir: kok dizine dist\WinFE-Hedef.exe ve authorized_keys (acik anahtar) konur,
     boot.wim.onceki work\ altina tasinir.
  2) ozetler.sha256 medyadan uretilir.
  3) Flash takiliysa (-Harf) her dosyasi listeyle karsilastirilir; oturum gunlukleri (winfe-canli-*) haric tutulur.
  4) winfe-flash.7z (LZMA2 -mx=9) uretilir ve sinanir; WinFE-Flash.rar yenilenir.
Ilerleme satirlari "islenen/toplam" bicimindedir.
#>
param([string]$Harf = '', [string]$Kok = (Split-Path $PSScriptRoot -Parent), [string]$Rar = 'C:\Program Files\WinRAR\Rar.exe')
$ErrorActionPreference = 'Stop'
$paket = Join-Path $Kok 'dist\paket\WinFE-Flash'
$medya = Join-Path $Kok 'dist\medya'
$yedi = Join-Path $paket '7zr.exe'
$arsiv = Join-Path $paket 'winfe-flash.7z'
$liste = Join-Path $paket 'ozetler.sha256'
"BASLADI $(Get-Date -Format s)"

# 1) medya = flash icerigi
$onceki = Join-Path $medya 'sources\boot.wim.onceki'
if (Test-Path $onceki) { Move-Item $onceki (Join-Path $Kok 'work\boot.wim.onceki') -Force; 'boot.wim.onceki -> work\' }
Copy-Item (Join-Path $Kok 'dist\WinFE-Hedef.exe') (Join-Path $medya 'WinFE-Hedef.exe') -Force
Copy-Item (Join-Path $Kok 'yapilandirma\ssh\winfe_ed25519.pub') (Join-Path $medya 'authorized_keys') -Force
if (Get-ChildItem $medya -Recurse -File -Force | Where-Object { $_.Name -like 'winfe-canli-*' -or $_.Name -like '*.onceki' -or $_.Name -eq 'wifi-profil.xml' }) { throw 'medyada pakete girmemesi gereken dosya var' }

# 2) ozet listesi
$dosyalar = Get-ChildItem $medya -Recurse -File -Force | Sort-Object FullName
$toplam = ($dosyalar | Measure-Object Length -Sum).Sum
$sb = New-Object System.Text.StringBuilder
$ozet = @{}; $i = 0
foreach ($f in $dosyalar) {
    $i++
    $g = $f.FullName.Substring($medya.Length + 1)
    $h = (Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256).Hash.ToLower()
    $ozet[$g] = $h
    [void]$sb.Append("$h`t$($f.Length)`t$g`r`n")
    if ($i % 60 -eq 0 -or $i -eq $dosyalar.Count) { "OZET islenen/toplam: $i / $($dosyalar.Count)" }
}
[IO.File]::WriteAllText($liste, $sb.ToString(), (New-Object System.Text.UTF8Encoding($false)))
"OZET LISTESI: $($dosyalar.Count) dosya, $toplam bayt"

# 3) flash ile karsilastir
if ($Harf) {
    $v = Get-Volume -DriveLetter $Harf
    if ($v.FileSystemLabel -ne 'WINFE') { throw "Etiket WINFE degil: $($v.FileSystemLabel)" }
    $fl = Get-ChildItem "${Harf}:\" -Recurse -File -Force | Where-Object { $_.FullName -notlike "${Harf}:\System Volume Information*" -and $_.Name -notlike 'winfe-canli-*' }
    $fark = 0; $gorulen = @{}; $i = 0
    foreach ($f in $fl) {
        $i++
        $g = $f.FullName.Substring(3); $gorulen[$g] = 1
        if (-not $ozet.ContainsKey($g)) { "FARK yalniz flashta: $g"; $fark++ }
        elseif ((Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256).Hash.ToLower() -ne $ozet[$g]) { "FARK ozet: $g"; $fark++ }
        if ($i % 60 -eq 0 -or $i -eq @($fl).Count) { "FLASH islenen/toplam: $i / $(@($fl).Count)" }
    }
    foreach ($k in $ozet.Keys) { if (-not $gorulen.ContainsKey($k)) { "FARK yalniz pakette: $k"; $fark++ } }
    "FLASH KARSILASTIRMA: fark=$fark (flash $(@($fl).Count) dosya, paket $($ozet.Count) dosya; gunlukler haric)"
}
else { 'FLASH KARSILASTIRMA: yapilmadi (-Harf verilmedi)' }

# 4) arsiv
if (Test-Path $arsiv) { Remove-Item $arsiv -Force }
Push-Location $medya
try {
    & $yedi a -t7z -m0=lzma2 -mx=9 -md=256m -mfb=273 -ms=on -mmt=4 -bsp1 -bso1 $arsiv * 2>&1 |
        ForEach-Object { $t = "$_".Trim(); if ($t -match '^(\d+)%') { if (([int]$Matches[1] % 5 -eq 0) -and $Matches[1] -ne $son) { $son = $Matches[1]; "SIKISTIRMA islenen/toplam: %$son / %100" } } elseif ($t) { $t } }
    if ($LASTEXITCODE -ne 0) { throw "7zr cikis kodu $LASTEXITCODE" }
} finally { Pop-Location }
& $yedi t $arsiv -bso0 -bsp0
"7zr sinama cikis kodu: $LASTEXITCODE"
if ($LASTEXITCODE -ne 0) { throw '7zr sinamasi basarisiz' }
$a = Get-Item $arsiv
"ARSIV: $($a.Length) bayt  oran=%$([math]::Round(100.0 * $a.Length / $toplam, 1))  SHA-256 $((Get-FileHash $arsiv -Algorithm SHA256).Hash)"

# 5) rar
if (Test-Path $Rar) {
    $r = Join-Path $paket 'WinFE-Flash.rar'
    if (Test-Path $r) { Remove-Item $r -Force }
    'RAR islenen/toplam: 0 / 1'
    & $Rar a -m5 -md32m -ep -idq $r "$paket\7zr.exe" "$paket\Flash-Yaz.cmd" "$paket\Flash-Yaz.ps1" "$paket\OKU.txt" $liste $arsiv
    if ($LASTEXITCODE -ne 0) { throw "rar cikis kodu $LASTEXITCODE" }
    & $Rar t -idq $r; "RAR sinama cikis kodu: $LASTEXITCODE"
    "RAR islenen/toplam: 1 / 1  $((Get-Item $r).Length) bayt  SHA-256 $((Get-FileHash $r -Algorithm SHA256).Hash)"
}
else { 'RAR: Rar.exe yok, atlandi' }
"BITTI $(Get-Date -Format s)"
