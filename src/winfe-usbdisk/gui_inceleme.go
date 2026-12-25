package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"
)

// ---------- İNCELEME PC'si penceresi (kart düzeni + canlı durum) ----------
//
// Solda hedef listesi, seçili hedefin özeti ve eşleştirme; sağda her disk kendi kartında (durumu ve düğmeleri
// kartın üstünde); altta canlı durum şeridi ve günlük. Hedef (WinFE) penceresi bu dosyadan etkilenmez.

// incelemeDeneme: -inceleme-deneme. Ağa çıkmadan örnek hedeflerle açılır; düğmeler yalnız günlüğe yazar.
var incelemeDeneme bool

func sahteHedefler() ([]hedefBilgi, map[string]string) {
	d := func(bus, model, seri string, boyut int64, iscsi int) diskBilgi {
		return diskBilgi{BusID: bus, Ad: `\\.\PhysicalDrive0`, Model: model, Seri: seri, Boyut: boyut, Sektor: 512, Iqn: "iqn.2026-11.net.winfe:ornek-" + bus, Iscsi: iscsi}
	}
	var cok []diskBilgi
	for i := 1; i <= 7; i++ {
		cok = append(cok, d(fmt.Sprintf("1-%d", i), fmt.Sprintf("Ornek Disk %d", i), fmt.Sprintf("SERI%04d", i), int64(i)*250e9, 0))
	}
	hs := []hedefBilgi{
		{IP: "192.0.2.10", Ad: "ORNEK-1", Eslesti: true, Port: 3240, IscsiP: 3260, Ag: "OrnekAg  5 GHz kanal 36, 866.7/866.7 Mbit/sn, sinyal 90%", Gorulme: time.Now(),
			Diskler: []diskBilgi{d("1-1", "Ornek NVMe 512GB", "ABC123", 512e9, 4), d("1-2", "Ornek Flash 16GB", "XYZ789", 16e9, 0), d("1-3", "Cozulmus C:", "DEMO0001", 509e9, 0)}},
		{IP: "192.0.2.11", Ad: "ORNEK-2", Eslesti: false, Port: 3240, IscsiP: 3260, Ag: "kablolu", Gorulme: time.Now(), Diskler: cok},
	}
	return hs, map[string]string{"192.0.2.10/1-3": "01"}
}

