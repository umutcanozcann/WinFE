<#
YONETICI PowerShell. PXE icin hizlandirilmis acilis yapilandirmasi uretir. dist\medya icindeki BCD'ler DEGISMEZ;
kopyalari dist\pxe\BCD.efi ve dist\pxe\BCD.bios olarak yazilir ve yalniz bu kopyalarda {ramdiskoptions} altina
  ramdisktftpblocksize  = -Blok    (varsayilan 1456: 1500 baytlik ag cercevesine sigar, parcalanma olmaz)
  ramdisktftpwindowsize = -Pencere (varsayilan 16: onay beklemeden gonderilen blok sayisi)
eklenir. PXE sunucusu \Boot\BCD isteginde bu kopyalari (varsa) verir. Sonuc: work\pxe-bcd-sonuc.txt
#>
param([int]$Blok = 1456, [int]$Pencere = 16, [string]$Kok = (Split-Path $PSScriptRoot -Parent))
$o = Join-Path $Kok 'work\pxe-bcd-sonuc.txt'
& {
    "zaman: $(Get-Date -Format s)  blok=$Blok pencere=$Pencere"
    $hedef = Join-Path $Kok 'dist\pxe'; New-Item -ItemType Directory -Force $hedef | Out-Null
    foreach ($c in @(@('EFI\Microsoft\Boot\BCD', 'BCD.efi'), @('Boot\BCD', 'BCD.bios'))) {
        $kaynak = Join-Path $Kok ("dist\medya\" + $c[0]); $kopya = Join-Path $hedef $c[1]
        Copy-Item $kaynak $kopya -Force
        # ramdisk secenekleri nesnesi: BCD'deki 'Device options' kimligi (bu medyada {ramdiskoptions} takma adi tanimli degil)
        $ramdisk = ((& bcdedit.exe /store $kopya /enum all 2>&1 | Out-String) -split 'Device options')[1] -replace '(?s).*?identifier\s+(\{[0-9a-f-]+\}).*', '$1'
        "ramdisk secenekleri: $ramdisk"
        "--- $($c[1])  (kaynak $($c[0]) SHA256=$((Get-FileHash $kaynak).Hash))"
        & bcdedit.exe /store $kopya /set $ramdisk ramdisktftpblocksize $Blok 2>&1
        & bcdedit.exe /store $kopya /set $ramdisk ramdisktftpwindowsize $Pencere 2>&1
        & bcdedit.exe /store $kopya /enum all 2>&1 | Select-String 'identifier|device|path|ramdisk|winpe|description|osdevice'
        Get-ChildItem $hedef -Force | Where-Object { $_.Name -like ($c[1] + '.LOG*') } | Remove-Item -Force -ErrorAction SilentlyContinue   # bcdedit'in .LOG artiklari
        "kopya SHA256=$((Get-FileHash $kopya).Hash)  kaynak degisti mi: SHA256=$((Get-FileHash $kaynak).Hash)"
    }
    'BITTI'
} *> $o
