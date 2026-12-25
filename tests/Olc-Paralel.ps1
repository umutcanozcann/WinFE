<#
Birden cok WinFE uzak diskini AYNI ANDA ham okur; tek tek ve toplam hizi yazar. YONETICI gerekir. Yalniz OKUR.
  .\tests\Olc-Paralel.ps1 -Diskler 3,5 -SureSn 15
Sonuc: work\paralel-hiz-sonuc.txt
#>
param([Parameter(Mandatory)][int[]]$Diskler, [int]$SureSn = 15, [int]$Blok = 1MB)
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$o = Join-Path $kok 'work\paralel-hiz-sonuc.txt'
& {
    foreach ($n in $Diskler) {
        $d = Get-Disk -Number $n
        if ($d.FriendlyName -notlike 'WinFE*') { throw "Disk $n WinFE uzak diski degil." }
        "disk=$n ad=$($d.FriendlyName) boyut=$($d.Size)"
    }
    $oku = {
        param($n, $sure, $blok)
        $fs = New-Object IO.FileStream("\\.\PhysicalDrive$n", [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite, 1)
        $boyut = (Get-Disk -Number $n).Size
        [void]$fs.Seek([int64]([math]::Floor($boyut / 4 / 1MB)) * 1MB, 'Begin')
        $buf = New-Object byte[] $blok; $top = [int64]0; $sw = [Diagnostics.Stopwatch]::StartNew()
        try { while ($sw.Elapsed.TotalSeconds -lt $sure) { $r = $fs.Read($buf, 0, $blok); if ($r -le 0) { break }; $top += $r } }
        catch { return "disk=$n HATA $($_.Exception.Message) (okunan=$top)" }
        finally { $fs.Close() }
        "disk=$n okunan=$top sure={0:N1} hiz_MBps={1:N2}" -f $sw.Elapsed.TotalSeconds, ($top / 1e6 / $sw.Elapsed.TotalSeconds)
    }
    "--- tek tek (blok=$Blok)"
    $tek = 0.0
    foreach ($n in $Diskler) { $r = & $oku $n $SureSn $Blok; $r; if ($r -match 'hiz_MBps=([\d.,]+)') { $tek = [math]::Max($tek, [double]($Matches[1] -replace ',', '.')) } }
    "--- ayni anda"
    $isler = foreach ($n in $Diskler) { Start-Job -ScriptBlock $oku -ArgumentList $n, $SureSn, $Blok }
    $top = 0.0
    $isler | Wait-Job | Receive-Job | ForEach-Object { $_; if ($_ -match 'hiz_MBps=([\d.,]+)') { $top += [double]($Matches[1] -replace ',', '.') } }
    $isler | Remove-Job
    "TOPLAM ayni anda = {0:N2} MB/sn ; tek basina en iyi = {1:N2} MB/sn" -f $top, $tek
} *> $o
