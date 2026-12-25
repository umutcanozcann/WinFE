<#
YONETICI PowerShell. iSCSI hedefini bu PC'de deneme imajiyla (work\test.img) Windows iSCSI baslaticisi uzerinden dener:
baglanma, salt okunurluk, dosya ozeti, yazma reddi, ikinci baglanti (MCS), ayirma.
MSiSCSI hizmeti deneme icin baslatilir; onceden kapaliysa sonunda yeniden durdurulur.
Sonuc: work\iscsi-deneme-sonuc.txt
#>
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$o = Join-Path $kok 'work\iscsi-deneme-sonuc.txt'
$port = 3261
& {
    $svc = Get-Service MSiSCSI
    $onceki = $svc.Status
    "MSiSCSI onceki durum: $onceki / $($svc.StartType)"
    if ($onceki -ne 'Running') { Start-Service MSiSCSI }
    $p = Start-Process (Join-Path $kok 'dist\winfe-usbdisk.exe') -ArgumentList '-image', "`"$kok\work\test.img`"", '-iscsi', '-listen', "127.0.0.1:$port", '-allow', '127.0.0.1' `
        -PassThru -WindowStyle Hidden -RedirectStandardOutput (Join-Path $kok 'work\iscsi-deneme-sunucu.jsonl')
    try {
        Start-Sleep 1
        New-IscsiTargetPortal -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port | Out-Null
        $t = Get-IscsiTarget | Where-Object NodeAddress -like 'iqn.2026-11.net.winfe:*'
        "hedefler: $($t.NodeAddress -join ', ')"
        $s = Connect-IscsiTarget -NodeAddress $t[0].NodeAddress -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port
        "oturum: $($s.SessionIdentifier) baglanti=$($s.NumberOfConnections)"
        Start-Sleep 8
        $d = Get-Disk | Where-Object { $_.BusType -eq 'iSCSI' -and $_.FriendlyName -like 'WinFE*' }
        $d | Select-Object Number, FriendlyName, BusType, Size, IsReadOnly, OperationalStatus | Format-List | Out-String
        $v = Get-Volume | Where-Object FileSystemLabel -eq 'WINFETEST'
        if ($v.DriveLetter) {
            $h = (Get-FileHash "$($v.DriveLetter):\TEST.BIN" -Algorithm SHA256).Hash.ToLower()
            "birim $($v.DriveLetter): TEST.BIN ozeti $h  beklenen c8a945ca0b3b6d13ae529e3acfab8172f9b5d5dacb313b5f8a1a41a039a1a53a  esit=$($h -eq 'c8a945ca0b3b6d13ae529e3acfab8172f9b5d5dacb313b5f8a1a41a039a1a53a')"
            try { [IO.File]::WriteAllText("$($v.DriveLetter):\YAZMA.TXT", 'x'); 'YAZILDI (HATA)' } catch { "yazma reddedildi: $($_.Exception.InnerException.Message)" }
        }
        else { 'birim baglanmadi' }
        '--- ikinci baglanti (MCS)'
        & iscsicli.exe AddConnection $s.SessionIdentifier 'ROOT\ISCSIPRT\0000_0' '*' 127.0.0.1 $port '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' 2>&1 | Out-String
        Start-Sleep 2
        "baglanti sayisi: $((Get-IscsiSession | Where-Object SessionIdentifier -eq $s.SessionIdentifier).NumberOfConnections)"
        Get-IscsiConnection | Select-Object ConnectionIdentifier, TargetAddress, TargetPortNumber | Format-Table -AutoSize | Out-String
        if ($v.DriveLetter) {
            $sw = [Diagnostics.Stopwatch]::StartNew()
            $h2 = (Get-FileHash "$($v.DriveLetter):\TEST.BIN" -Algorithm SHA256).Hash.ToLower()
            "iki baglantiyla yeniden okuma: ozet esit=$($h2 -eq 'c8a945ca0b3b6d13ae529e3acfab8172f9b5d5dacb313b5f8a1a41a039a1a53a') ($([int]$sw.Elapsed.TotalMilliseconds) ms)"
        }
    }
    catch { "HATA: $($_ | Out-String)" }
    finally {
        Get-IscsiSession | Where-Object TargetNodeAddress -like 'iqn.2026-11.net.winfe:*' | ForEach-Object { Disconnect-IscsiTarget -NodeAddress $_.TargetNodeAddress -Confirm:$false -ErrorAction SilentlyContinue }
        Remove-IscsiTargetPortal -TargetPortalAddress 127.0.0.1 -TargetPortalPortNumber $port -Confirm:$false -ErrorAction SilentlyContinue
        Start-Sleep 1
        if (-not $p.HasExited) { $p | Stop-Process -Force }
        if ($onceki -ne 'Running') { Stop-Service MSiSCSI -Force -ErrorAction SilentlyContinue }
        "MSiSCSI son durum: $((Get-Service MSiSCSI).Status)"
        "imaj ozeti: $((Get-FileHash (Join-Path $kok 'work\test.img')).Hash.ToLower())  (uretimdeki: f915a7efa74c4434f8990a3a6af7273b6070917787eccf0a36ee86881fdffac4)"
    }
} *> $o
