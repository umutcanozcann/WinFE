<#
Baglanan uzak diskte sektor duzeyinde okuma ve hiz olcumu. YONETICI gerekir. Yalniz OKUR.
  .\tests\Olc-Sektor-Hiz.ps1 -DiskNo 3
Sonuc: work\sektor-hiz-sonuc.txt
#>
param([Parameter(Mandatory)][int]$DiskNo, [int]$SureSn = 20)
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$o = Join-Path $kok 'work\sektor-hiz-sonuc.txt'
& {
    $d = Get-Disk -Number $DiskNo
    "disk=$DiskNo ad=$($d.FriendlyName) boyut=$($d.Size) saltokunur=$($d.IsReadOnly) zaman=$(Get-Date -Format s)"
    if ($d.FriendlyName -notlike 'WinFE*') { throw 'Bu disk WinFE uzak diski degil.' }
    $fs = New-Object IO.FileStream("\\.\PhysicalDrive$DiskNo", [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite, 1)   # tamponsuz: istenen kadar okunur
    try {
        # 1) LBA 0 ve LBA 1
        $b = New-Object byte[] 1024
        [void]$fs.Read($b, 0, 1024)
        "LBA0 imza: {0:X2}{1:X2} (55AA beklenir)  LBA0 SHA256: {2}" -f $b[510], $b[511], (-join ([Security.Cryptography.SHA256]::Create().ComputeHash($b, 0, 512) | ForEach-Object { $_.ToString('x2') }))
        "LBA1 ilk 8 bayt: '{0}' (GPT'de 'EFI PART')" -f [Text.Encoding]::ASCII.GetString($b, 512, 8)
        # 2) son sektor
        $son = [int64]$d.Size - 512
        [void]$fs.Seek($son, 'Begin'); $n = $fs.Read($b, 0, 512)
        "son sektor (LBA $($son/512)): okunan=$n bayt"
        # 3) sirali okuma: 1 MiB bloklarla, 100 GiB konumundan, sure sinirli
        foreach ($blok in 64KB, 256KB, 1MB, 2MB) {
            $buf = New-Object byte[] $blok
            [void]$fs.Seek(100GB, 'Begin')
            $sw = [Diagnostics.Stopwatch]::StartNew(); $top = [int64]0
            while ($sw.Elapsed.TotalSeconds -lt $SureSn) { $n = $fs.Read($buf, 0, $blok); if ($n -le 0) { break }; $top += $n }
            "sirali okuma blok={0,7}: {1} bayt / {2:N1} sn = {3:N2} MB/sn" -f $blok, $top, $sw.Elapsed.TotalSeconds, ($top / 1e6 / $sw.Elapsed.TotalSeconds)
        }
        # 4) rastgele 4 KiB okuma
        $buf = New-Object byte[] 4096; $rnd = New-Object Random 7; $sureler = @()
        1..100 | ForEach-Object {
            $lba = [int64]($rnd.NextDouble() * ($d.Size / 4096 - 1)) * 4096
            $sw = [Diagnostics.Stopwatch]::StartNew(); [void]$fs.Seek($lba, 'Begin'); [void]$fs.Read($buf, 0, 4096); $sureler += $sw.Elapsed.TotalMilliseconds
        }
        $s = $sureler | Sort-Object
        "rastgele 4 KiB x100: ortanca={0:N1} ms  ortalama={1:N1} ms  en kotu={2:N1} ms" -f $s[50], ($sureler | Measure-Object -Average).Average, $s[-1]
    }
    finally { $fs.Close() }
} *> $o
