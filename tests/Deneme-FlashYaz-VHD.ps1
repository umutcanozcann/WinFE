<#
Flash-Yaz.ps1'i gercek diske dokunmadan dener: iki sanal disk (4 GB ve 40 GB, genisleyebilir VHD) olusturur,
paketi her birine yazdirir, sonucu kaydeder, sanal diskleri ayirip siler. YONETICI gerekir.
#>
$ErrorActionPreference = 'Stop'
$kok = Split-Path $PSScriptRoot -Parent
$kayit = "$kok\work\deneme-flashyaz-vhd.txt"
$yaz = "$kok\dist\paket\WinFE-Flash\Flash-Yaz.ps1"
$out = New-Object System.Collections.Generic.List[string]
function Yaz2([string]$s) { $out.Add($s); [IO.File]::WriteAllLines($kayit, $out) }
Yaz2 "BASLADI $(Get-Date -Format s)"
foreach ($mb in 4096, 40960) {
    $vhd = "$kok\work\deneme-flash-$mb.vhd"
    try {
        if (Test-Path $vhd) { Remove-Item $vhd -Force }
        "create vdisk file=`"$vhd`" maximum=$mb type=expandable`nattach vdisk" | diskpart.exe | Out-Null
        Start-Sleep 3
        $d = Get-Disk | Where-Object { $_.Location -eq $vhd }
        if (-not $d) { throw "Sanal disk bulunamadi: $vhd" }
        Yaz2 "SANAL DISK $mb MB: disk=$($d.Number) tur=$($d.BusType) boyut=$($d.Size) seri='$($d.SerialNumber)'"
        $t0 = Get-Date
        $arg = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $yaz, '-DiskNo', $d.Number, '-Onay', '-TestSanalDisk')
        if ("$($d.SerialNumber)".Trim()) { $arg += '-Seri', "$($d.SerialNumber)".Trim() }
        $ErrorActionPreference = 'Continue'
        $cikti = & powershell.exe @arg 2>&1
        $ErrorActionPreference = 'Stop'
        $kod = $LASTEXITCODE
        foreach ($s in $cikti) { $t = "$s".Trim(); if ($t -match '^(PAKET|HEDEF|BIRIM|DOGRULAMA:|BITTI|HATA|EKSIK|OZET UYUSMUYOR)' -or $t -match 'DiskPart (has|successfully)|Successfully|error') { Yaz2 "   $t" } }
        Yaz2 "   cikis kodu=$kod sure=$([int]((Get-Date) - $t0).TotalSeconds) sn"
        $p = Get-Partition -DiskNumber $d.Number | Select-Object -First 1
        $v = Get-Volume -DriveLetter $p.DriveLetter
        Yaz2 "   SONUC bolum=$($p.Size) bayt etkin=$($p.IsActive) tur=$($p.MbrType) fs=$($v.FileSystem) etiket=$($v.FileSystemLabel) dolu=$($v.Size - $v.SizeRemaining) bolumleme=$((Get-Disk -Number $d.Number).PartitionStyle)"
        $b = [IO.File]::ReadAllBytes("$($p.DriveLetter):\sources\boot.wim").Length
        Yaz2 "   boot.wim=$b bayt bootmgr=$(Test-Path "$($p.DriveLetter):\bootmgr") efi=$(Test-Path "$($p.DriveLetter):\EFI\Boot\bootx64.efi")"
    }
    catch { Yaz2 "   HATA $($_.Exception.Message)" }
    finally {
        "select vdisk file=`"$vhd`"`ndetach vdisk" | diskpart.exe | Out-Null
        Start-Sleep 2
        if (Test-Path $vhd) { Remove-Item $vhd -Force -ErrorAction SilentlyContinue }
        Yaz2 "   sanal disk ayrildi, dosya silindi=$(-not (Test-Path $vhd))"
    }
}
Yaz2 "BITTI $(Get-Date -Format s)"
