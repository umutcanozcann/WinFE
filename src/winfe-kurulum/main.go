// WinFE Uzak Disk - inceleme bilgisayari kurulumu.
// Tek exe: icine gomulu winfe-usbdisk.exe'yi Program Files'a kurar, kisayol + guvenlik duvari kurali + kaldirma kaydi ekler.
//
//	WinFE-UzakDisk-Kurulum.exe            etkilesimli kurulum
//	WinFE-UzakDisk-Kurulum.exe -sessiz    soru sormadan kurulum
//	Kaldir.exe (ya da -kaldir)            kaldirma
package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed yuk/winfe-usbdisk.exe
var yukExe []byte

//go:embed yuk/OKU.txt
var yukOku []byte

//go:embed yuk/LICENSE
var yukLisans []byte

//go:embed yuk/THIRD-PARTY-NOTICES.md
var yukBildirim []byte

const (
	urunAd   = "WinFE Uzak Disk"
	surum    = "1.0.0"
	kuralAd  = "WinFE Uzak Disk"
	kayitYol = `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\WinFEUzakDisk`
)

var (
	shell32  = syscall.NewLazyDLL("shell32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	gunluk   []string
	sessiz   bool
	gunlukYo = filepath.Join(os.TempDir(), "winfe-kurulum.txt")
)

func yaz(f string, a ...any) {
	gunluk = append(gunluk, time.Now().Format("15:04:05 ")+fmt.Sprintf(f, a...))
	_ = os.WriteFile(gunlukYo, []byte(strings.Join(gunluk, "\r\n")+"\r\n"), 0o644)
}

func kutu(metin string, bayrak uintptr) int {
	if sessiz {
		return 1
	}
	m, _ := syscall.UTF16PtrFromString(metin)
	b, _ := syscall.UTF16PtrFromString(urunAd + " kurulumu")
	r, _, _ := user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(b)), bayrak)
	return int(r)
}

func yonetici() bool {
	r, _, _ := shell32.NewProc("IsUserAnAdmin").Call()
	return r != 0
}

func yukselt(arg string) {
	exe, _ := os.Executable()
	v, _ := syscall.UTF16PtrFromString("runas")
	e, _ := syscall.UTF16PtrFromString(exe)
	a, _ := syscall.UTF16PtrFromString(arg)
	shell32.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(v)), uintptr(unsafe.Pointer(e)), uintptr(unsafe.Pointer(a)), 0, 1)
}

