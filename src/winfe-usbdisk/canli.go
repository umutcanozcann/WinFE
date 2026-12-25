package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// CANLI HEDEF: hedef bilgisayar WinFE ile acilamiyor ama kendi Windows'u aciliyorsa program flash'tan
// (WinFE-Hedef.exe adiyla ya da -hedef ile) acik Windows icinde calistirilir.
// WinFE'den farklar:
//   - Sistem canlidir: bu program diske yazmaz ama isletim sistemi yazmayi surdurur (SanPolicy/NoAutoMount korumasi yok).
//   - Surucu yukleme/indirme ve Wi-Fi baglama KAPALIDIR (hedefin isletim sistemini degistirirlerdi).
//   - Windows guvenlik duvarina, bu exe icin gecici bir gelen kurali eklenir ve cikista silinir.
//   - Gunlukler exe'nin yanina (flash) yazilir; hedef diske yazilmaz.

const duvarKuralAdi = "WinFE Uzak Disk (gecici)"

func canliKip() bool { return !isWinPE() }

func yoneticiMi() bool {
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("IsUserAnAdmin").Call()
	return r != 0
}

func mesajKutusu(baslik, metin string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(u16(metin))), uintptr(unsafe.Pointer(u16(baslik))), 0x30)
}

// hedefAdiyla: exe "WinFE-Hedef*.exe" adiyla kopyalanmissa parametresiz calistirma HEDEF penceresini acar.
func hedefAdiyla() bool {
	return strings.HasPrefix(strings.ToLower(filepath.Base(os.Args[0])), "winfe-hedef")
}

var gunlukOnEk string

// gunlukYolu: WinPE'de X:\<ad>; acik Windows'ta exe'nin yaninda winfe-canli-<bilgisayar>-<zaman>-<ad>.
func gunlukYolu(ad string) string {
	if isWinPE() {
		return `X:\winfe-` + ad
	}
	if gunlukOnEk == "" {
		exe, _ := os.Executable()
		pc, _ := os.Hostname()
		gunlukOnEk = filepath.Join(filepath.Dir(exe), fmt.Sprintf("winfe-canli-%s-%s-", pc, time.Now().Format("20060102-150405")))
	}
	return gunlukOnEk + ad
}

// duvarKuraliEkle: once eski kalintiyi siler, sonra bu exe icin gelen yonde izin kurali ekler.
func duvarKuraliEkle(logf func(string)) {
	run("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+duvarKuralAdi)
	exe, _ := os.Executable()
	out, err := run("netsh.exe", "advfirewall", "firewall", "add", "rule", "name="+duvarKuralAdi,
		"dir=in", "action=allow", "program="+exe, "enable=yes", "profile=any")
	logf(fmt.Sprintf("HEDEF SİSTEMDE DEĞİŞİKLİK: Windows güvenlik duvarına geçici gelen kuralı eklendi (%q, program=%s): %s (hata=%v). Pencere kapatılınca silinir.",
		duvarKuralAdi, exe, lastLine(out), err))
}

func duvarKuraliSil() (string, error) {
	out, err := run("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+duvarKuralAdi)
	return lastLine(out), err
}

// uykuEngelle: uzun okumada bilgisayar uykuya gecmesin (kalici ayar degistirmez; surec bitince kalkar).
func uykuEngelle() {
	go func() {
		runtime.LockOSThread()
		kernel32.NewProc("SetThreadExecutionState").Call(0x80000000 | 0x00000001) // ES_CONTINUOUS | ES_SYSTEM_REQUIRED
		select {}
	}()
}

// bitlockerDurumu: yalniz okuyan WMI sorgusu. Sifreli birimde \\.\PhysicalDriveN sifreli veriyi verir.
// Donen: sifreli (donusum durumu 0 olmayan) ve harfi olan birimlerin harfleri.
func bitlockerDurumu(logf func(string)) (sifreliHarfler []string) {
	out, err := run("powershell.exe", "-NoProfile", "-Command",
		`Get-CimInstance -Namespace root/CIMV2/Security/MicrosoftVolumeEncryption -ClassName Win32_EncryptableVolume | ForEach-Object { '{0}|{1}|{2}' -f $_.DriveLetter,$_.ProtectionStatus,$_.ConversionStatus }`)
	if err != nil {
		logf("BitLocker durumu okunamadı: " + lastLine(out))
		return nil
	}
	sifreli := false
	for _, l := range strings.Split(out, "\n") {
		p := strings.Split(strings.TrimSpace(l), "|")
		if len(p) != 3 {
			continue
		}
		harf := p[0]
		if harf == "" {
			harf = "(harfsiz)"
		}
		durum := map[string]string{"0": "şifreleme yok", "1": "tamamen şifreli", "2": "şifreleniyor", "3": "çözülüyor", "4": "şifreleme duraklatıldı", "5": "çözme duraklatıldı"}[p[2]]
		if durum == "" {
			durum = "dönüşüm durumu=" + p[2]
		}
		koruma := map[string]string{"0": "koruma kapalı", "1": "koruma açık", "2": "bilinmiyor/kilitli"}[p[1]]
		logf(fmt.Sprintf("BitLocker %s  %s, %s", harf, durum, koruma))
		if p[2] != "0" {
			sifreli = true
			if p[0] != "" {
				sifreliHarfler = append(sifreliHarfler, p[0])
			}
		}
	}
	if sifreli {
		logf("UYARI: şifreli birim var. Fiziksel disk üzerinden okunan veri ŞİFRELİDİR; kilidi açık birimler ayrıca ÇÖZÜLMÜŞ olarak sunulur (\"Cozulmus birim X\").")
	}
	return
}

// ekDiskler: fiziksel disklere ek olarak sunulacak kaynaklar (canli hedefte cozulmus BitLocker birimleri).
var ekDiskler []*Disk

// cozulmusBirimleriEkle: sifreli ve kilidi acik her birimi yapay disk olarak ekDiskler'e ekler.
func cozulmusBirimleriEkle(logf func(string)) {
	for _, h := range bitlockerDurumu(logf) {
		d, err := openBirim(h)
		if err != nil {
			logf("çözülmüş birim sunulamıyor: " + err.Error())
			continue
		}
		ekDiskler = append(ekDiskler, d)
		logf(fmt.Sprintf("çözülmüş birim sunulacak: %s  %s (salt okunur; başına yapay MBR eklenir, birim 1 MiB'de başlar)", d.Name, boyutYaz(d.Size)))
	}
}
