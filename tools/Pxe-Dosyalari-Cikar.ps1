<#
YONETICI PowerShell. dist\medya\sources\boot.wim icinden PXE acilis dosyalarini (BIOS/CSM icin pxeboot.n12 ve
bootmgr.exe; karsilastirma icin bootmgfw.efi) dist\pxe klasorune cikarir. Imaj BAGLANMAZ ve DEGISMEZ (wimgapi ile
salt okunur acilir). Sonuc: work\pxe-dosyalari-sonuc.txt
#>
param([string]$Kok = (Split-Path $PSScriptRoot -Parent))
$o = Join-Path $Kok 'work\pxe-dosyalari-sonuc.txt'
& {
    $wim = Join-Path $Kok 'dist\medya\sources\boot.wim'
    $hedef = Join-Path $Kok 'dist\pxe'
    $gecici = Join-Path $Kok 'work\pxe-wim-gecici'
    New-Item -ItemType Directory -Force $hedef, $gecici | Out-Null
    "zaman: $(Get-Date -Format s)"
    Add-Type @'
using System; using System.Runtime.InteropServices;
public class WimOku {
 [DllImport("wimgapi.dll", CharSet=CharSet.Unicode, SetLastError=true)] public static extern IntPtr WIMCreateFile(string path, uint access, uint disp, uint flags, uint comp, out uint result);
 [DllImport("wimgapi.dll", CharSet=CharSet.Unicode, SetLastError=true)] public static extern bool WIMSetTemporaryPath(IntPtr h, string path);
 [DllImport("wimgapi.dll", SetLastError=true)] public static extern IntPtr WIMLoadImage(IntPtr h, uint index);
 [DllImport("wimgapi.dll", CharSet=CharSet.Unicode, SetLastError=true)] public static extern bool WIMExtractImagePath(IntPtr hImage, string src, string dst, uint flags);
 [DllImport("wimgapi.dll", SetLastError=true)] public static extern bool WIMCloseHandle(IntPtr h);
 public static string Cikar(string wim, string gecici, string[] yollar, string hedef) {
  uint r; IntPtr h = WIMCreateFile(wim, 0x80000000, 3, 0, 0, out r); if (h == IntPtr.Zero) return "WIMCreateFile hata " + Marshal.GetLastWin32Error();
  WIMSetTemporaryPath(h, gecici); IntPtr im = WIMLoadImage(h, 1); if (im == IntPtr.Zero) { int e = Marshal.GetLastWin32Error(); WIMCloseHandle(h); return "WIMLoadImage hata " + e; }
  string s = ""; foreach (var y in yollar) { string d = System.IO.Path.Combine(hedef, System.IO.Path.GetFileName(y)); bool ok = WIMExtractImagePath(im, y, d, 0); s += y + " -> " + (ok ? "tamam" : "hata " + Marshal.GetLastWin32Error()) + "\r\n"; }
  WIMCloseHandle(im); WIMCloseHandle(h); return s; } }
'@
    [WimOku]::Cikar($wim, $gecici, @('\Windows\Boot\PXE\pxeboot.n12', '\Windows\Boot\PXE\bootmgr.exe', '\Windows\Boot\PXE\pxeboot.com', '\Windows\Boot\PXE\abortpxe.com', '\Windows\Boot\PXE\wdsnbp.com', '\Windows\Boot\EFI\bootmgfw.efi'), $hedef)
    Get-ChildItem $hedef -File | ForEach-Object { "{0,-14} {1,8} bayt  surum {2}  imza {3}  SHA256={4}" -f $_.Name, $_.Length, $_.VersionInfo.FileVersion, (Get-AuthenticodeSignature $_.FullName).Status, (Get-FileHash $_.FullName).Hash }
    Remove-Item $gecici -Recurse -Force -ErrorAction SilentlyContinue
    "imaj SHA256 (degismemeli): $((Get-FileHash $wim).Hash)"
    'BITTI'
} *> $o
