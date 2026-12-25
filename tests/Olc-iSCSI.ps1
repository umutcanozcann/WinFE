<#
YONETICI PowerShell. Hedefteki iSCSI diskine baglanir ve hizi olcer: 1, 2, 4 baglantiyla; es zamanli istek 1, 4, 8, 16.
  .\tests\Olc-iSCSI.ps1 -Ip 192.0.2.10 -Port 3263 [-Birak]
-Birak verilmezse sonunda ayrilir ve MSiSCSI hizmeti onceki durumuna doner. Yalniz OKUR.
Sonuc: work\iscsi-hiz-sonuc.txt
#>
param([Parameter(Mandatory)][string]$Ip, [int]$Port = 3260, [string]$Hedef = '*:disk1', [switch]$Birak)
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$o = Join-Path $kok 'work\iscsi-hiz-sonuc.txt'
$exe = Join-Path $kok 'dist\winfe-usbdisk.exe'
& {
    $onceki = (Get-Service MSiSCSI).Status
    "MSiSCSI onceki durum: $onceki  zaman=$(Get-Date -Format s)"
    if ($onceki -ne 'Running') { Start-Service MSiSCSI }
    try {
        New-IscsiTargetPortal -TargetPortalAddress $Ip -TargetPortalPortNumber $Port | Out-Null
        $t = Get-IscsiTarget | Where-Object { $_.NodeAddress -like 'iqn.2026-11.net.winfe:*' -and $_.NodeAddress -like $Hedef } | Select-Object -First 1
        if (-not $t) { throw "hedef bulunamadi: $((Get-IscsiTarget).NodeAddress -join ', ')" }
        "hedef: $($t.NodeAddress)"
        $s = Connect-IscsiTarget -NodeAddress $t.NodeAddress -TargetPortalAddress $Ip -TargetPortalPortNumber $Port
        Start-Sleep 8
        $d = Get-Disk | Where-Object { $_.BusType -eq 'iSCSI' -and $_.FriendlyName -like 'WinFE*' } | Select-Object -First 1
        "disk=$($d.Number) $($d.FriendlyName) boyut=$($d.Size) saltokunur=$($d.IsReadOnly)"
        if (-not $d.IsReadOnly) { throw 'disk salt okunur degil; olcum yapilmadi' }
        $fs = New-Object IO.FileStream("\\.\PhysicalDrive$($d.Number)", [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite, 1)
        $b = New-Object byte[] 512; [void]$fs.Read($b, 0, 512); $fs.Close()
        "LBA0 SHA256: " + (-join ([Security.Cryptography.SHA256]::Create().ComputeHash($b) | ForEach-Object { $_.ToString('x2') }))
        $baglanti = 1
        foreach ($hedefBaglanti in 1, 2, 4, 8) {
            while ($baglanti -lt $hedefBaglanti) {
                $r = & iscsicli.exe AddConnection $s.SessionIdentifier 'ROOT\ISCSIPRT\0000_0' '*' $Ip $Port '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' 2>&1 | Out-String
                if ($r -notmatch 'completed successfully') { "baglanti eklenemedi: $($r.Trim())"; break }
                $baglanti++
            }
            Start-Sleep 1
            "--- baglanti sayisi: $((Get-IscsiSession | Where-Object SessionIdentifier -eq $s.SessionIdentifier).NumberOfConnections)"
            foreach ($is in 1, 8, 32) { & $exe -oku-hiz $d.Number -is $is -blok 1048576 2>&1 }
        }
        '--- 256 KB blok, 16 es zamanli'
        & $exe -oku-hiz $d.Number -is 16 -blok 262144 2>&1
    }
    catch { "HATA: $($_ | Out-String)" }
    finally {
        if (-not $Birak) {
            Get-IscsiSession | Where-Object TargetNodeAddress -like 'iqn.2026-11.net.winfe:*' | ForEach-Object { Disconnect-IscsiTarget -NodeAddress $_.TargetNodeAddress -Confirm:$false -ErrorAction SilentlyContinue }
            Remove-IscsiTargetPortal -TargetPortalAddress $Ip -TargetPortalPortNumber $Port -Confirm:$false -ErrorAction SilentlyContinue
            if ($onceki -ne 'Running') { Stop-Service MSiSCSI -Force -ErrorAction SilentlyContinue }
        }
        "MSiSCSI son durum: $((Get-Service MSiSCSI).Status)"
    }
} *> $o
