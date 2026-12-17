<#
Durma olcumu (yonetici gerekmez). Iki tarafta saniyelik ag sayaclarini kaydeder, arada USB/IP (ya da -Yol iscsi-olc)
ile yuk baslatir. Hedefte SSH ile baslatilan kayitci yalniz OKUR (wlanapi durum + arayuz sayaclari) ve FLASH'a
(exe'nin yanina) yazar; hedef diske yazmaz. Sonuc: work\olc-<etiket>-pc.csv, work\olc-<etiket>-hedef.csv, -ozet.txt
#>
param([string]$Ip = '192.0.2.10', [string]$Etiket = (Get-Date -Format HHmmss), [int]$Sure = 100, [int]$BaglaSn = 12,
    [string]$Yol = 'usbip', [string]$BusId = '1-3', [string]$Kok = (Split-Path $PSScriptRoot -Parent),
    [string]$Usbip = 'usbip')
$w = Join-Path $Kok 'work'; $key = Join-Path $Kok 'yapilandirma\ssh\winfe_ed25519'
$sshArg = @('-p', '2222', '-i', $key, '-o', 'IdentitiesOnly=yes', '-o', 'StrictHostKeyChecking=no', '-o', 'UserKnownHostsFile=NUL', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', '-o', 'ServerAliveInterval=5', '-o', 'ServerAliveCountMax=100', '-o', 'LogLevel=ERROR', "winfe@$Ip")
$hedefDosya = "winfe-olc-$Etiket.csv"
$hedefPs = @"
`$ProgressPreference='SilentlyContinue'
Add-Type @'
using System; using System.Runtime.InteropServices;
public class WQ { [DllImport("wlanapi.dll")] public static extern uint WlanOpenHandle(uint v, IntPtr r, out uint n, out IntPtr h);
[DllImport("wlanapi.dll")] public static extern uint WlanEnumInterfaces(IntPtr h, IntPtr r, out IntPtr l);
[DllImport("wlanapi.dll")] public static extern uint WlanQueryInterface(IntPtr h, IntPtr g, int op, IntPtr r, out uint sz, out IntPtr d, IntPtr t);
[DllImport("wlanapi.dll")] public static extern void WlanFreeMemory(IntPtr p); }
'@
`$n=0; `$h=[IntPtr]::Zero; [void][WQ]::WlanOpenHandle(2,[IntPtr]::Zero,[ref]`$n,[ref]`$h); `$l=[IntPtr]::Zero; [void][WQ]::WlanEnumInterfaces(`$h,[IntPtr]::Zero,[ref]`$l); `$g=[IntPtr]::Add(`$l,8)
`$ni = [Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces() | Where-Object { `$_.NetworkInterfaceType -eq 'Wireless80211' -and `$_.OperationalStatus -eq 'Up' } | Select-Object -First 1
`$yol = Join-Path (Split-Path (Get-Process -Name 'WinFE-Hedef*' | Select-Object -First 1).Path) '$hedefDosya'
`$sw = [IO.StreamWriter]::new(`$yol, `$false, [Text.Encoding]::ASCII); `$sw.AutoFlush = `$true
`$sw.WriteLine('saat,durum,sinyal,rx_kbit,tx_kbit,alinan_bayt,gonderilen_bayt,alinan_paket,gonderilen_paket,alinan_atilan,giden_atilan,alinan_hata,giden_hata')
`$son = (Get-Date).AddSeconds($Sure)
while ((Get-Date) -lt `$son) {
  `$sz=0; `$d=[IntPtr]::Zero; `$r=[WQ]::WlanQueryInterface(`$h,`$g,7,[IntPtr]::Zero,[ref]`$sz,[ref]`$d,[IntPtr]::Zero)
  if (`$r -eq 0) { `$st=[Runtime.InteropServices.Marshal]::ReadInt32(`$d,0); `$sg=[Runtime.InteropServices.Marshal]::ReadInt32(`$d,576); `$rx=[Runtime.InteropServices.Marshal]::ReadInt32(`$d,580); `$tx=[Runtime.InteropServices.Marshal]::ReadInt32(`$d,584); [WQ]::WlanFreeMemory(`$d) } else { `$st=-1; `$sg=0; `$rx=0; `$tx=0 }
  `$s = `$ni.GetIPv4Statistics()
  `$sw.WriteLine(('{0:HH:mm:ss.fff},{1},{2},{3},{4},{5},{6},{7},{8},{9},{10},{11},{12}' -f (Get-Date),`$st,`$sg,`$rx,`$tx,`$s.BytesReceived,`$s.BytesSent,`$s.UnicastPacketsReceived,`$s.UnicastPacketsSent,`$s.IncomingPacketsDiscarded,`$s.OutgoingPacketsDiscarded,`$s.IncomingPacketsWithErrors,`$s.OutgoingPacketsWithErrors))
  Start-Sleep -Milliseconds 500
}
`$sw.Close(); 'KAYITCI BITTI ' + `$yol
"@
$enc = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($hedefPs))
"BASLADI $(Get-Date -Format HH:mm:ss) etiket=$Etiket yol=$Yol"
$hedefIs = Start-Process ssh.exe -ArgumentList ($sshArg + "powershell -NoProfile -EncodedCommand $enc") -WindowStyle Hidden -PassThru -RedirectStandardOutput "$w\olc-$Etiket-ssh.txt" -RedirectStandardError "$w\olc-$Etiket-ssh-hata.txt"
$ni = [Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces() | Where-Object { $_.GetIPProperties().UnicastAddresses.Address.IPAddressToString -contains '192.0.2.11' } | Select-Object -First 1
$pc = [IO.StreamWriter]::new("$w\olc-$Etiket-pc.csv", $false, [Text.Encoding]::ASCII); $pc.AutoFlush = $true
$pc.WriteLine('saat,olay,alinan_bayt,gonderilen_bayt,alinan_paket,gonderilen_paket,alinan_atilan,giden_atilan,alinan_hata,giden_hata,kesif_ms')
$udp = New-Object Net.Sockets.UdpClient (New-Object Net.IPEndPoint ([Net.IPAddress]::Parse('192.0.2.11'), 0)); $udp.Client.ReceiveTimeout = 300
$ara = [Text.Encoding]::UTF8.GetBytes('{"t":"ARA"}'); $ep = New-Object Net.IPEndPoint ([Net.IPAddress]::Any, 0)
$t0 = Get-Date; $baglandi = $false; $is = $null; $sonYaz = 0
while (((Get-Date) - $t0).TotalSeconds -lt $Sure) {
    $gec = ((Get-Date) - $t0).TotalSeconds; $olay = ''
    if (-not $baglandi -and $gec -ge $BaglaSn) {
        $baglandi = $true; $olay = "BAGLA-$Yol"
        if ($Yol -eq 'usbip') { $is = Start-Process $Usbip -ArgumentList 'attach', '-r', $Ip, '-b', $BusId -WindowStyle Hidden -PassThru -RedirectStandardOutput "$w\olc-$Etiket-usbip.txt" }
        elseif ($Yol -eq 'uyandir') {
            # denetim: hedefe hic baglanmadan bu PC'deki USB diskleri uyandir (yalniz okur: disk sorgusu + kok dizin listesi)
            $is = Start-Process powershell -ArgumentList '-NoProfile', '-Command', "`$sw=[Diagnostics.Stopwatch]::StartNew(); Get-Disk | Where-Object BusType -eq 'USB' | Get-Partition | Where-Object DriveLetter | ForEach-Object { `$t=`$sw.Elapsed.TotalSeconds; [void](Get-ChildItem (`$_.DriveLetter + ':\') -Force -ErrorAction SilentlyContinue); '{0}: {1:N1} sn' -f `$_.DriveLetter, (`$sw.Elapsed.TotalSeconds-`$t) }" -WindowStyle Hidden -PassThru -RedirectStandardOutput "$w\olc-$Etiket-uyandir.txt"
        }
        elseif ($Yol -eq 'iscsi-olc') { $is = Start-Process (Join-Path $Kok 'dist\winfe-usbdisk.exe') -ArgumentList '-iscsi-olc', "${Ip}:3260" -WindowStyle Hidden -PassThru -RedirectStandardOutput "$w\olc-$Etiket-iscsi.txt" }
    }
    while ($udp.Available -gt 0) { [void]$udp.Receive([ref]$ep) }
    $k = [Diagnostics.Stopwatch]::StartNew(); [void]$udp.Send($ara, $ara.Length, $Ip, 3241)
    try { [void]$udp.Receive([ref]$ep); $ms = [int]$k.Elapsed.TotalMilliseconds } catch { $ms = -1 }
    $s = $ni.GetIPv4Statistics()
    $pc.WriteLine(('{0:HH:mm:ss.fff},{1},{2},{3},{4},{5},{6},{7},{8},{9},{10}' -f (Get-Date), $olay, $s.BytesReceived, $s.BytesSent, $s.UnicastPacketsReceived, $s.UnicastPacketsSent, $s.IncomingPacketsDiscarded, $s.OutgoingPacketsDiscarded, $s.IncomingPacketsWithErrors, $s.OutgoingPacketsWithErrors, $ms))
    if ($gec - $sonYaz -ge 20) { $sonYaz = $gec; "OLCUM islenen/toplam {0:N0}/{1} sn  kesif={2} ms" -f $gec, $Sure, $ms }
    $kal = 500 - $k.ElapsedMilliseconds; if ($kal -gt 0) { Start-Sleep -Milliseconds $kal }
}
$pc.Close(); $udp.Close()
if ($Yol -eq 'usbip') { & $Usbip detach --all 2>&1 | Out-Null; 'usbip: hepsi ayrildi' }
"OLCUM BITTI $(Get-Date -Format HH:mm:ss); hedef kayitcisi bekleniyor"
[void]$hedefIs.WaitForExit(40000)
$al = Start-Process ssh.exe -ArgumentList ($sshArg + "for %d in (D E F G H) do @if exist %d:\$hedefDosya type %d:\$hedefDosya") -WindowStyle Hidden -PassThru -Wait -RedirectStandardOutput "$w\olc-$Etiket-hedef.csv"
"HEDEF KAYDI: $((Get-Content "$w\olc-$Etiket-hedef.csv" -ErrorAction SilentlyContinue).Count) satir; PC KAYDI: $((Get-Content "$w\olc-$Etiket-pc.csv").Count) satir"
'BITTI'
