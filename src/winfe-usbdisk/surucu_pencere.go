package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// "Suruculer" penceresi (hedefte calisir): surucusuz aygitlari listeler ve uc kaynaktan surucu kurar:
//   1) gomulu paket (acilista zaten yuklenir; burada yeniden denenebilir)
//   2) hedefin kendi Windows surucu deposu (birim bagli ve sifresizse; salt okunur okunur)
//   3) Microsoft Update Catalog (hedef internete cikar; indirilen paket katalog ozetiyle dogrulanir)
// Indirilenler yalniz RAM diskteki alana yazilir; incelenen disklere yazilmaz.

func surucuAlani() string {
	if isWinPE() {
		return `X:\winfe-surucu`
	}
	return filepath.Join(os.TempDir(), "winfe-surucu")
}

var reGenelKimlik = regexp.MustCompile(`^(PCI\\VEN_[0-9A-F]{4}&DEV_[0-9A-F]{4}|USB\\VID_[0-9A-F]{4}&PID_[0-9A-F]{4}(&MI_[0-9A-F]{2})?|ACPI\\[A-Z0-9]+)$`)

// aramaKimligi katalogda aranacak kimligi secer: alt sistem/surum eki olmayan genel bicim.
func aramaKimligi(kimlikler []string) string {
	for _, k := range kimlikler {
		if reGenelKimlik.MatchString(k) {
			return k
		}
	}
	for _, k := range kimlikler {
		if strings.Contains(k, `\`) && !strings.Contains(k, "CC_") && !strings.Contains(k, "CLASS_") {
			return k
		}
	}
	return ""
}

func bosAlan(yol string) int64 {
	var bos uint64
	p, _ := syscall.UTF16PtrFromString(yol)
	r, _, _ := kernel32.NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&bos)), 0, 0)
	if r == 0 {
		return -1
	}
	return int64(bos)
}

// yerelSurucuKur: bagli birimlerdeki Windows surucu depolarinda surucusuz aygitlara uyan INF'leri arar,
// bulundugu yerden drvload ile yukler. Donen: yuklenen aygit sayisi.
func yerelSurucuKur(logf func(string)) int {
	eksik := eksikAygitlar()
	depo, yuklendi := 0, map[string]bool{}
	for h := 'C'; h <= 'Z'; h++ {
		if h == 'X' {
			continue
		}
		kok := fmt.Sprintf(`%c:\Windows\System32\DriverStore\FileRepository`, h)
		klasorler, err := os.ReadDir(kok)
		if err != nil {
			continue
		}
		depo++
		logf(fmt.Sprintf("sürücü deposu: %s (%d paket)", kok, len(klasorler)))
		for _, k := range klasorler {
			infs, _ := filepath.Glob(filepath.Join(kok, k.Name(), "*.inf"))
			for _, inf := range infs {
				m := strings.ToUpper(infMetni(inf))
				if !strings.Contains(m, "NTAMD64") {
					continue
				}
				for _, a := range eksik {
					if yuklendi[a.Ornek] {
						continue
					}
					for _, id := range a.Kimlik {
						if strings.Contains(id, `\`) && !strings.Contains(id, "CC_") && infKimlikVar(m, id) {
							out, e := run("drvload.exe", inf)
							logf(fmt.Sprintf("%s (%s) → %s: %s (hata=%v)", a.Ad, id, filepath.Base(inf), lastLine(out), e))
							yuklendi[a.Ornek] = true
							break
						}
					}
				}
			}
		}
	}
	if depo == 0 {
		logf("okunabilir Windows sürücü deposu bulunamadı (birim bağlı değil ya da BitLocker kilitli)")
	}
	return len(yuklendi)
}

// katalogdanKur: tek aygit icin katalogdan indirir ve yukler.
func katalogdanKur(a eksikAygit, logf func(string)) error {
	id := aramaKimligi(a.Kimlik)
	if id == "" {
		return fmt.Errorf("aranabilir aygıt kimliği yok")
	}
	alan := surucuAlani()
	if err := os.MkdirAll(alan, 0o755); err != nil {
		return err
	}
	if b := bosAlan(alan); b >= 0 && b < 64<<20 {
		return fmt.Errorf("RAM diskte yer az (%d MB)", b>>20)
	}
	logf(fmt.Sprintf("%s: katalogda aranıyor (%s)", a.Ad, id))
	_, infs, err := katalogIndir(id, alan, logf)
	if err != nil {
		return err
	}
	for _, inf := range infs {
		out, e := run("drvload.exe", inf)
		logf(fmt.Sprintf("drvload %s: %s (hata=%v)", filepath.Base(inf), lastLine(out), e))
		if e != nil {
			err = fmt.Errorf("drvload başarısız: %s", lastLine(out))
		}
	}
	return err
}

// katalogKurHepsi: komut satiri kipi (-katalog-kur); surucusuz aygitlarin hepsini dener.
func katalogKurHepsi() {
	logf := func(s string) { fmt.Println(s) }
	eksik := eksikAygitlar()
	fmt.Printf("surucusuz aygit: %d\n", len(eksik))
	for _, a := range eksik {
		if err := katalogdanKur(a, logf); err != nil {
			fmt.Printf("ATLANDI %s: %v\n", a.Ad, err)
		}
	}
	fmt.Printf("kalan surucusuz aygit: %d\n", len(eksikAygitlar()))
}

func runSuruculerGUI() {
	const idListe, idYenile, idGomulu, idYerel, idSecili, idHepsi = 301, 302, 303, 304, 305, 306
	var (
		win          *window
		hListe, hLog uintptr
		aygitlar     []eksikAygit
		mesgul       atomic.Bool
	)
	logf := func(s string) { win.post(func() { appendLog(hLog, zaman()+"  "+s) }) }
	yenile := func() {
		a := eksikAygitlar()
		dizin := dizinOku()
		var items []string
		for _, x := range a {
			not := "katalogda aranabilir"
			for _, id := range x.Kimlik {
				if _, ok := dizin[id]; ok {
					not = "gömülü pakette var"
					break
				}
			}
			if aramaKimligi(x.Kimlik) == "" {
				not = "kimlik yok"
			}
			ad := x.Ad
			if ad == "" || ad == "Unknown" {
				ad = "(adsız aygıt)"
			}
			items = append(items, fmt.Sprintf("%-42s  %-34s  %s", ad, aramaKimligi(x.Kimlik), not))
		}
		win.post(func() {
			aygitlar = a
			win.lastText[hListe] = ""
			win.setList(hListe, items)
			appendLog(hLog, fmt.Sprintf("%s  sürücüsüz aygıt: %d", zaman(), len(a)))
		})
	}
	is := func(f func()) {
		if !mesgul.CompareAndSwap(false, true) {
			return
		}
		go func() { defer mesgul.Store(false); f(); yenile() }()
	}
	win = createWindow("WinFE — Sürücüler", 900, 600, func(id, code int) {
		if code != bnClicked {
			return
		}
		switch id {
		case idYenile:
			is(func() {})
		case idGomulu:
			is(func() { logf(fmt.Sprintf("gömülü paketten yüklenen: %d", gomuluSuruculeriYukle(logf))) })
		case idYerel:
			is(func() { logf(fmt.Sprintf("hedefin Windows'undan yüklenen aygıt: %d", yerelSurucuKur(logf))) })
		case idSecili:
			i := lbSel(hListe)
			if i < 0 || i >= len(aygitlar) {
				appendLog(hLog, zaman()+"  önce listeden bir aygıt seçin")
				return
			}
			a := aygitlar[i]
			is(func() {
				if err := katalogdanKur(a, logf); err != nil {
					logf("ATLANDI " + a.Ad + ": " + err.Error())
				}
			})
		case idHepsi:
			liste := append([]eksikAygit(nil), aygitlar...)
			is(func() {
				for _, a := range liste {
					if err := katalogdanKur(a, logf); err != nil {
						logf("ATLANDI " + a.Ad + ": " + err.Error())
					}
				}
				logf("bitti")
			})
		}
	})
	win.label("Sürücüsü olmayan aygıtlar  (↑↓ seç; indirilenler yalnız RAM diske yazılır)", 16, 12, 700, 20)
	hListe = win.listbox(16, 36, 854, 250, idListe)
	win.button("&Yenile", 16, 296, 90, 30, idYenile)
	win.button("&Gömülü paketten kur", 114, 296, 170, 30, idGomulu)
	win.button("Hedefin &Windows'undan kur", 292, 296, 200, 30, idYerel)
	win.button("&Seçileni katalogdan kur", 500, 296, 180, 30, idSecili)
	win.button("&Hepsini katalogdan kur", 688, 296, 182, 30, idHepsi)
	win.label("Günlük:", 16, 336, 200, 20)
	hLog = win.logbox(16, 358, 854, 196)
	win.first = hListe
	pSendMessage.Call(hListe, wmSetFont, newFontAd(-14, 400, "Consolas"), 1)
	go yenile()
	win.run()
}

// otoSurucuKapali: -oto-surucu=false verilirse ag gelince surucu indirme kendiliginden baslamaz.
var otoSurucuKapali bool

// otomatikSurucuKur: internet varsa surucusuz aygitlarin hepsi icin katalogdan indirip kurmayi dener.
// Donen false: kataloga ulasilamadi (sonra yeniden denenir). Tum adimlar gunluge yazilir.
func otomatikSurucuKur(logf func(string)) bool {
	resp, err := katalogIstemci().Get(katalogKok + "Search.aspx?q=winfe")
	if err != nil {
		logf("otomatik sürücü kurulumu: Microsoft Update Catalog'a ulaşılamadı (" + err.Error() + "); 30 sn sonra yeniden denenecek")
		return false
	}
	resp.Body.Close()
	eksik := eksikAygitlar()
	if len(eksik) == 0 {
		logf("otomatik sürücü kurulumu: sürücüsüz aygıt yok")
		return true
	}
	logf(fmt.Sprintf("otomatik sürücü kurulumu başladı: %d sürücüsüz aygıt (kapatmak için -oto-surucu=false)", len(eksik)))
	kuruldu := 0
	for i, a := range eksik {
		ad := a.Ad
		if ad == "" || ad == "Unknown" {
			ad = aramaKimligi(a.Kimlik)
		}
		if err := katalogdanKur(a, logf); err != nil {
			logf(fmt.Sprintf("  %d/%d atlandı: %s — %v", i+1, len(eksik), ad, err))
		} else {
			kuruldu++
			logf(fmt.Sprintf("  %d/%d kuruldu: %s", i+1, len(eksik), ad))
		}
	}
	logf(fmt.Sprintf("otomatik sürücü kurulumu bitti: %d kuruldu, sürücüsüz aygıt %d → %d", kuruldu, len(eksik), len(eksikAygitlar())))
	return true
}
