<#
YONETICI PowerShell. Cozulmus birim sunumunu bu PC'de dener: BitLocker'li ve acik C: birimi "-birim C:" ile
iSCSI hedefi olarak (yalniz 127.0.0.1) sunulur, Windows iSCSI baslaticisiyla baglanir; yapay MBR'nin tanindigi,
birimin baglandigi, dosya ozetinin C:'deki ile ayni oldugu ve yazmanin reddedildigi denetlenir.
Sonuc: work\birim-deneme-sonuc.txt
#>
param([string]$Harf = 'C')
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$o = Join-Path $kok 'work\birim-deneme-sonuc.txt'
$port = 3261
$dosya = 'Windows\System32\notepad.exe'
& {
    "zaman: $(Get-Date -Format s)  birim: ${Harf}:"
    Get-CimInstance -Namespace root/CIMV2/Security/MicrosoftVolumeEncryption -ClassName Win32_EncryptableVolume |
        Where-Object DriveLetter -eq "${Harf}:" | ForEach-Object { "BitLocker ${Harf}: koruma=$($_.ProtectionStatus) donusum=$($_.ConversionStatus)" }
    $svc = Get-Service MSiSCSI
    $onceki = $svc.Status
    "MSiSCSI onceki durum: $onceki"
    if ($onceki -ne 'Running') { Start-Service MSiSCSI }
    $p = Start-Process (Join-Path $kok 'dist\WinFE-Hedef.exe') -ArgumentList '-birim', "${Harf}:", '-iscsi', '-listen', "127.0.0.1:$port", '-allow', '127.0.0.1' `
        -PassThru -WindowStyle Hidden -RedirectStandardOutput (Join-Path $kok 'work\birim-deneme-sunucu.jsonl')
    try {
        Start-Sleep 2
        New-IscsiTargetPortal -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port | Out-Null
        $t = Get-IscsiTarget | Where-Object NodeAddress -like 'iqn.2026-11.net.winfe:cozulmus*'
        "hedefler: $($t.NodeAddress -join ', ')"
        $s = Connect-IscsiTarget -NodeAddress $t[0].NodeAddress -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port
        Start-Sleep 10
        $d = Get-Disk | Where-Object { $_.BusType -eq 'iSCSI' -and $_.FriendlyName -like '*Cozulmus*' }
        $d | Select-Object Number, FriendlyName, PartitionStyle, Size, IsReadOnly, IsOffline, OperationalStatus | Format-List | Out-String
        if ($d.IsOffline) { 'disk cevrimdisi geldi (SAN ilkesi); cevrimici yapilmadi' }
        $bol = Get-Partition -DiskNumber $d.Number
        $bol | Select-Object PartitionNumber, DriveLetter, Offset, Size, Type, AccessPaths | Format-List | Out-String
        $v = $bol | Get-Volume
        $v | Select-Object DriveLetter, FileSystem, FileSystemLabel, Size, HealthStatus | Format-List | Out-String
        $yol = ($bol.AccessPaths | Where-Object { $_ -like '\\?\Volume*' } | Select-Object -First 1)
        if ($bol.DriveLetter) { $yol = "$($bol.DriveLetter):\" }
        if ($yol) {
            "erisim yolu: $yol"
            $h1 = (Get-FileHash -LiteralPath "$yol$dosya" -Algorithm SHA256).Hash
            $h2 = (Get-FileHash -LiteralPath "${Harf}:\$dosya" -Algorithm SHA256).Hash
            "$dosya  ag uzerinden=$h1  yerel=$h2  esit=$($h1 -eq $h2)"
            "kok dizin oge sayisi: ag=$((Get-ChildItem -LiteralPath $yol -Force -ErrorAction SilentlyContinue).Count) yerel=$((Get-ChildItem -LiteralPath "${Harf}:\" -Force -ErrorAction SilentlyContinue).Count)"
            try { [IO.File]::WriteAllText("${yol}WINFE-YAZMA-DENEMESI.TXT", 'x'); 'YAZILDI (HATA)' } catch { "yazma reddedildi: $($_.Exception.InnerException.Message)" }
        }
        else { 'birim baglanmadi (erisim yolu yok)' }
    }
    catch { "HATA: $($_ | Out-String)" }
    finally {
        Get-IscsiSession | Where-Object TargetNodeAddress -like 'iqn.2026-11.net.winfe:cozulmus*' | ForEach-Object { Disconnect-IscsiTarget -NodeAddress $_.TargetNodeAddress -Confirm:$false -ErrorAction SilentlyContinue }
        & iscsicli.exe RemoveTargetPortal 127.0.0.1 $port 2>&1 | Out-Null
        Start-Sleep 1
        if (-not $p.HasExited) { $p | Stop-Process -Force }
        if ($onceki -ne 'Running') { Stop-Service MSiSCSI -Force -ErrorAction SilentlyContinue }
        "MSiSCSI son durum: $((Get-Service MSiSCSI).Status)"
        '--- sunucu gunlugunun son satirlari'
        Get-Content (Join-Path $kok 'work\birim-deneme-sunucu.jsonl') -Tail 6
    }
} *> $o
