$o = Join-Path (Split-Path $PSScriptRoot -Parent) 'work\iscsi-temizlik.txt'
& {
    '--- once'; Get-IscsiTargetPortal | ForEach-Object { "portal $($_.TargetPortalAddress):$($_.TargetPortalPortNumber)" }
    Get-IscsiSession | ForEach-Object { "oturum $($_.TargetNodeAddress) bagli=$($_.IsConnected) baglanti=$($_.NumberOfConnections)" }
    $bagli = @(Get-IscsiSession | Where-Object IsConnected | ForEach-Object { $_.TargetNodeAddress })
    Get-IscsiSession | Where-Object { $_.TargetNodeAddress -like 'iqn.2026-11.net.winfe:*' -and -not $_.IsConnected } | ForEach-Object {
        try { Disconnect-IscsiTarget -NodeAddress $_.TargetNodeAddress -Confirm:$false -ErrorAction Stop; "kopuk oturum kapatildi: $($_.TargetNodeAddress)" } catch { "oturum kapatilamadi $($_.TargetNodeAddress): $($_.Exception.Message)" }
    }
    $kalsin = @(Get-IscsiConnection | ForEach-Object { "$($_.TargetAddress):$($_.TargetPortNumber)" } | Select-Object -Unique)
    "kullanilan portal: $($kalsin -join ', ')"
    Get-IscsiTargetPortal | ForEach-Object {
        $ad = "$($_.TargetPortalAddress):$($_.TargetPortalPortNumber)"
        if ($kalsin -notcontains $ad) {
            $r = & iscsicli.exe RemoveTargetPortal $_.TargetPortalAddress $_.TargetPortalPortNumber 2>&1 | Out-String
            "portal $ad kaldirma: $(($r -split "`r?`n" | Where-Object { $_ -match 'completed|error|failed|not' } | Select-Object -First 1))"
        }
    }
    '--- sonra'; Get-IscsiTargetPortal | ForEach-Object { "portal $($_.TargetPortalAddress):$($_.TargetPortalPortNumber)" }
    Get-IscsiSession | ForEach-Object { "oturum $($_.TargetNodeAddress) bagli=$($_.IsConnected) baglanti=$($_.NumberOfConnections)" }
    Get-IscsiTarget | ForEach-Object { "hedef $($_.NodeAddress) bagli=$($_.IsConnected)" }
} *> $o