func calistir(ad string, arg ...string) (string, error) {
	c := exec.Command(ad, arg...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	o, err := c.CombinedOutput()
	s := strings.TrimSpace(string(o))
	if err != nil {
		yaz("HATA %s %v: %v %s", ad, arg, err, s)
	}
	return s, err
}

func sessizCalistir(ad string, arg ...string) {
	c := exec.Command(ad, arg...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = c.Run()
}

func ps(betik string) error {
	_, err := calistir("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", betik)
	return err
}

func ozet(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func hedefKlasor() string {
	pf := os.Getenv("ProgramW6432")
	if pf == "" {
		pf = os.Getenv("ProgramFiles")
	}
	return filepath.Join(pf, urunAd)
}

func kisayollar() []string {
	pub := os.Getenv("PUBLIC")
	pd := os.Getenv("ProgramData")
	return []string{
		filepath.Join(pub, "Desktop", urunAd+".lnk"),
		filepath.Join(pd, `Microsoft\Windows\Start Menu\Programs`, urunAd+".lnk"),
	}
}

func kur() error {
	dir := hedefKlasor()
	exe := filepath.Join(dir, "winfe-usbdisk.exe")
	yaz("KURULUM %s surum %s -> %s", urunAd, surum, dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("klasör oluşturulamadı: %w", err)
	}
	if err := os.WriteFile(exe, yukExe, 0o755); err != nil {
		return fmt.Errorf("program yazılamadı (açıksa kapatıp yeniden deneyin): %w", err)
	}
	okunan, err := os.ReadFile(exe)
	if err != nil || !bytes.Equal(okunan, yukExe) {
		return fmt.Errorf("yazılan program doğrulanamadı")
	}
	yaz("program yazildi ve dogrulandi: %d bayt SHA-256 %s", len(yukExe), ozet(yukExe))
	for ad, veri := range map[string][]byte{"OKU.txt": yukOku, "LICENSE": yukLisans, "THIRD-PARTY-NOTICES.md": yukBildirim} {
		if err := os.WriteFile(filepath.Join(dir, ad), veri, 0o644); err != nil {
			return err
		}
	}
	// Kaldirma programi: bu exe'nin kopyasi
	ben, _ := os.Executable()
	kaldir := filepath.Join(dir, "Kaldir.exe")
	if !strings.EqualFold(ben, kaldir) {
		b, err := os.ReadFile(ben)
		if err != nil {
			return err
		}
		if err := os.WriteFile(kaldir, b, 0o755); err != nil {
			return err
		}
	}
	for _, k := range kisayollar() {
		b := fmt.Sprintf(`$s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s');$s.TargetPath='%s';$s.Arguments='-inceleme';$s.WorkingDirectory='%s';$s.Description='WinFE ile acilan uzak bilgisayarin disklerini salt okunur baglar';$s.Save()`, k, exe, dir)
		if err := ps(b); err != nil {
			return fmt.Errorf("kısayol oluşturulamadı: %s", k)
		}
		yaz("kisayol: %s", k)
	}
	// Guvenlik duvari: hedefin kesif yanitlari (UDP) bu programa gelebilsin
	sessizCalistir("netsh", "advfirewall", "firewall", "delete", "rule", "name="+kuralAd)
	if _, err := calistir("netsh", "advfirewall", "firewall", "add", "rule", "name="+kuralAd, "dir=in", "action=allow",
		"program="+exe, "enable=yes", "profile=any"); err != nil {
		yaz("UYARI guvenlik duvari kurali eklenemedi")
	} else {
		yaz("guvenlik duvari kurali eklendi: %s (gelen, yalniz bu program)", kuralAd)
	}
	for _, d := range [][3]string{
		{"DisplayName", "REG_SZ", urunAd},
		{"DisplayVersion", "REG_SZ", surum},
		{"Publisher", "REG_SZ", "HopeTech"},
		{"InstallLocation", "REG_SZ", dir},
		{"DisplayIcon", "REG_SZ", exe},
		{"UninstallString", "REG_SZ", `"` + kaldir + `" -kaldir`},
		{"NoModify", "REG_DWORD", "1"},
		{"NoRepair", "REG_DWORD", "1"},
	} {
		if _, err := calistir("reg", "add", kayitYol, "/v", d[0], "/t", d[1], "/d", d[2], "/f"); err != nil {
			return fmt.Errorf("kaldırma kaydı yazılamadı")
		}
	}
	yaz("kaldirma kaydi yazildi")
	yaz("BITTI kurulum")
	return nil
}

func kaldir() error {
	dir := hedefKlasor()
	yaz("KALDIRMA %s", dir)
	// Yalniz kurulum klasorundeki kopya kapatilir; baska yerden calisan kopyaya dokunulmaz.
	ps(fmt.Sprintf(`Get-Process winfe-usbdisk -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq '%s' } | Stop-Process -Force`, filepath.Join(dir, "winfe-usbdisk.exe")))
	sessizCalistir("netsh", "advfirewall", "firewall", "delete", "rule", "name="+kuralAd)
	for _, k := range kisayollar() {
		if err := os.Remove(k); err == nil {
			yaz("silindi: %s", k)
		}
	}
	sessizCalistir("reg", "delete", kayitYol, "/f")
	// Klasor: Kaldir.exe kendi icinden calisiyor olabilir; gecikmeli sil.
	c := exec.Command("cmd.exe")
	c.Dir = os.TempDir()
	// Go'nun tirnak kacislari cmd'ye uymaz: komut satiri ham verilir.
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000, // CREATE_NO_WINDOW
		CmdLine: `cmd.exe /c "ping -n 4 127.0.0.1 >nul & rmdir /s /q "` + dir + `""`}
	if err := c.Start(); err != nil {
		return err
	}
	yaz("BITTI kaldirma (klasor birkac saniye icinde silinir)")
	return nil
}

func main() {
	ben, _ := os.Executable()
	kaldirKip := strings.EqualFold(filepath.Base(ben), "Kaldir.exe")
	for _, a := range os.Args[1:] {
		switch strings.ToLower(a) {
		case "-sessiz", "/sessiz":
			sessiz = true
		case "-kaldir", "/kaldir":
			kaldirKip = true
		}
	}
	if !yonetici() {
		yukselt(strings.Join(os.Args[1:], " "))
		return
	}
	const mbOKCancel, mbYesNo, mbBilgi, mbHata, mbSoru = 0x1, 0x4, 0x40, 0x10, 0x20
	if kaldirKip {
		if kutu(urunAd+" kaldırılsın mı?\n\nProgram, kısayollar ve güvenlik duvarı kuralı silinir.", mbYesNo|mbSoru) == 7 {
			return
		}
		if err := kaldir(); err != nil {
			kutu("Kaldırma başarısız: "+err.Error(), mbHata)
			os.Exit(1)
		}
		kutu(urunAd+" kaldırıldı.", mbBilgi)
		return
	}
	metin := urunAd + " " + surum + " kurulacak.\n\n" +
		"• Program: " + hedefKlasor() + "\n" +
		"• Masaüstü ve Başlat menüsü kısayolu (bütün kullanıcılar)\n" +
		"• Windows Güvenlik Duvarı: yalnız bu program için gelen bağlantı izni\n" +
		"• Denetim Masası'na kaldırma kaydı\n\n" +
		"Sürücü kurulmaz. Devam edilsin mi?"
	if kutu(metin, mbOKCancel|mbSoru) != 1 {
		return
	}
	if err := kur(); err != nil {
		yaz("HATA %v", err)
		kutu("Kurulum başarısız:\n"+err.Error()+"\n\nKayıt: "+gunlukYo, mbHata)
		os.Exit(1)
	}
	kutu("Kurulum tamamlandı.\n\nMasaüstündeki \""+urunAd+"\" kısayoluyla açın.", mbBilgi)
}
