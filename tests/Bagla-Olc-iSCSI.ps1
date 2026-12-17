<#
YONETICI PowerShell. Eski WinFE iSCSI kayitlarini temizler, hedefteki diski N baglantiyla baglar (bagli birakir),
LBA 0 ozetini alir ve ham disk hizini olcer. Yalniz OKUR.
  .\tests\Bagla-Olc-iSCSI.ps1 -Ip 192.0.2.10 [-Hedef '*:disk2'] [-Baglanti 4]
Sonuc: work\iscsi-bagla-olc.txt
#>
param([Parameter(Mandatory)][string]$Ip, [int]$Port = 3260, [string]$Hedef = '*:disk2', [int]$Baglanti = 4)
$kok = Split-Path $PSScriptRoot -Parent
$o = Join-Path $kok 'work\iscsi-bagla-olc.txt'
& {
    try {
        if ((Get-Service MSiSCSI).Status -ne 'Running') { Start-Service MSiSCSI }
        '--- eski kayitlar'
        Get-IscsiSession -ErrorAction SilentlyContinue | ForEach-Object {
            "oturum $($_.TargetNodeAddress) bagli=$($_.IsConnected)"
            if ($_.TargetNodeAddress -like 'iqn.2026-11.net.winfe:*') { Disconnect-IscsiTarget -NodeAddress $_.TargetNodeAddress -Confirm:$false -ErrorAction SilentlyContinue }
        }
        Get-IscsiTargetPortal -ErrorAction SilentlyContinue | ForEach-Object {
            "portal $($_.TargetPortalAddress):$($_.TargetPortalPortNumber)"
            Remove-IscsiTargetPortal -TargetPortalAddress $_.TargetPortalAddress -TargetPortalPortNumber $_.TargetPortalPortNumber -Confirm:$false -ErrorAction SilentlyContinue
        }
        New-IscsiTargetPortal -TargetPortalAddress $Ip -TargetPortalPortNumber $Port | Out-Null
        $t = Get-IscsiTarget | Where-Object { $_.NodeAddress -like 'iqn.2026-11.net.winfe:*' -and $_.NodeAddress -like $Hedef } | Select-Object -First 1
        if (-not $t) { throw "hedef bulunamadi: $((Get-IscsiTarget).NodeAddress -join ', ')" }
        "hedef: $($t.NodeAddress)"
        $s = Connect-IscsiTarget -NodeAddress $t.NodeAddress -TargetPortalAddress $Ip -TargetPortalPortNumber $Port
        for ($i = 1; $i -lt $Baglanti; $i++) { & iscsicli.exe AddConnection $s.SessionIdentifier 'ROOT\ISCSIPRT\0000_0' '*' $Ip $Port '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' | Out-Null }
        Start-Sleep 6
        $d = Get-Disk | Where-Object { $_.BusType -eq 'iSCSI' -and $_.FriendlyName -like 'WinFE*' } | Select-Object -First 1
        "disk=$($d.Number) $($d.FriendlyName) saltokunur=$($d.IsReadOnly) baglanti=$((Get-IscsiSession | Where-Object SessionIdentifier -eq $s.SessionIdentifier).NumberOfConnections)"
        $fs = New-Object IO.FileStream("\\.\PhysicalDrive$($d.Number)", [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite, 1)
        $b = New-Object byte[] 512; [void]$fs.Read($b, 0, 512); $fs.Close()
        'LBA0 SHA256: ' + (-join ([Security.Cryptography.SHA256]::Create().ComputeHash($b) | ForEach-Object { $_.ToString('x2') }))
        foreach ($a in @(@(1, 1048576), @(1, 4194304), @(1, 16777216), @(8, 1048576), @(32, 1048576))) {
            & (Join-Path $kok 'dist\winfe-usbdisk.exe') -oku-hiz $d.Number -is $a[0] -blok $a[1]
        }
    }
    catch { 'HATA ' + ($_ | Out-String) }
} *> $o
