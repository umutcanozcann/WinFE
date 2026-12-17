<#
WinFE hedefinde SSH ile komut calistirir (gomulu SSH sunucusu, TCP 2222, yalniz anahtarla ve eslesmis IP'den).
  .\tools\Hedef-Komut.ps1 192.0.2.10 "ipconfig /all"
Hedefin sunucu anahtari her acilista yeniden uretildigi icin known_hosts denetimi yapilmaz (ayri/kapali ag varsayimi).
Komutlar hedefte SYSTEM yetkisiyle calisir ve hedef gunlugune yazilir. Yalniz OKUYAN komutlar calistirin.
#>
param([Parameter(Mandatory)][string]$Ip, [Parameter(Mandatory)][string]$Komut)
$anahtar = Join-Path (Split-Path $PSScriptRoot -Parent) 'yapilandirma\ssh\winfe_ed25519'
& ssh.exe -p 2222 -i $anahtar -o IdentitiesOnly=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=NUL `
    -o BatchMode=yes -o ConnectTimeout=8 -o LogLevel=ERROR "winfe@$Ip" $Komut
exit $LASTEXITCODE
