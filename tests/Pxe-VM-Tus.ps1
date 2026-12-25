<#
YONETICI PowerShell. Hyper-V sanal makinesine tus gonderir (Msvm_Keyboard.TypeKey). -Tuslar: sanal tus kodlari
(13 Enter, 9 Tab, 32 Bosluk, 27 Esc, 37-40 oklar); aralarinda -BekleMs beklenir. Sonuc: work\pxe-vm-sonuc.txt'ye eklenir.
#>
param([Parameter(Mandatory)][string]$Ad, [Parameter(Mandatory)][int[]]$Tuslar, [int]$BekleMs = 700, [string]$Kok = (Split-Path $PSScriptRoot -Parent))
$o = Join-Path $Kok 'work\pxe-vm-sonuc.txt'
try {
    $ns = 'root\virtualization\v2'
    $cs = Get-CimInstance -Namespace $ns -ClassName Msvm_ComputerSystem -Filter "ElementName='$Ad'"
    $kb = Get-CimAssociatedInstance -InputObject $cs -ResultClassName Msvm_Keyboard
    foreach ($t in $Tuslar) { $r = Invoke-CimMethod -InputObject $kb -MethodName TypeKey -Arguments @{ keyCode = [uint32]$t }; Start-Sleep -Milliseconds $BekleMs }
    "tus gonderildi: $($Tuslar -join ',') (son ReturnValue=$($r.ReturnValue))" | Out-File $o -Append -Encoding Unicode
}
catch { "HATA tus: $($_.Exception.Message)" | Out-File $o -Append -Encoding Unicode }
