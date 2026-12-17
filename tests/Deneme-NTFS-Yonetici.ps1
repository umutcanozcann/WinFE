<#
YONETICI PowerShell'de calistirilir. Iki seyi olcer:
 1) Fiziksel disk yolu: winfe-usbdisk -list ciktisi Get-Disk ile ayni mi.
 2) NTFS: yazma korumali USB/IP diskindeki NTFS birimini Windows bagliyor mu
    (temiz birim ve "kirli" bayragi set edilmis birim).
Gecici 256 MB VHD olusturur (work\ntfs-test.vhd), sonunda ayirir. Baska diske dokunmaz.
Sonuc: work\ntfs-deneme-sonuc.txt
DURUM: yazildi, henuz CALISTIRILMADI.
#>
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$exe = Join-Path $kok 'dist\winfe-usbdisk.exe'
$usbip = 'usbip'  # PATH uzerinden; tam yol verilebilir
$vhd = Join-Path $kok 'work\ntfs-test.vhd'
$sonuc = Join-Path $kok 'work\ntfs-deneme-sonuc.txt'
Start-Transcript -Path $sonuc | Out-Null

function Diskpart([string]$betik) { $betik | diskpart.exe | Out-Host }
if (Test-Path 'T:\') { Stop-Transcript | Out-Null; throw 'T: harfi kullanimda; betikteki harfi degistirin.' }

'=== 1) fiziksel disk listesi'
& $exe -list
Get-Disk | Select-Object Number, FriendlyName, Size, LogicalSectorSize | Format-Table -AutoSize | Out-String

function Deneme([string]$ad, [bool]$kirli) {
    "=== 2) NTFS denemesi: $ad"
    if (Test-Path $vhd) { Remove-Item $vhd -Force }
    Diskpart "create vdisk file=`"$vhd`" maximum=256 type=fixed`nattach vdisk`ncreate partition primary`nformat fs=ntfs quick label=NTFSTEST`nassign letter=T"
    $veri = New-Object byte[] (8MB); (New-Object Random 42).NextBytes($veri)
    [IO.File]::WriteAllBytes('T:\TEST.BIN', $veri)
    $beklenen = (Get-FileHash T:\TEST.BIN -Algorithm SHA256).Hash
    if ($kirli) { & fsutil.exe dirty set T: }
    Diskpart "select vdisk file=`"$vhd`"`ndetach vdisk"
    $once = (Get-FileHash $vhd -Algorithm SHA256).Hash

    $p = Start-Process $exe -ArgumentList '-image', "`"$vhd`"", '-listen', '127.0.0.1:3251', '-allow', '127.0.0.1' -PassThru -WindowStyle Hidden
    try {
        Start-Sleep 1
        $port = (& $usbip --tcp-port 3251 attach -r 127.0.0.1 -b 1-1 --once -t | Select-Object -Last 1).Trim()
        "baglanan port: $port"
        Start-Sleep 10
        Get-Disk | Where-Object FriendlyName -like 'WinFE*' | Select-Object Number, FriendlyName, IsReadOnly, OperationalStatus | Format-Table -AutoSize | Out-String
        $v = Get-Volume | Where-Object FileSystemLabel -eq 'NTFSTEST'
        if (-not $v -or -not $v.DriveLetter) { "SONUC[$ad]: birim BAGLANMADI"; $v | Format-List | Out-String }
        else {
            $h = (Get-FileHash "$($v.DriveLetter):\TEST.BIN" -Algorithm SHA256).Hash
            "SONUC[$ad]: birim $($v.DriveLetter): baglandi; dosya ozeti " + $(if ($h -eq $beklenen) { 'AYNI' } else { 'FARKLI' })
            try { [IO.File]::WriteAllText("$($v.DriveLetter):\YAZMA.TXT", 'x'); "SONUC[$ad]: YAZILDI (HATA)" }
            catch { "SONUC[$ad]: yazma reddedildi: $($_.Exception.InnerException.Message)" }
        }
    }
    finally {
        # yalniz bu denemenin portu ayrilir; baska bagli USB/IP aygitlarina dokunulmaz
        if ($port -match '^\d+$') { & $usbip detach -p $port | Out-Null }
        Start-Sleep 2
        $p | Stop-Process -Force
    }
    $sonra = (Get-FileHash $vhd -Algorithm SHA256).Hash
    "SONUC[$ad]: VHD ozeti " + $(if ($once -eq $sonra) { 'DEGISMEDI' } else { 'DEGISTI (HATA)' })
}

Deneme 'temiz' $false
Deneme 'kirli' $true
Remove-Item $vhd -Force
Stop-Transcript | Out-Null
"Sonuc dosyasi: $sonuc"
