<#
YONETICI PowerShell. PXE acilis denemesi icin Hyper-V ortami.
  -Islem kur    : ic (disariya kapali) sanal anahtar "WinFE-PXE" + ana makine adresi 192.168.124.1/24;
                  "WinFE-PXE-UEFI" (2. nesil, Secure Boot ACIK, Microsoft Windows sablonu) ve "WinFE-PXE-BIOS" (1. nesil,
                  eski tip ag karti) sanal makineleri; her birinde 4 GB bellek ve 2 GB bos sanal disk; ilk acilis aygiti ag.
  -Islem baslat -Ad <vm>  : makineyi baslatir.
  -Islem durum  -Ad <vm>  : durum + ekran goruntusunu work\pxe-vm-<ad>.png olarak kaydeder.
  -Islem durdur -Ad <vm>  : makineyi kapatir (guc kesme).
  -Islem kaldir : makineleri, disklerini ve anahtari siler.
Sonuc: work\pxe-vm-sonuc.txt
#>
param([Parameter(Mandatory)][ValidateSet('kur', 'baslat', 'durum', 'durdur', 'kaldir')][string]$Islem, [string]$Ad = 'WinFE-PXE-UEFI',
    [string]$Kok = (Split-Path $PSScriptRoot -Parent))
$o = Join-Path $Kok 'work\pxe-vm-sonuc.txt'
$anahtar = 'WinFE-PXE'; $vmler = 'WinFE-PXE-UEFI', 'WinFE-PXE-BIOS'; $diskKlasor = Join-Path $Kok 'work\pxe-vm'
& {
    $ErrorActionPreference = 'Stop'
    "zaman: $(Get-Date -Format s)  islem: $Islem $Ad"
    try {
        switch ($Islem) {
            'kur' {
                if (-not (Get-VMSwitch -Name $anahtar -ErrorAction SilentlyContinue)) { New-VMSwitch -Name $anahtar -SwitchType Internal | Out-Null; 'anahtar olusturuldu' }
                $if = "vEthernet ($anahtar)"
                if (-not (Get-NetIPAddress -InterfaceAlias $if -IPAddress 192.168.124.1 -ErrorAction SilentlyContinue)) {
                    Get-NetIPAddress -InterfaceAlias $if -AddressFamily IPv4 -ErrorAction SilentlyContinue | Remove-NetIPAddress -Confirm:$false -ErrorAction SilentlyContinue
                    New-NetIPAddress -InterfaceAlias $if -IPAddress 192.168.124.1 -PrefixLength 24 | Out-Null; 'ana makine adresi 192.168.124.1/24'
                }
                New-Item -ItemType Directory -Force $diskKlasor | Out-Null
                foreach ($v in $vmler) {
                    if (Get-VM -Name $v -ErrorAction SilentlyContinue) { "$v zaten var"; continue }
                    $vhd = Join-Path $diskKlasor "$v.vhdx"
                    if (-not (Test-Path $vhd)) { New-VHD -Path $vhd -SizeBytes 2GB -Dynamic | Out-Null }
                    if ($v -like '*UEFI') {
                        New-VM -Name $v -Generation 2 -MemoryStartupBytes 4GB -SwitchName $anahtar -VHDPath $vhd | Out-Null
                        Set-VMFirmware -VMName $v -EnableSecureBoot On -SecureBootTemplate MicrosoftWindows -FirstBootDevice (Get-VMNetworkAdapter -VMName $v)
                    }
                    else {
                        New-VM -Name $v -Generation 1 -MemoryStartupBytes 4GB -VHDPath $vhd | Out-Null
                        Get-VMNetworkAdapter -VMName $v | Remove-VMNetworkAdapter
                        Add-VMNetworkAdapter -VMName $v -IsLegacy $true -SwitchName $anahtar
                        Set-VMBios -VMName $v -StartupOrder @('LegacyNetworkAdapter', 'IDE', 'CD', 'Floppy')
                    }
                    Set-VMMemory -VMName $v -DynamicMemoryEnabled $false
                    Set-VMProcessor -VMName $v -Count 2
                    Set-VM -Name $v -CheckpointType Disabled -AutomaticStartAction Nothing -AutomaticStopAction TurnOff
                    "$v olusturuldu"
                }
                Get-VM -Name $vmler | ForEach-Object { "{0}: nesil {1}, bellek {2} MB, MAC {3}" -f $_.Name, $_.Generation, ($_.MemoryStartup / 1MB), ((Get-VMNetworkAdapter -VMName $_.Name).MacAddress) }
                "Secure Boot (UEFI): $((Get-VMFirmware -VMName 'WinFE-PXE-UEFI').SecureBoot) sablon=$((Get-VMFirmware -VMName 'WinFE-PXE-UEFI').SecureBootTemplate)"
            }
            'baslat' { Start-VM -Name $Ad; "$Ad baslatildi" }
            'durdur' { Stop-VM -Name $Ad -TurnOff -Force; "$Ad kapatildi" }
            'durum' {
                $vm = Get-VM -Name $Ad; "{0}: {1}, calisma suresi {2}" -f $vm.Name, $vm.State, $vm.Uptime
                Get-VMNetworkAdapter -VMName $Ad | ForEach-Object { "ag: MAC {0} IP [{1}] durum {2}" -f $_.MacAddress, ($_.IPAddresses -join ','), ($_.Status -join ',') }
                # ekran goruntusu (Msvm_VirtualSystemManagementService.GetVirtualSystemThumbnailImage)
                $ns = 'root\virtualization\v2'
                $cs = Get-CimInstance -Namespace $ns -ClassName Msvm_ComputerSystem -Filter "ElementName='$Ad'"
                $vs = Get-CimAssociatedInstance -InputObject $cs -ResultClassName Msvm_VirtualSystemSettingData | Where-Object VirtualSystemType -eq 'Microsoft:Hyper-V:System:Realized'
                $svc = Get-CimInstance -Namespace $ns -ClassName Msvm_VirtualSystemManagementService
                $r = Invoke-CimMethod -InputObject $svc -MethodName GetVirtualSystemThumbnailImage -Arguments @{ TargetSystem = $vs; WidthPixels = [uint16]1024; HeightPixels = [uint16]768 }
                if ($r.ReturnValue -eq 0 -and $r.ImageData) {
                    Add-Type -AssemblyName System.Drawing
                    $bmp = New-Object Drawing.Bitmap 1024, 768, ([Drawing.Imaging.PixelFormat]::Format16bppRgb565)
                    $d = $bmp.LockBits((New-Object Drawing.Rectangle 0, 0, 1024, 768), 'WriteOnly', $bmp.PixelFormat)
                    [Runtime.InteropServices.Marshal]::Copy([byte[]]$r.ImageData, 0, $d.Scan0, [math]::Min($r.ImageData.Length, $d.Stride * 768)); $bmp.UnlockBits($d)
                    $png = Join-Path $Kok "work\pxe-vm-$Ad.png"; $bmp.Save($png); $bmp.Dispose(); "ekran: $png"
                }
                else { "ekran goruntusu alinamadi (ReturnValue=$($r.ReturnValue))" }
            }
            'kaldir' {
                foreach ($v in $vmler) { if (Get-VM -Name $v -ErrorAction SilentlyContinue) { Stop-VM -Name $v -TurnOff -Force -ErrorAction SilentlyContinue; Remove-VM -Name $v -Force; "$v silindi" } }
                Remove-Item $diskKlasor -Recurse -Force -ErrorAction SilentlyContinue
                if (Get-VMSwitch -Name $anahtar -ErrorAction SilentlyContinue) { Remove-VMSwitch -Name $anahtar -Force; 'anahtar silindi' }
            }
        }
        'TAMAM'
    }
    catch { "HATA $($_.Exception.Message)" }
} *> $o
