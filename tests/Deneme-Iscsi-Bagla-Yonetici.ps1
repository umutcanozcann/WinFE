<#
YONETICI PowerShell. Inceleme penceresinin "Hizli bagla (iSCSI)" adimini (agent.go iscsiBagla) aynen uygular,
sonra diski SALT OKUNUR acip -Sure saniye sirali okur ve o aradaki Wi-Fi olaylarini yazar. Diski BAGLI BIRAKIR.
Hedefe yazmaz; bu PC'de MSiSCSI hizmetini baslatir. Sonuc: work\iscsi-bagla-deneme.txt
#>
param([string]$Ip = '192.0.2.10', [int]$Port = 3260, [string]$Iqn = 'iqn.2026-11.net.winfe:cozulmus-c-00000000',
    [int]$Baglanti = 4, [int]$Sure = 90, [string]$Kok = (Split-Path $PSScriptRoot -Parent))
$o = Join-Path $Kok 'work\iscsi-bagla-deneme.txt'
function Yaz($s) { Add-Content -LiteralPath $o -Value ("{0}  {1}" -f (Get-Date -Format HH:mm:ss), $s) -Encoding UTF8 }
Set-Content -LiteralPath $o -Value "BASLADI $(Get-Date -Format s)" -Encoding UTF8
$t0 = Get-Date
try {
    if ((Get-Service MSiSCSI).Status -ne 'Running') { Start-Service MSiSCSI; Yaz 'MSiSCSI baslatildi' }
    & netsh.exe advfirewall firewall delete rule name=WinFE-Ayir-gecici | Out-Null
    if (-not (Get-IscsiTargetPortal | Where-Object { $_.TargetPortalAddress -eq $Ip -and $_.TargetPortalPortNumber -eq $Port })) { New-IscsiTargetPortal -TargetPortalAddress $Ip -TargetPortalPortNumber $Port -ErrorAction Stop | Out-Null } else { Update-IscsiTargetPortal -TargetPortalAddress $Ip -TargetPortalPortNumber $Port -ErrorAction Stop }
    $s = Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object { $_.TargetNodeAddress -eq $Iqn } | Select-Object -First 1
    if (-not $s) {
        $s = Connect-IscsiTarget -NodeAddress $Iqn -TargetPortalAddress $Ip -TargetPortalPortNumber $Port -ErrorAction Stop
        for ($i = 1; $i -lt $Baglanti; $i++) { & iscsicli.exe AddConnection $s.SessionIdentifier 'ROOT\ISCSIPRT\0000_0' '*' $Ip $Port '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' | Out-Null }
        Start-Sleep 4
    }
    $d = $s | Get-Disk
    Yaz ("BAGLANDI baglanti={0} disk={1} saltokunur={2} boyut={3}" -f (Get-IscsiSession | Where-Object SessionIdentifier -eq $s.SessionIdentifier).NumberOfConnections, $d.Number, $d.IsReadOnly, $d.Size)
    $fs = New-Object IO.FileStream ("\\.\PhysicalDrive$($d.Number)", [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite, 1048576)
    $buf = New-Object byte[] 1048576; $top = 0L; $son = 0L; $sw = [Diagnostics.Stopwatch]::StartNew(); $sonT = 0.0; $hata = 0
    try {
        while ($sw.Elapsed.TotalSeconds -lt $Sure) {
            try { $n = $fs.Read($buf, 0, $buf.Length); if ($n -le 0) { break }; $top += $n }
            catch { $hata++; Yaz "OKUMA HATASI: $($_.Exception.Message)"; if ($hata -ge 5) { break }; Start-Sleep 2 }
            if ($sw.Elapsed.TotalSeconds - $sonT -ge 10) {
                $gec = $sw.Elapsed.TotalSeconds
                Yaz ("OKUMA islenen/toplam {0:N0}/{1} sn  toplam={2:N0} MB  son 10 sn={3:N1} MB/sn  oturum baglantisi={4}" -f $gec, $Sure, ($top / 1MB), (($top - $son) / 1MB / ($gec - $sonT)), (Get-IscsiSession | Where-Object TargetNodeAddress -eq $Iqn).NumberOfConnections)
                $son = $top; $sonT = $gec
            }
        }
    } finally { $fs.Close() }
    Yaz ("OKUMA BITTI {0:N0} MB / {1:N0} sn = {2:N1} MB/sn  hata={3}" -f ($top / 1MB), $sw.Elapsed.TotalSeconds, ($top / 1MB / $sw.Elapsed.TotalSeconds), $hata)
    $d2 = Get-Disk -Number $d.Number -ErrorAction SilentlyContinue
    Yaz ("SON DURUM disk={0} durum={1} oturum bagli={2}" -f $d.Number, $d2.OperationalStatus, (Get-IscsiSession | Where-Object TargetNodeAddress -eq $Iqn).IsConnected)
}
catch { Yaz "HATA $($_.Exception.Message)" }
$ol = Get-WinEvent -FilterHashtable @{LogName = 'Microsoft-Windows-WLAN-AutoConfig/Operational'; StartTime = $t0 } -ErrorAction SilentlyContinue | Sort-Object TimeCreated
Yaz "WLAN OLAYI (bu PC): $(@($ol).Count)"
foreach ($e in $ol) { Yaz ("  {0:HH:mm:ss} {1} {2}" -f $e.TimeCreated, $e.Id, ($e.Message -split "`n")[0]) }
$is = Get-WinEvent -FilterHashtable @{LogName = 'System'; ProviderName = 'iScsiPrt'; StartTime = $t0 } -ErrorAction SilentlyContinue | Sort-Object TimeCreated
Yaz "iScsiPrt OLAYI: $(@($is).Count)"
foreach ($e in $is) { Yaz ("  {0:HH:mm:ss} {1} {2}" -f $e.TimeCreated, $e.Id, ($e.Message -split "`n")[0]) }
Yaz 'BITTI'
