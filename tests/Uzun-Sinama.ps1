<#
Uzak diskin (iSCSI ya da USB/IP ile bagli, salt okunur) uzun sureli sinamasi. Yonetici gerekmez; yalniz OKUR.
Her -AralikDk dakikada bir tur, -Bitis saatine kadar:
  1) baglanti durumu: iSCSI oturumu (bagli mi, baglanti sayisi), disk (cevrimici, salt okunur), surucu harfi
  2) hedefin kesif yaniti (UDP 3241) ve disk durumu
  3) okuma: buyuk bir dosyadan, her turda baska dosya ve baska konumdan, Windows onbellegi ATLANARAK
     (FILE_FLAG_NO_BUFFERING) -OkuMB kadar sirali okuma; MB/sn ve en uzun tek okuma suresi
  4) son turdan beri Sistem gunlugundeki iSCSI/disk hata olaylari ve Wi-Fi/Ethernet surucu olaylari
Cikti: work\uzun-sinama.log (okunur satirlar), work\uzun-sinama.csv. Satir basi: TUR islenen/toplam i/N.
#>
param([string]$Harf = 'E', [string]$HedefIp = '192.0.2.50', [string]$YerelIp = '192.0.2.1', [string]$Bitis = '07:00',
    [int]$AralikDk = 10, [int]$OkuMB = 512, [int]$BoslukHer = 6, [int]$BoslukDk = 60, [string[]]$DosyaListesi = @(), [string]$Kok = (Split-Path $PSScriptRoot -Parent))
$log = Join-Path $Kok 'work\uzun-sinama.log'; $csv = Join-Path $Kok 'work\uzun-sinama.csv'
# Ekle: dosyaya paylasimli ekleme (baska bir surec dosyayi okurken de yazilabilsin; Add-Content bunu yapamadi ve
# 24.12.2026'da uc turun gunluk satiri kayboldu). Yazilamazsa en cok 5 kez yeniden dener.
function Ekle($yol, $satir) {
    for ($d = 0; $d -lt 5; $d++) {
        try { $fs = New-Object IO.FileStream ($yol, [IO.FileMode]::Append, [IO.FileAccess]::Write, ([IO.FileShare]::ReadWrite -bor [IO.FileShare]::Delete)); $b = [Text.Encoding]::UTF8.GetBytes($satir + "`r`n"); $fs.Write($b, 0, $b.Length); $fs.Close(); return } catch { Start-Sleep -Milliseconds 300 }
    }
}
function Yaz($s) { $satir = "{0}  {1}" -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $s; Ekle $log $satir; $satir }
$sonAn = [datetime]::Today.Add([timespan]::Parse($Bitis)); if ($sonAn -le (Get-Date)) { $sonAn = $sonAn.AddDays(1) }
# Tur zamanlari: -AralikDk arayla; her -BoslukHer turdan sonra bir kez -BoslukDk dakikalik BOS bekleme (hic okuma
# yapilmaz; uzun sure islem olmayinca baglantinin kopup kopmadigini sinamak icin). -BoslukHer 0: bosluk yok.
$zamanlar = New-Object Collections.Generic.List[datetime]; $z = Get-Date
while ($z -le $sonAn) { $zamanlar.Add($z); $ara1 = $AralikDk; if ($BoslukHer -gt 0 -and ($zamanlar.Count % $BoslukHer) -eq 0) { $ara1 = $BoslukDk }; $z = $z.AddMinutes($ara1) }
$toplam = $zamanlar.Count
if (-not (Test-Path $csv)) { 'zaman,tur,oturum_bagli,baglanti,disk_durum,salt_okunur,kesif,dosya,konum_gb,okunan_mb,sure_sn,mb_sn,en_uzun_okuma_ms,okuma_hata,olay_hata,ilk_okuma_ms,bos_dk' | Set-Content $csv -Encoding UTF8 }
Yaz "BASLADI harf=${Harf}: hedef=$HedefIp bitis=$($sonAn.ToString('yyyy-MM-dd HH:mm')) aralik=${AralikDk} dk, her $BoslukHer turda bir $BoslukDk dk bosluk, okuma=${OkuMB} MB, tur sayisi=$toplam"

# okunacak buyuk dosyalar: -DosyaListesi verildiyse onlar; yoksa her ust klasorde en cok 8 sn, toplam 90 sn dizin listeleme
$dosyalar = New-Object Collections.Generic.List[IO.FileInfo]
if ($DosyaListesi.Count -eq 0 -and (Test-Path (Join-Path $Kok 'work\uzun-sinama-dosyalar.txt'))) { $DosyaListesi = @(Get-Content (Join-Path $Kok 'work\uzun-sinama-dosyalar.txt') -Encoding UTF8 | Where-Object { $_ }) }
foreach ($d in $DosyaListesi) { try { $i = New-Object IO.FileInfo $d; if ($i.Exists) { $dosyalar.Add($i) } } catch {} }
if ($dosyalar.Count -eq 0) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    foreach ($k in (Get-ChildItem "${Harf}:\" -Directory -Force -ErrorAction SilentlyContinue | Where-Object { $_.Name -notmatch '^\$|System Volume' })) {
        if ($sw.Elapsed.TotalSeconds -gt 90 -or $dosyalar.Count -ge 12) { break }
        $ks = [Diagnostics.Stopwatch]::StartNew()
        try { foreach ($f in [IO.Directory]::EnumerateFiles($k.FullName, '*', 'AllDirectories')) { try { $i = New-Object IO.FileInfo $f; if ($i.Length -gt 2GB) { $dosyalar.Add($i) } } catch {}; if ($dosyalar.Count -ge 12 -or $ks.Elapsed.TotalSeconds -gt 8) { break } } } catch {}
    }
}
Yaz "okunacak dosya: $($dosyalar.Count) ($(($dosyalar | ForEach-Object { '{0:N1} GB' -f ($_.Length / 1GB) }) -join ', '))"
if ($dosyalar.Count -eq 0) { Yaz 'HATA okunacak buyuk dosya bulunamadi'; return }