func runIncelemeGUI() {
	const (
		idKod, idEsle, idKalan, idSayfa, idPxe, idPxeAd = 202, 203, 208, 209, 210, 211
		idYuva                                          = 300 // yuva i: idYuva+2i (birincil), idYuva+2i+1 (USB)
		yuvaSayisi                                      = 5
		solX, solW                                      = 16, 300
		sagX, sagW                                      = 332, 576
		diskY, diskH                                    = 34, 296
		dugW, dugUsbW, dugH                             = 150, 110, 30
	)
	type yuva struct {
		dolu        bool
		ip          string
		tcp, iscsiP int
		d           diskBilgi
		port        string // USB/IP portu (boş: USB ile bağlı değil)
		kayip       bool   // hedef yanıt vermiyor (son bilinen durum gösteriliyor)
		eslesti     bool
		yerel       yerelDisk // bu PC'deki karşılığı (yerelVar ise)
		yerelVar    bool
	}
	var (
		win                                      *window
		hKod, hLog, hSayfa, hKalan, hPxe, hPxeAd uintptr
		pxeS                                     *pxeSunucu // çalışan PXE sunucusu (nil: kapalı)
		pxeAdresler                              []pxeAday
		tv                                       *tuval
		durumMetni                               string
		hedefSayfa                               int
		dugA, dugB                               [yuvaSayisi]uintptr
		yuvalar                                  [yuvaSayisi]yuva
		kartH, kartAra                           int32
		hedefler                                 []hedefBilgi // listedeki sırayla
		kayipIP                                  string       // listede "yanıt yok" olarak tutulan hedef
		bilinen                                  = map[string]hedefBilgi{}
		seciliIP                                 string
		seciliAtom                               atomic.Value
		portlar                                  = map[string]string{}
		yerel                                    []yerelDisk
		sayfa                                    int
		mesgul                                   atomic.Bool
		mesgulMetin                              string
		// canlı durum
		sayacIP  string
		sonSayac uint32
		sayacVar bool
		sonOlcum time.Time
		hiz      float64
		toplam   uint64
		ist      kesifIstat
		istVar   bool
		duzenle  func()
		yenile   func()
	)
	seciliAtom.Store("")
	temaAcik := modernTema()
	kesif := startKesif()
	logf := func(s string) { win.post(func() { appendLog(hLog, zaman()+"  "+s) }) }

	// pxeListe: PXE için kullanılabilecek adaptörleri açılır listeye doldurur.
	pxeListe := func() {
		pxeAdresler = pxeAdaylar()
		sendMsg(hPxeAd, 0x014B, 0, 0) // CB_RESETCONTENT
		if len(pxeAdresler) == 0 {
			sendMsg(hPxeAd, 0x0143, 0, uintptr(unsafe.Pointer(u16("ayrı adaptör yok"))))
		}
		for _, a := range pxeAdresler {
			sendMsg(hPxeAd, 0x0143, 0, uintptr(unsafe.Pointer(u16(a.Etiket())))) // CB_ADDSTRING
		}
		sendMsg(hPxeAd, 0x014E, 0, 0) // CB_SETCURSEL
	}

	seciliHedef := func() (hedefBilgi, bool) {
		for _, h := range hedefler {
			if h.IP == seciliIP {
				return h, true
			}
		}
		return hedefBilgi{}, false
	}

	// duzenle: (arayüz iş parçacığı) eldeki durumdan kartları, düğmeleri ve durum metnini yeniden kurar.
	duzenle = func() {
		h, ok := seciliHedef()
		kayip := ok && h.IP == kayipIP
		var diskler []diskBilgi
		if ok {
			diskler = h.Diskler
		}
		n := len(diskler)
		switch {
		case n <= 3:
			kartH, kartAra = 92, 10
		case n == 4:
			kartH, kartAra = 68, 8
		default:
			kartH, kartAra = 52, 9
		}
		sayfaSay := (n + yuvaSayisi - 1) / yuvaSayisi
		if sayfa >= sayfaSay {
			sayfa = 0
		}
		goster(hSayfa, sayfaSay > 1)
		if sayfaSay > 1 {
			son := (sayfa + 1) * yuvaSayisi
			if son > n {
				son = n
			}
			win.setText(hSayfa, fmt.Sprintf("Diskler %d–%d / %d   ▸", sayfa*yuvaSayisi+1, son, n))
		}
		bos := !mesgul.Load()
		for i := 0; i < yuvaSayisi; i++ {
			k := sayfa*yuvaSayisi + i
			if k >= n {
				yuvalar[i] = yuva{}
				goster(dugA[i], false)
				goster(dugB[i], false)
				continue
			}
			d := diskler[k]
			y := yuva{dolu: true, ip: h.IP, tcp: h.Port, iscsiP: h.IscsiP, d: d, port: portlar[h.IP+"/"+d.BusID], kayip: kayip, eslesti: h.Eslesti}
			if y.port != "" || d.Iscsi > 0 {
				y.yerel, y.yerelVar = yerelEsle(d, yerel)
			}
			yuvalar[i] = y
			by := int32(diskY) + int32(i)*(kartH+kartAra) + (kartH-dugH)/2
			sag := int32(sagX + sagW - 12)
			bagli := y.port != "" || (d.Iscsi > 0 && !kayip)
			if bagli {
				win.setText(dugA[i], "&Ayır")
				yerlestir(dugA[i], sag-dugUsbW, by, dugUsbW, dugH)
				enable(dugA[i], bos)
				goster(dugA[i], true)
				goster(dugB[i], false)
				continue
			}
			win.setText(dugA[i], "&Hızlı bağla (iSCSI)")
			yerlestir(dugA[i], sag-dugUsbW-8-dugW, by, dugW, dugH)
			yerlestir(dugB[i], sag-dugUsbW, by, dugUsbW, dugH)
			enable(dugA[i], bos && !kayip && h.Eslesti && h.IscsiP != 0 && d.Iqn != "")
			enable(dugB[i], bos && !kayip && h.Eslesti && usbipExe != "")
			goster(dugA[i], true)
			goster(dugB[i], true)
		}
		enable(hKalan, bos)
		switch {
		case mesgulMetin != "":
			durumMetni = ("İşlem sürüyor: " + mesgulMetin)
		case len(hedefler) == 0:
			durumMetni = ("WinFE hedefi aranıyor… (aynı ağda olmalı)")
		case !ok:
			durumMetni = ("Soldan bir hedef seçin.")
		case kayip:
			durumMetni = ("Hedef yanıt vermiyor; son bilinen durum gösteriliyor.\nBağlı kalan diskleri \"Kalanları ayır\" ile ayırabilirsiniz.")
		case !h.Eslesti:
			durumMetni = ("Hedef ekranındaki 6 haneli kodu girip Eşleştir'e basın.")
		case usbipExe == "":
			durumMetni = ("Eşleşti. usbip.exe bulunamadı: \"USB ile bağla\" kullanılamaz (-usbip <yol>).")
		default:
			durumMetni = ("Eşleşti. Bağlamak için diskin kartındaki düğmeye basın.")
		}
		tv.yenile()
	}

	yenile = func() {
		var hs []hedefBilgi
		var ports map[string]string
		if incelemeDeneme {
			hs, ports = sahteHedefler()
		} else {
			hs, ports = kesif.Hedefler(), usbipPorts()
		}
		// Bağlı disk varsa bu PC'deki karşılıkları (disk numarası, sürücü harfi) sorgulanır.
		var yd []yerelDisk
		bagliVar := len(ports) > 0
		for _, h := range hs {
			for _, d := range h.Diskler {
				bagliVar = bagliVar || d.Iscsi > 0
			}
		}
		switch {
		case incelemeDeneme:
			yd = []yerelDisk{{No: 6, Model: "WinFE RO Cozulmus C:", Seri: "DEMO0001", Boyut: 509e9, Harfler: []string{"G:"}}, {No: 7, Model: "WinFE RO Ornek NVMe 51", Seri: "ABC123", Boyut: 512e9}}
		case bagliVar:
			yd = yerelDiskler("WinFE")
		}
		ip, _ := seciliAtom.Load().(string)
		sayac, sayacOk := arayuzAlinan(ip)
		st, stOk := kesif.Istat(ip)
		simdi := time.Now()
		win.post(func() {
			for _, h := range hs {
				bilinen[h.IP] = h
			}
			// Seçili hedef yanıt vermiyorsa son bilinen hâliyle listede kalır (kartları ve Ayır'ı kaybolmasın).
			kayipIP = ""
			if seciliIP != "" {
				bulundu := false
				for _, h := range hs {
					bulundu = bulundu || h.IP == seciliIP
				}
				if b, ok := bilinen[seciliIP]; ok && !bulundu {
					hs = append(hs, b)
					kayipIP = seciliIP
				}
			}
			hedefler, portlar, yerel = hs, ports, yd
			if seciliIP == "" && len(hs) > 0 {
				seciliIP = hs[0].IP
				seciliAtom.Store(seciliIP)
			}
			// canlı durum: arayüz sayacı (32 bit, sarar) 64 bit toplama eklenir
			if ip != sayacIP || !sayacOk {
				sayacIP, sayacVar, hiz = ip, false, 0
				if ip != seciliIP {
					toplam = 0
				}
			}
			if sayacOk && ip == seciliIP {
				if sayacVar {
					fark := sayac - sonSayac
					if dt := simdi.Sub(sonOlcum).Seconds(); dt > 0.2 {
						hiz = float64(fark) / dt / 1e6
					}
					toplam += uint64(fark)
				}
				sonSayac, sonOlcum, sayacVar = sayac, simdi, true
			}
			ist, istVar = st, stOk && ip == seciliIP
			duzenle()
		})
	}

	is := func(metin string, f func()) {
		if !mesgul.CompareAndSwap(false, true) {
			return
		}
		mesgulMetin = metin
		duzenle()
		go func() {
			f()
			mesgul.Store(false)
			win.post(func() { mesgulMetin = ""; duzenle() })
			yenile()
		}()
	}

	// eylem: bir kartın düğmesi. Tıklama anındaki (ip, disk) kullanılır; liste sırası değişse de yanlış diske gitmez.
	eylem := func(tur string, y yuva) {
		ip, d := y.ip, y.d
		ad := fmt.Sprintf("%s %s (%s)", ip, d.BusID, d.Model)
		if incelemeDeneme {
			is("deneme: "+tur+" "+ad, func() {
				logf("deneme kipi: " + tur + " " + ad + " (hiçbir şey yapılmadı)")
				time.Sleep(1500 * time.Millisecond)
			})
			return
		}
		switch tur {
		case "iscsi":
			is("iSCSI ile bağlanıyor: "+d.Model, func() {
				port := usbipPorts()[ip+"/"+d.BusID] // tıklama anındaki durum (2 sn'lik listeye güvenilmez)
				switch {
				case port != "":
					logf("bu disk USB ile bağlı (port " + port + "); önce Ayır")
				case y.iscsiP == 0 || d.Iqn == "":
					logf("hedefte iSCSI yok (eski sürüm); USB ile bağlayın")
				default:
					logf(fmt.Sprintf("iSCSI ile bağlanıyor: %s, %d bağlantı; yönetici onayı istenecek", ad, iscsiBaglantiSayisi))
					logf("iSCSI: " + iscsiBagla(ip, y.iscsiP, d.Iqn))
				}
			})
		case "usb":
			is("USB ile bağlanıyor: "+d.Model, func() {
				if port := usbipPorts()[ip+"/"+d.BusID]; port != "" {
					logf("zaten bağlı (port " + port + ")")
					return
				}
				if d.Iscsi > 0 {
					logf("bu disk iSCSI ile bağlı; aynı disk iki yoldan bağlanmaz, önce Ayır")
					return
				}
				out, err := usbipAttach(ip, y.tcp, d.BusID)
				logf(fmt.Sprintf("bağla %s: %s (hata=%v)", ad, out, err))
			})
		case "ayir": // disk hangi yollardan bağlıysa hepsi ayrılır
			is("ayrılıyor: "+d.Model+" (iSCSI'de 1,5 dakikaya kadar sürebilir)", func() {
				port := usbipPorts()[ip+"/"+d.BusID]
				if port == "" && d.Iscsi == 0 {
					logf("bu disk bağlı değil")
					return
				}
				if port != "" {
					out, err := usbipDetach(port)
					logf(fmt.Sprintf("ayır port %s: %s (hata=%v)", port, out, err))
				}
				if d.Iscsi > 0 {
					logf("iSCSI bağlantısı ayrılıyor; yönetici onayı istenecek")
					r := iscsiAyir(ip, y.iscsiP, d.Iqn)
					logf("iSCSI: " + r)
					if s := ayirIpucu(r); s != "" {
						logf(s)
					}
				}
			})
		}
	}

	win = createWindow("WinFE Uzak Disk — İNCELEME", 940, 730, func(id, code int) {
		switch {
		case id == idPxeAd && code == 7 && pxeS == nil: // CBN_DROPDOWN: liste açılırken adaptörler yeniden okunur
			pxeListe()
		case id == idPxe && code == bnClicked:
			if pxeS != nil {
				pxeS.Durdur()
				pxeS = nil
				win.setText(hPxe, "&PXE başlat")
				enable(hPxeAd, true)
				return
			}
			i := int(int32(sendMsg(hPxeAd, 0x0147, 0, 0))) // CB_GETCURSEL
			if i < 0 || i >= len(pxeAdresler) {
				appendLog(hLog, zaman()+"  PXE: uygun adaptör yok. Ayrı bir Ethernet adaptörüne sabit adres verin (örn. 192.168.123.1/24, ağ geçidi ve DNS boş); internete çıkan adaptör kullanılmaz.")
				return
			}
			aday := pxeAdresler[i]
			if incelemeDeneme {
				appendLog(hLog, zaman()+"  deneme kipi: PXE başlatılmadı ("+aday.Etiket()+")")
				return
			}
			exe, _ := os.Executable()
			kok := filepath.Join(filepath.Dir(exe), "medya")
			is("PXE başlatılıyor: "+aday.Ad, func() {
				adres := aday.IP
				if adres == "" { // adaptörün sabit adresi yok: verilir (bu PC'nin ağ ayarında kalıcı değişiklik)
					logf(fmt.Sprintf("PXE: %s adaptörüne sabit adres veriliyor: %s/24, ağ geçidi ve DNS yok (yönetici işlemi; bu ayar kalıcıdır)", aday.Ad, pxeVarsayilanAdres))
					a, err := pxeAdresVer(aday)
					if err != nil {
						logf("PXE: adres verilemedi: " + err.Error())
						return
					}
					adres = a
				}
				s, err := pxeKur(adres, kok, false, logf)
				if err != nil {
					logf("PXE başlatılamadı: " + err.Error())
					return
				}
				logf("PXE: hedefi bu adaptöre kabloyla bağlayıp ağdan açın (UEFI ya da BIOS/CSM, x64). Hedef açılınca listede görünür.")
				win.post(func() {
					pxeS = s
					win.setText(hPxe, "&PXE durdur")
					enable(hPxeAd, false)
					pxeListe()
				})
			})
		case id == idSayfa && code == bnClicked:
			sayfa++
			duzenle()
		case id == idEsle && code == bnClicked:
			h, ok := seciliHedef()
			kod := strings.ReplaceAll(strings.TrimSpace(getText(hKod)), " ", "")
			if !ok || kod == "" {
				appendLog(hLog, zaman()+"  hedef seçin ve kodu girin")
				return
			}
			if incelemeDeneme {
				appendLog(hLog, zaman()+"  deneme kipi: eşleştirme yapılmadı")
				return
			}
			is("eşleştiriliyor: "+h.Ad, func() {
				if err := kesif.Esle(h.IP, kod); err != nil {
					logf("eşleştirme başarısız: " + err.Error())
				} else {
					logf("eşleşti: " + h.IP)
					time.Sleep(2500 * time.Millisecond) // sonraki keşif yanıtı durumu günceller
				}
			})
		case id == idKalan && code == bnClicked:
			if incelemeDeneme {
				appendLog(hLog, zaman()+"  deneme kipi: Kalanları ayır yapılmadı")
				return
			}
			is("bağlı kalan diskler ayrılıyor", func() {
				portlar, n := usbipKalanPortlar(), iscsiKalanSayisi()
				if len(portlar) == 0 && n == 0 {
					logf("bu PC'de bağlı kalmış WinFE diski yok")
					return
				}
				for _, p := range portlar {
					out, err := usbipDetach(p)
					logf(fmt.Sprintf("ayır port %s: %s (hata=%v)", p, out, err))
				}
				if n > 0 {
					logf(fmt.Sprintf("%d iSCSI oturumu ayrılıyor; yönetici onayı istenecek (kopuk oturumda 1,5 dakikaya kadar sürebilir)", n))
					r := iscsiKalanlariAyir()
					logf("iSCSI: " + r)
					if s := ayirIpucu(r); s != "" {
						logf(s)
					}
				}
			})
		case id >= idYuva && id < idYuva+2*yuvaSayisi && code == bnClicked:
			y := yuvalar[(id-idYuva)/2]
			if !y.dolu {
				return
			}
			switch {
			case (id-idYuva)%2 == 1:
				eylem("usb", y)
			case y.port != "" || y.d.Iscsi > 0:
				eylem("ayir", y)
			default:
				eylem("iscsi", y)
			}
		}
	})

	// --- tek tuval: zemin, başlıklar, kartlar ve durum şeridi burada çizilir; düğmeler ve metin kutuları onun
	// çocuğudur (klavye ve sekme sırası çalışır, düğme köşeleri kartın rengini alır).
	const (
		hedefY, hedefH, hedefSatir, hedefAra, hedefSayfaBoyu = 34, 230, 70, 8, 3
		logY, logH                                           = 490, 186
	)
	diskCiz := func(c *cizici) {
		cizildi := false
		for i, y := range yuvalar {
			if !y.dolu {
				continue
			}
			cizildi = true
			ky := int32(i) * (kartH + kartAra)
			zemin := rKart
			if y.kayip {
				zemin = rKartSoluk
			}
			c.kutu(0, ky, c.w, kartH, zemin, rKenar, 10)
			bagli := y.port != "" || (y.d.Iscsi > 0 && !y.kayip)
			dugAlan := int32(dugW + 8 + dugUsbW + 12)
			if bagli {
				dugAlan = dugUsbW + 12
			}
			hapSag := c.w - dugAlan - 12
			hy := ky + kartH/2 - 22 // hap model satırında durur; ikinci satır (seri) düğmelere kadar uzanır
			var pw int32
			switch {
			case y.port != "":
				pw = c.hap("Bağlı · USB"+harfEki(y.yerel, y.yerelVar), hapSag, hy, rYesilZ, rYesilY)
			case y.d.Iscsi > 0 && !y.kayip:
				pw = c.hap("Bağlı · iSCSI"+harfEki(y.yerel, y.yerelVar), hapSag, hy, rYesilZ, rYesilY)
			case y.kayip:
				pw = c.hap("hedef yanıt vermiyor", hapSag, hy, rKirmiziZ, rKirmiziY)
			case !y.eslesti:
				pw = c.hap("eşleşme bekliyor", hapSag, hy, rSariZ, rSariY)
			default:
				pw = c.hap("Boşta", hapSag, hy, rGriZ, rGriY)
			}
			yw := hapSag - pw - 10 - 14
			orta := ky + kartH/2
			c.yazi(y.d.Model, gdiArac.kalin, rYazi, 14, orta-22, yw, 22, dtSol)
			alt := fmt.Sprintf("%s · %s · seri %s", y.d.BusID, boyutYaz(y.d.Boyut), y.d.Seri)
			switch {
			case y.yerelVar:
				alt += fmt.Sprintf(" · bu PC'de disk %d", y.yerel.No)
			case y.port != "":
				alt += " · USB port " + y.port
			case y.d.Iscsi > 0 && !y.kayip:
				alt += fmt.Sprintf(" · %d bağlantı", y.d.Iscsi)
			}
			c.yazi(alt, gdiArac.kucuk, rSoluk, 14, orta+2, hapSag-14, 20, dtSol)
		}
		if !cizildi {
			c.kutu(0, 0, c.w, 92, rKartSoluk, rKenar, 10)
			c.yazi("Bir hedef seçilince diskleri burada görünür.", gdiArac.normal, rSoluk, 14, 0, c.w-28, 92, dtSol)
		}
	}
	durumCiz := func(c *cizici) {
		h, ok := seciliHedef()
		kw := (c.w - 3*10) / 4
		kutucuk := func(i int32, baslik, deger, alt string) {
			x := i * (kw + 10)
			c.kutu(x, 0, kw, c.h, rKart, rKenar, 10)
			c.yazi(baslik, gdiArac.kucuk, rSoluk, x+12, 6, kw-24, 18, dtSol)
			c.yazi(deger, gdiArac.buyuk, rYazi, x+12, 22, kw-24, 32, dtSol)
			c.yazi(alt, gdiArac.kucuk, rCokSoluk, x+12, 53, kw-24, 18, dtSol)
		}
		if !ok || !sayacVar {
			kutucuk(0, "Ağ alım hızı", "—", "hedefin bağlı olduğu arayüz")
			kutucuk(1, "Alınan veri", "—", "hedef seçildiğinden beri")
		} else {
			kutucuk(0, "Ağ alım hızı", fmt.Sprintf("%.1f MB/sn", hiz), "arayüzün tüm trafiği")
			kutucuk(1, "Alınan veri", boyutYaz(int64(toplam)), "hedef seçildiğinden beri, tüm trafik")
		}
		if !ok || !istVar {
			kutucuk(2, "Keşif kesintisi", "—", "7 sn'den uzun yanıtsızlık")
			kutucuk(3, "Son keşif yanıtı", "—", "")
			return
		}
		alt := "7 sn'den uzun yanıtsızlık yok"
		if ist.Kesinti > 0 {
			alt = fmt.Sprintf("en uzun %.0f sn", ist.EnUzun.Seconds())
		}
		kutucuk(2, "Keşif kesintisi", fmt.Sprintf("%d", ist.Kesinti), alt)
		yas := time.Since(ist.Son).Seconds()
		deger := "şimdi"
		if yas >= 3 {
			deger = fmt.Sprintf("%.0f sn önce", yas)
		}
		kutucuk(3, "Son keşif yanıtı", deger, h.Ad+" · 2 sn'de bir sorulur")
	}
	hedefCiz := func(c *cizici) {
		if len(hedefler) == 0 {
			c.kutu(0, 0, c.w, 112, rKart, rKenar, 12)
			c.yazi("WinFE hedefi aranıyor…", gdiArac.kalin, rSoluk, 14, 30, c.w-28, 24, dtSol)
			c.yazi("Hedef aynı ağda olmalı.", gdiArac.kucuk, rCokSoluk, 14, 56, c.w-28, 20, dtSol)
			return
		}
		if hedefSayfa*hedefSayfaBoyu >= len(hedefler) {
			hedefSayfa = 0
		}
		for i := 0; i < hedefSayfaBoyu; i++ {
			k := hedefSayfa*hedefSayfaBoyu + i
			if k >= len(hedefler) {
				break
			}
			h := hedefler[k]
			y := int32(i) * (hedefSatir + hedefAra)
			if h.IP == seciliIP { // seçili satır: açık mavi zemin, 2 px vurgu kenarı
				c.kutu(0, y, c.w, hedefSatir, rSeciliZ, rKenarSec, 12)
				c.kutu(1, y+1, c.w-2, hedefSatir-2, rSeciliZ, rKenarSec, 11)
			} else {
				c.kutu(0, y, c.w, hedefSatir, rKart, rKenar, 12)
			}
			var pw int32
			switch {
			case h.IP == kayipIP:
				pw = c.hap("yanıt yok", c.w-12, y+9, rKirmiziZ, rKirmiziY)
			case h.Eslesti:
				pw = c.hap("eşleşti", c.w-12, y+9, rYesilZ, rYesilY)
			default:
				pw = c.hap("eşleşmedi", c.w-12, y+9, rSariZ, rSariY)
			}
			c.yazi(h.Ad, gdiArac.kalin, rYazi, 14, y+7, c.w-28-pw-8, 22, dtSol)
			c.yazi(fmt.Sprintf("%s · %d disk", h.IP, len(h.Diskler)), gdiArac.normal, rSoluk, 14, y+28, c.w-28, 20, dtSol)
			ag := strings.Join(strings.Fields(h.Ag), " ")
			if ag == "" {
				ag = "ağ bilgisi yok"
			}
			c.yazi(ag, gdiArac.kucuk, rCokSoluk, 14, y+47, c.w-28, 18, dtSol)
		}
	}
	tv = win.tuval(0, 0, 940, 730, func(c *cizici) {
		c.yazi("Hedefler", gdiArac.baslik, rSoluk, solX, 10, 150, 20, dtSol)
		if len(hedefler) > hedefSayfaBoyu {
			c.yazi(fmt.Sprintf("%d hedef · sonraki ▸", len(hedefler)), gdiArac.kucuk, rKenarSec, solX+solW-150, 10, 150, 20, dtSag)
		}
		c.yazi("Diskler", gdiArac.baslik, rSoluk, sagX, 10, 150, 20, dtSol)
		c.bolge(solX, hedefY, solW, hedefH, hedefCiz)
		c.yazi("Eşleştirme kodu", gdiArac.baslik, rSoluk, solX, 274, 200, 20, dtSol)
		c.bolge(sagX, diskY, sagW, diskH, diskCiz)
		c.bolge(solX, 342, 892, 74, durumCiz)
		c.yaziCok(durumMetni, gdiArac.normal, rYazi, solX, 424, 740, 40)
		c.yazi("Günlük", gdiArac.baslik, rSoluk, solX, 466, 200, 20, dtSol)
		c.yazi("PXE adaptörü", gdiArac.kucuk, rSoluk, 360, 464, 150, 22, dtSag)
		c.kutu(solX, logY, 892, logH, rKart, rKenar, 12)
	})
	tv.zemin = rZemin
	tv.tik = func(x, y int32) {
		if len(hedefler) > hedefSayfaBoyu && x >= solX+solW-150 && x < solX+solW && y >= 6 && y < 32 {
			hedefSayfa++
			tv.yenile()
			return
		}
		if x < solX || x >= solX+solW || y < hedefY || y >= hedefY+hedefH {
			return
		}
		k := hedefSayfa*hedefSayfaBoyu + int(y-hedefY)/(hedefSatir+hedefAra)
		if int(y-hedefY)%(hedefSatir+hedefAra) >= hedefSatir || k >= len(hedefler) {
			return
		}
		seciliIP = hedefler[k].IP
		seciliAtom.Store(seciliIP)
		sayfa = 0
		duzenle()
		go yenile()
	}
	hKod = win.addTo(tv.hwnd, "EDIT", "", wsTabStop|esAutoHScroll, wsExClient, solX, 298, 130, 28, idKod)
	win.addTo(tv.hwnd, "BUTTON", "&Eşleştir", wsTabStop, 0, solX+138, 297, 100, 30, idEsle)
	for i := 0; i < yuvaSayisi; i++ {
		dugA[i] = win.addTo(tv.hwnd, "BUTTON", "&Hızlı bağla (iSCSI)", wsTabStop, 0, sagX, diskY, dugW, dugH, idYuva+2*i)
		dugB[i] = win.addTo(tv.hwnd, "BUTTON", "&USB ile bağla", wsTabStop, 0, sagX, diskY, dugUsbW, dugH, idYuva+2*i+1)
		tv.ctlZemin[dugA[i]], tv.ctlZemin[dugB[i]] = rKart, rKart
		goster(dugA[i], false)
		goster(dugB[i], false)
	}
	hSayfa = win.addTo(tv.hwnd, "BUTTON", "", wsTabStop, 0, sagX+sagW-190, 4, 190, 26, idSayfa)
	goster(hSayfa, false)
	hKalan = win.addTo(tv.hwnd, "BUTTON", "&Kalanları ayır", wsTabStop, 0, 778, 426, 130, 30, idKalan) // hedef görünmese de bu PC'deki bağlantıları ayırır
	// günlük: beyaz kartın içinde kenarsız, salt okunur metin kutusu (seçilip kopyalanabilir)
	hLog = win.addTo(tv.hwnd, "EDIT", "", wsVScroll|esMultiline|esReadOnly|esAutoVScroll, 0, solX+12, logY+8, 892-20, logH-16, 0)
	pSendMessage.Call(hLog, emLimit, 0, 0)
	tv.ctlZemin[hLog] = rKart
	// PXE: hedefi flash olmadan, seçilen ayrı adaptör üzerinden açar (sunucu bu pencerenin içinde çalışır)
	hPxeAd = win.addTo(tv.hwnd, "COMBOBOX", "", wsTabStop|wsVScroll|0x0003, 0, 518, 461, 252, 220, idPxeAd) // CBS_DROPDOWNLIST
	hPxe = win.addTo(tv.hwnd, "BUTTON", "&PXE başlat", wsTabStop, 0, 778, 459, 130, 28, idPxe)
	pxeListe()
	win.first = hKod

	go func() {
		if incelemeDeneme {
			logf("DENEME KİPİ: örnek hedefler gösteriliyor; düğmeler hiçbir şey bağlamaz ya da ayırmaz")
		} else {
			logf("usbip.exe: " + usbipExe)
		}
		if !temaAcik {
			logf("not: Windows görsel teması açılamadı, düğmeler eski görünümde")
		}
		for {
			yenile()
			time.Sleep(2 * time.Second)
		}
	}()
	win.run()
}

// harfEki: bağlı diskin bu PC'deki sürücü harfleri (" · G:"); disk bulundu ama harfi yoksa " · harf yok".
func harfEki(y yerelDisk, var_ bool) string {
	switch {
	case !var_:
		return ""
	case len(y.Harfler) == 0:
		return " · harf yok"
	}
	return " · " + strings.Join(y.Harfler, " ")
}

func sendMsg(h uintptr, msg, wp, lp uintptr) uintptr {
	r, _, _ := pSendMessage.Call(h, msg, wp, lp)
	return r
}
