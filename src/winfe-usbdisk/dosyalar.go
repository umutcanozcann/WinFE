package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Basit dosya gezgini (WinFE menusundeki "File Explorer" bunu acar): gezinme, dosya bilgisi, program calistirma
// (.exe/.com/.cmd/.bat; FTK Imager boyle acilir), Not Defteri'nde acma, SHA-256.
// Kopyalama/silme/yeniden adlandirma yoktur.
// Explorer++ 1.3.5 ve 1.4.0 bu WinRE tabaninda hata vermeden hemen kapandigi icin yazildi.

type dosyaGirdi struct {
	Ad     string
	Klasor bool
	Boyut  int64
	Tarih  string
}

func surucuHarfleri() []string {
	r, _, _ := kernel32.NewProc("GetLogicalDrives").Call()
	var s []string
	for i := 0; i < 26; i++ {
		if r&(1<<uint(i)) != 0 {
			s = append(s, string(rune('A'+i))+`:\`)
		}
	}
	return s
}

func birimEtiketi(kok string) string {
	var ad, fs [64]uint16
	p, _ := syscall.UTF16PtrFromString(kok)
	r, _, _ := kernel32.NewProc("GetVolumeInformationW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&ad[0])), 64,
		0, 0, 0, uintptr(unsafe.Pointer(&fs[0])), 64)
	if r == 0 {
		return "(okunamıyor)"
	}
	return strings.TrimSpace(syscall.UTF16ToString(ad[:]) + "  " + syscall.UTF16ToString(fs[:]))
}

func boyutMetni(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/(1<<10))
	}
	return fmt.Sprintf("%d B", b)
}

func klasorOku(yol string) ([]dosyaGirdi, error) {
	es, err := os.ReadDir(yol)
	if err != nil {
		return nil, err
	}
	var g []dosyaGirdi
	for _, e := range es {
		d := dosyaGirdi{Ad: e.Name(), Klasor: e.IsDir()}
		if fi, err := e.Info(); err == nil {
			d.Boyut, d.Tarih = fi.Size(), fi.ModTime().Format("2006-01-02 15:04")
		}
		g = append(g, d)
	}
	sort.SliceStable(g, func(i, j int) bool {
		if g[i].Klasor != g[j].Klasor {
			return g[i].Klasor
		}
		return strings.ToLower(g[i].Ad) < strings.ToLower(g[j].Ad)
	})
	return g, nil
}

func runDosyalarGUI() {
	const idListe, idUst, idAc, idNot, idOzet, idYol, idGit = 401, 402, 403, 404, 405, 406, 407
	var (
		win                  *window
		hListe, hYol, hBilgi uintptr
		yol                  string // "" = surucu listesi
		girdiler             []dosyaGirdi
		mesgul               atomic.Bool
	)
	bilgi := func(s string) { win.post(func() { win.setText(hBilgi, s) }) }
	goster := func(yeni string) {
		var items []string
		var g []dosyaGirdi
		if yeni == "" {
			for _, s := range surucuHarfleri() {
				g = append(g, dosyaGirdi{Ad: s, Klasor: true})
				items = append(items, fmt.Sprintf("%-6s %s", s, birimEtiketi(s)))
			}
		} else {
			var err error
			if g, err = klasorOku(yeni); err != nil {
				win.setText(hBilgi, "Açılamadı: "+err.Error())
				return
			}
			for _, d := range g {
				if d.Klasor {
					items = append(items, fmt.Sprintf("%-52s %12s  %s", "["+d.Ad+"]", "<klasör>", d.Tarih))
				} else {
					items = append(items, fmt.Sprintf("%-52s %12s  %s", d.Ad, boyutMetni(d.Boyut), d.Tarih))
				}
			}
		}
		yol, girdiler = yeni, g
		win.lastText[hListe] = ""
		win.setList(hListe, items)
		pSendMessage.Call(hListe, lbSetCur, 0, 0)
		win.setText(hYol, yeni)
		win.setText(hBilgi, fmt.Sprintf("%d öge   (Enter: klasörü aç / programı çalıştır · Esc ya da Alt+Ü: üst klasör)", len(g)))
	}
	secili := func() (dosyaGirdi, string, bool) {
		i := lbSel(hListe)
		if i < 0 || i >= len(girdiler) {
			return dosyaGirdi{}, "", false
		}
		if yol == "" {
			return girdiler[i], girdiler[i].Ad, true
		}
		return girdiler[i], filepath.Join(yol, girdiler[i].Ad), true
	}
	ust := func() {
		switch {
		case yol == "":
		case filepath.Dir(yol) == yol:
			goster("")
		default:
			goster(filepath.Dir(yol))
		}
	}
	ac := func() {
		d, tam, ok := secili()
		if !ok {
			return
		}
		if d.Klasor {
			goster(tam)
			return
		}
		// Calistirilabilir dosya (FTK Imager vb.): kendi klasorunde baslatilir. Diger dosyalar icin yalniz bilgi gosterilir.
		switch strings.ToLower(filepath.Ext(tam)) {
		case ".exe", ".com":
			c := exec.Command(tam)
			c.Dir = filepath.Dir(tam)
			if err := c.Start(); err != nil {
				win.setText(hBilgi, "Çalıştırılamadı: "+err.Error())
			} else {
				win.setText(hBilgi, "Çalıştırıldı: "+tam)
			}
			return
		case ".cmd", ".bat":
			c := exec.Command("cmd.exe", "/c", "start", "", tam)
			c.Dir = filepath.Dir(tam)
			if err := c.Start(); err != nil {
				win.setText(hBilgi, "Çalıştırılamadı: "+err.Error())
			} else {
				win.setText(hBilgi, "Çalıştırıldı: "+tam)
			}
			return
		}
		win.setText(hBilgi, fmt.Sprintf("%s   %d bayt (%s)   %s", tam, d.Boyut, boyutMetni(d.Boyut), d.Tarih))
	}
	win = createWindow("WinFE — Dosyalar (salt okunur)", 980, 640, func(id, code int) {
		switch {
		case id == idListe && code == 2: // cift tiklama
			ac()
		case (id == idAc || id == 1) && code == bnClicked: // Enter
			ac()
		case (id == idUst || id == 2) && code == bnClicked: // Esc de ust klasore cikar
			ust()
		case id == idGit && code == bnClicked:
			goster(strings.TrimSpace(getText(hYol)))
		case id == idNot && code == bnClicked:
			if d, tam, ok := secili(); ok && !d.Klasor {
				c := exec.Command("notepad.exe", tam)
				if err := c.Start(); err != nil {
					win.setText(hBilgi, "Not Defteri açılamadı: "+err.Error())
				}
			}
		case id == idOzet && code == bnClicked:
			d, tam, ok := secili()
			if !ok || d.Klasor || !mesgul.CompareAndSwap(false, true) {
				return
			}
			win.setText(hBilgi, "SHA-256 hesaplanıyor: "+tam)
			go func() {
				defer mesgul.Store(false)
				f, err := os.Open(tam)
				if err != nil {
					bilgi("Açılamadı: " + err.Error())
					return
				}
				defer f.Close()
				h := sha256.New()
				n, err := io.Copy(h, f)
				if err != nil {
					bilgi("Okuma hatası: " + err.Error())
					return
				}
				bilgi(fmt.Sprintf("SHA-256 %s   %d bayt   %s", hex.EncodeToString(h.Sum(nil)), n, tam))
			}()
		}
	})
	win.label("&Konum:", 16, 14, 60, 22)
	hYol = win.edit(78, 10, 700, 26, idYol, 0)
	win.button("&Git", 786, 9, 70, 28, idGit)
	win.button("&Üst", 864, 9, 86, 28, idUst)
	hListe = win.listbox(16, 46, 934, 470, idListe)
	pSendMessage.Call(hListe, wmSetFont, newFontAd(-14, 400, "Consolas"), 1)
	win.button("&Aç / Çalıştır", 16, 524, 110, 30, idAc)
	win.button("&Not Defteri'nde aç", 134, 524, 170, 30, idNot)
	win.button("&SHA-256", 312, 524, 110, 30, idOzet)
	hBilgi = win.add("EDIT", "", esAutoHScroll|esReadOnly, wsExClient, 16, 564, 934, 26, 0)
	win.first = hListe
	win.post(func() {
		if len(os.Args) > 1 && !strings.HasPrefix(os.Args[len(os.Args)-1], "-") {
			goster(os.Args[len(os.Args)-1])
		} else {
			goster("")
		}
	})
	win.run()
}