$tampon = New-Object byte[] (4MB); $rnd = New-Object Random; $sonOlay = Get-Date; $kopma = 0; $oncekiBitis = Get-Date
for ($tur = 1; $tur -le $toplam; $tur++) {
    $bek = ($zamanlar[$tur - 1] - (Get-Date)).TotalSeconds; if ($bek -gt 0) { Start-Sleep -Seconds ([int]$bek) }
    $t0 = Get-Date; $bosDk = ($t0 - $oncekiBitis).TotalMinutes
    # 1) baglanti
    $o = @(Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object TargetNodeAddress -like 'iqn.2026-11.net.winfe:*')
    $bagli = [bool]($o | Where-Object IsConnected); $bs = ($o | Measure-Object NumberOfConnections -Sum).Sum
    $disk = try { Get-Partition -DriveLetter $Harf -ErrorAction Stop | Get-Disk } catch { $null }
    $dd = if ($disk) { "$($disk.OperationalStatus)" } else { 'YOK' }; $ro = if ($disk) { $disk.IsReadOnly } else { '' }
    # 2) kesif
    $kesif = 'yok'
    try { $u = New-Object Net.Sockets.UdpClient (New-Object Net.IPEndPoint ([Net.IPAddress]::Parse($YerelIp), 0)); $u.Client.ReceiveTimeout = 1500; $ara = [Text.Encoding]::UTF8.GetBytes('{"t":"ARA"}'); $ep = New-Object Net.IPEndPoint ([Net.IPAddress]::Any, 0)
        for ($d = 0; $d -lt 3 -and $kesif -eq 'yok'; $d++) { [void]$u.Send($ara, $ara.Length, $HedefIp, 3241); try { [void]$u.Receive([ref]$ep); $kesif = 'var' } catch {} }; $u.Close() } catch { $kesif = 'hata' }
    # 3) okuma (onbelleksiz)
    $f = $dosyalar[($tur - 1) % $dosyalar.Count]; $okunan = 0L; $enUzun = 0; $hata = ''; $sure = 0.0; $ilk = -1
    $konum = [int64]([math]::Floor($rnd.NextDouble() * [math]::Max(1, ($f.Length - ($OkuMB * 1MB)) / 4MB))) * 4MB
    try {
        $fs = New-Object IO.FileStream ($f.FullName, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite, 4MB, ([IO.FileOptions]0x20000000 -bor [IO.FileOptions]::SequentialScan))
        try { [void]$fs.Seek($konum, 'Begin'); $swo = [Diagnostics.Stopwatch]::StartNew()
            while ($okunan -lt ($OkuMB * 1MB)) { $b1 = $swo.ElapsedMilliseconds; $n = $fs.Read($tampon, 0, $tampon.Length); $ms = $swo.ElapsedMilliseconds - $b1; if ($ms -gt $enUzun) { $enUzun = $ms }; if ($ilk -lt 0) { $ilk = $ms }; if ($n -le 0) { break }; $okunan += $n }
            $sure = $swo.Elapsed.TotalSeconds
        } finally { $fs.Close() }
    } catch { $hata = ($_.Exception.Message -replace '[\r\n,]+', ' ') }
    $hiz = if ($sure -gt 0) { $okunan / 1MB / $sure } else { 0 }
    # 4) olaylar
    $ol = @(Get-WinEvent -FilterHashtable @{LogName = 'System'; StartTime = $sonOlay } -ErrorAction SilentlyContinue | Where-Object { ($_.ProviderName -match 'iScsiPrt|^disk$|Ntfs|volmgr|RtlWlanu|rtux64|AX88|Tcpip') -and $_.Level -le 3 })
    $sonOlay = $t0; $olOzet = ($ol | Group-Object ProviderName, Id | ForEach-Object { "$($_.Count)x $($_.Name)" }) -join '; '
    $sorun = (-not $bagli) -or $dd -ne 'Online' -or $kesif -ne 'var' -or $hata -or ($okunan -lt ($OkuMB * 1MB))
    if ($sorun) { $kopma++ }
    Yaz ("TUR islenen/toplam {0}/{1}  {2}  oturum={3} baglanti={4} disk={5} saltokunur={6} kesif={7}  okuma {8:N0} MB / {9:N1} sn = {10:N1} MB/sn, en uzun tek okuma {11} ms, ilk okuma {16} ms, onceki turdan beri bos {17:N0} dk  [{12} @ {13:N1} GB]{14}{15}" -f $tur, $toplam, $(if ($sorun) { 'SORUN' } else { 'tamam' }), $bagli, $bs, $dd, $ro, $kesif, ($okunan / 1MB), $sure, $hiz, $enUzun, $f.Name, ($konum / 1GB), $(if ($hata) { "  OKUMA HATASI: $hata" } else { '' }), $(if ($olOzet) { "  OLAY: $olOzet" } else { '' }), $ilk, $bosDk)
    ('{0},{1},{2},{3},{4},{5},{6},"{7}",{8:F1},{9:F0},{10:F1},{11:F1},{12},"{13}","{14}",{15},{16:F0}' -f (Get-Date -Format s), $tur, $bagli, $bs, $dd, $ro, $kesif, $f.Name, ($konum / 1GB), ($okunan / 1MB), $sure, $hiz, $enUzun, $hata, $olOzet, $ilk, $bosDk) | ForEach-Object { Ekle $csv $_ }; $oncekiBitis = Get-Date
}
Yaz "BITTI tur=$toplam sorunlu tur=$kopma"
