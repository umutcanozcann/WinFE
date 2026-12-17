package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

func zaman() string { return time.Now().Format("15:04:05") }

// ---------- HEDEF (WinFE) penceresi ----------

func runHedefGUI() {
	const (
		idTara, idAglar, idParola, idBaglan, idSurucu = 101, 102, 103, 104, 105
	)
	var (
		win                                             *window
		hAglar, hParola, hDurum, hKod, hDiskler, hIstat uintptr
		hLog, hTara, hBaglan                            uintptr
		aglar                                           []wifiNet
		agent                                           *Agent
		mesgul                                          atomic.Bool
	)
	// Pencere gunlugu WinPE'de X:\winfe-pencere.log dosyasina da yazilir (SSH ile uzaktan okunabilsin diye).
	// Acik Windows'ta (canli hedef) exe'nin yanina, yani flash'a yazilir; hedef diske yazilmaz.
	canli := canliKip()
	gunlukDosya, _ := os.OpenFile(gunlukYolu("pencere.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	const canliAgNotu = "açık Windows'ta ağ Windows'un kendisinden yönetilir; bu düğme hedefe Wi-Fi profili yazacağı için kapalıdır"
	logf := func(s string) {
		satir := zaman() + "  " + s
		if gunlukDosya != nil {
			gunlukDosya.WriteString(satir + "\r\n")
		}
		win.post(func() { appendLog(hLog, satir) })
	}

	tara := func() {
		if !mesgul.CompareAndSwap(false, true) {
			return
		}
		go func() {
			defer mesgul.Store(false)
			nets, err := wifiScan()
			if err != nil {
				logf("ağ taraması başarısız: " + err.Error())
				return
			}
			logf(fmt.Sprintf("%d ağ bulundu", len(nets)))
			win.post(func() {
				aglar = nets
				var items []string
				for _, n := range nets {
					items = append(items, fmt.Sprintf("%3d%%   %-7s k.%-3s  %s   (%s)   %s", n.Signal, n.Band, n.Channel, n.SSID, n.Auth, n.BSSID))
				}
				win.lastText[hAglar] = ""
				win.setList(hAglar, items)
			})
		}()
	}
	baglan := func() {
		i := lbSel(hAglar)
		if i < 0 || i >= len(aglar) {
			appendLog(hLog, zaman()+"  önce listeden bir ağ seçin")
			return
		}
		n, pass := aglar[i], getText(hParola)
		if !mesgul.CompareAndSwap(false, true) {
			return
		}
		go func() {
			defer mesgul.Store(false)
			logf("bağlanılıyor: " + n.SSID)
			if err := wifiConnect(n, pass, logf); err != nil {
				logf("HATA: " + err.Error())
			}
		}()
	}

	baslik := "WinFE Uzak Disk — HEDEF (salt okunur)"
	if canli {
		baslik = "WinFE Uzak Disk — CANLI HEDEF (açık Windows: program diske yazmaz, sistem çalışıyor)"
	}
	win = createWindow(baslik, 900, 640, func(id, code int) {
		switch {
		case id == idTara && code == bnClicked:
			tara()
		case (id == idBaglan || id == 1) && code == bnClicked: // id 1 = Enter tusu (IDOK)
			if canli {
				appendLog(hLog, zaman()+"  "+canliAgNotu)
				return
			}
			baglan()
		case id == idSurucu && code == bnClicked:
			if canli {
				appendLog(hLog, zaman()+"  açık Windows'ta sürücü kurulmaz (hedefin işletim sistemini değiştirirdi)")
				return
			}
			exe, _ := os.Executable()
			c := exec.Command(exe, "-suruculer")
			c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008} // DETACHED_PROCESS: konsol penceresi acilmaz
			if err := c.Start(); err != nil {
				appendLog(hLog, zaman()+"  Sürücüler penceresi açılamadı: "+err.Error())
			}
		case id == 2: // Esc: yanlislikla kapanmasin
		}
	})
	win.label("1) &Wi-Fi ağı  (↑↓ seç, Tab, parola, Enter)", 16, 12, 300, 20)
	hTara = win.button("Ağları &tara", 316, 8, 110, 28, idTara)
	hAglar = win.listbox(16, 42, 410, 166, idAglar)
	win.label("&Parola:", 16, 220, 60, 22)
	hParola = win.edit(76, 216, 230, 26, idParola, esPassword)
	hBaglan = win.button("&Bağlan", 316, 215, 110, 28, idBaglan)
	win.first = hAglar
	hDurum = win.label("Wi-Fi: hazırlanıyor…", 16, 250, 410, 88)

	win.label("2) İnceleme bilgisayarında girilecek eşleştirme kodu", 450, 12, 420, 20)
	hKod = win.add("STATIC", "— — —", ssCenter, wsExClient, 450, 38, 420, 56, 0)
	pSendMessage.Call(hKod, wmSetFont, newFont(-40, 700), 1)
	win.label("Sunulan diskler (hepsi salt okunur):", 450, 104, 420, 20)
	hDiskler = win.listbox(450, 126, 420, 150, 0)
	hIstat = win.label("", 450, 282, 420, 54)
	win.label("Günlük:", 16, 340, 200, 20)
	win.button("&Sürücüler…", 740, 334, 130, 26, idSurucu)
	hLog = win.logbox(16, 362, 854, 228)
	_, _ = hTara, hBaglan

	if canli {
		pEnableWindow.Call(hBaglan, 0)
		pEnableWindow.Call(hParola, 0)
	}

	go func() {
		wifiPrepare(logf)
		if canli {
			logf("CANLI HEDEF: bu bilgisayarın kendi Windows'u çalışıyor. Program disklere yazmaz; işletim sistemi yazmayı sürdürür, okunan görüntü tek bir ana ait değildir.")
			logf("günlükler: " + gunlukYolu("pencere.log"))
			duvarKuraliEkle(logf)
			uykuEngelle()
			if hedefImaj == "" {
				cozulmusBirimleriEkle(logf)
			} else {
				bitlockerDurumu(logf)
			}
		}
		a, err := startAgent(logf)
		if err != nil {
			logf("HATA: disk sunucusu başlatılamadı: " + err.Error())
		} else {
			agent = a
			logf(fmt.Sprintf("disk sunucusu hazır: TCP %d, keşif UDP %d", usbipPort, kesifPort))
			startSSH(a, logf)
			win.post(func() { win.setText(hKod, a.Code[:3]+" "+a.Code[3:]) })
		}
		if !canli { // canli hedefte acilis taramasi yok: netsh calistirmak hedefin olay gunlugune kayit yazdirir
			tara()
		}
		var last uint64
		var otoDeneme time.Time   // otomatik surucu kurulumunun son denemesi
		var otoDurum atomic.Int32 // 0 bekliyor, 1 calisiyor, 2 bitti
		for range time.Tick(2 * time.Second) {
			st, ssid, ozet := wifiStatus()
			if agent != nil {
				agent.agOzet.Store(strings.TrimSpace(ssid + "  " + ozet))
			}
			var ips []string
			for _, ia := range localIPv4() {
				ips = append(ips, ia.IP.String())
			}
			// Ag gelince eksik suruculer kendiliginden indirilip kurulur (bir kez; internet yoksa 30 sn'de bir yeniden denenir).
			if !otoSurucuKapali && len(ips) > 0 && otoDurum.Load() == 0 && time.Since(otoDeneme) > 30*time.Second {
				otoDeneme = time.Now()
				otoDurum.Store(1)
				go func() {
					if otomatikSurucuKur(logf) {
						otoDurum.Store(2) // bitti
					} else {
						otoDurum.Store(0) // internet yok: sonra yeniden denenir
					}
				}()
			}
			durum := fmt.Sprintf("Wi-Fi: %s  %s\r\n%s\r\nBu bilgisayarın IP adresi: %s", st, ssid, ozet, strings.Join(ips, ", "))
			if len(ips) == 0 {
				durum = fmt.Sprintf("Wi-Fi: %s  %s\r\nIP adresi yok (ağa bağlı değil)", st, ssid)
			}
			var items []string
			istat := ""
			if agent != nil {
				for _, d := range agent.Disks() {
					s := fmt.Sprintf("%s   %s   %s   %s", d.BusID, strings.TrimPrefix(d.Ad, `\\.\`), d.Model, boyutYaz(d.Boyut))
					if d.Bagli {
						s += "   ← BAĞLI"
					}
					items = append(items, s)
				}
				s := agent.Stats()
				istat = fmt.Sprintf("Eşleşen: %s\r\nOkunan: %.1f MB  (%.2f MB/sn)\r\nReddedilen yazma: %d   Okuma hatası: %d",
					strings.Join(agent.Paired(), ", "), float64(s.ReadBytes)/1e6, float64(s.ReadBytes-last)/2/1e6, s.WriteRejected, s.ReadErrors)
				last = s.ReadBytes
			}
			win.post(func() {
				win.setText(hDurum, durum)
				win.setList(hDiskler, items)
				win.setText(hIstat, istat)
			})
		}
	}()
	win.run()
	if canli { // pencere kapandi: gecici guvenlik duvari kuralini kaldir
		out, err := duvarKuraliSil()
		if gunlukDosya != nil {
			gunlukDosya.WriteString(fmt.Sprintf("%s  güvenlik duvarı kuralı silindi: %s (hata=%v)\r\n", zaman(), out, err))
			gunlukDosya.Close()
		}
	}
}
