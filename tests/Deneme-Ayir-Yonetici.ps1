<#
YONETICI PowerShell. Inceleme penceresinin Ayir adimini (-iscsi-ayir) bu PC'de dener: C: birimi 127.0.0.1:3261'den
iSCSI ile sunulur, baglanir, birimde bir dosya ACIK tutulur.
Beklenen: (2) baglanti canliyken Ayir "currently being used" hatasini bildirir, oturum kalir;
          (3) sunucu oldurulunce (baglanti kopar) Ayir, disk aygitinin dusmesini bekleyip oturumu kapatir.
Yalniz bu denemenin hedefine dokunur; baska WinFE oturumlari (gercek hedef) oldugu gibi kalir.
Sonuc: work\ayir-deneme-sonuc.txt
#>
param([string]$Exe = (Join-Path (Split-Path $PSScriptRoot -Parent) 'dist\winfe-usbdisk.exe'))
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$o = Join-Path $kok 'work\ayir-deneme-sonuc.txt'
$port = 3261
& {
    "zaman: $(Get-Date -Format s)  exe: $Exe"
    # Bu PC'nin C: biriminin hedef adi (seri no ile); baska hedeflere dokunulmaz.
    $seri = '{0:x8}' -f [uint32]('0x' + (Get-CimInstance Win32_LogicalDisk -Filter "DeviceID='C:'").VolumeSerialNumber)
    $iqn = "iqn.2026-11.net.winfe:cozulmus-c-$seri"
    $diger = { @(Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object TargetNodeAddress -ne $iqn | ForEach-Object { "$($_.TargetNodeAddress) bagli=$($_.IsConnected)" }) -join ' | ' }
    $kaldi = { [bool](Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object TargetNodeAddress -eq $iqn) }
    $digerOnce = & $diger
    "diger oturumlar (once): $digerOnce"
    if (& $kaldi) { "0) onceki denemeden kalan oturum: $(& $Exe -iscsi-ayir "127.0.0.1:$port,$iqn" | Out-String)".Trim() }
    $p = Start-Process $Exe -ArgumentList '-birim', 'C:', '-iscsi', '-listen', "127.0.0.1:$port", '-allow', '127.0.0.1' `
        -PassThru -WindowStyle Hidden -RedirectStandardOutput (Join-Path $kok 'work\ayir-deneme-sunucu.jsonl')
    $fs = $null
    try {
        Start-Sleep 2
        New-IscsiTargetPortal -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port | Out-Null
        $s = Connect-IscsiTarget -NodeAddress $iqn -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port
        Start-Sleep 8
        $d = $s | Get-Disk
        "1) baglandi: disk $($d.Number) cevrimdisi=$($d.IsOffline) saltokunur=$($d.IsReadOnly)"
        if ($d.IsOffline) { Set-Disk -Number $d.Number -IsOffline $false; Start-Sleep 5; '   (onceki denemelerden cevrimdisi kalmisti; cevrimici yapildi)' }
        $h = (Get-Partition -DiskNumber $d.Number | Where-Object DriveLetter).DriveLetter
        "   birim harfi: $h"
        $fs = [IO.File]::Open("${h}:\Windows\System32\notepad.exe", 'Open', 'Read', 'ReadWrite')
        "   dosya acik tutuluyor: $($fs.Name)"
        "2) baglanti canli, dosya acik -> Ayir: $(& $Exe -iscsi-ayir "127.0.0.1:$port,$iqn" | Out-String)".Trim()
        "   oturum kaldi mi: $(& $kaldi)"
        # 2b) dosya kapatilinca Ayir calisiyor mu (pencerenin verdigi ipucunun sinanmasi)
        $fs.Dispose(); $fs = $null; $t = Get-Date
        foreach ($bekle in 2, 8, 20) {
            Start-Sleep $bekle
            "2b) dosya kapatildi, +$([int]((Get-Date) - $t).TotalSeconds) sn -> Ayir: $(& $Exe -iscsi-ayir "127.0.0.1:$port,$iqn" | Out-String)".Trim()
            if (-not (& $kaldi)) { break }
        }
        "   oturum kaldi mi: $(& $kaldi)"
        if (-not (& $kaldi)) {
            New-IscsiTargetPortal -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port | Out-Null
            $s = Connect-IscsiTarget -NodeAddress $iqn -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port
            Start-Sleep 8
            $d = $s | Get-Disk
            $h = (Get-Partition -DiskNumber $d.Number | Where-Object DriveLetter).DriveLetter
            "   yeniden baglandi: disk $($d.Number) cevrimdisi=$($d.IsOffline) harf=$h"
        }
        $fs = [IO.File]::Open("${h}:\Windows\System32\notepad.exe", 'Open', 'Read', 'ReadWrite')
        $p | Stop-Process -Force
        $t = Get-Date
        "3) sunucu olduruldu (baglanti koptu), dosya hala acik -> Ayir: $(& $Exe -iscsi-ayir "127.0.0.1:$port,$iqn" | Out-String)".Trim()
        "   sure: $([int]((Get-Date) - $t).TotalSeconds) sn  oturum kaldi mi: $(& $kaldi)"
    }
    catch { "HATA: $($_ | Out-String)" }
    finally {
        if ($fs) { $fs.Dispose() }
        if (-not $p.HasExited) { $p | Stop-Process -Force }
        & iscsicli.exe RemoveTargetPortal 127.0.0.1 $port 2>&1 | Out-Null
        "bitis: deneme oturumu kaldi mi: $(& $kaldi)"
        $digerSon = & $diger
        "diger oturumlar (sonra): $digerSon"
        "diger oturumlar ayni mi: $($digerOnce -eq $digerSon)"
    }
} *> $o
