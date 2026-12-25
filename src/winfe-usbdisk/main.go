// winfe-usbdisk: bir fiziksel diski (ya da deneme imajini) SALT OKUNUR olarak
// USB/IP uzerinden USB yigin depolama aygiti gibi sunar. Karsi tarafta
// usbip-win2 "usbip.exe attach -r <adres> -b 1-1" ile disk yerel USB disk olarak gorunur.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func main() {
	list := flag.Bool("list", false, "okunabilir fiziksel diskleri listele ve cik")
	diskNo := flag.Int("disk", -1, "sunulacak fiziksel disk numarasi (\\\\.\\PhysicalDriveN)")
	image := flag.String("image", "", "fiziksel disk yerine ham imaj dosyasi (deneme)")
	birim := flag.String("birim", "", "fiziksel disk yerine bir birimi (ornek C:) yapay MBR ile disk olarak sun (kilidi acik BitLocker birimi cozulmus okunur)")
	listen := flag.String("listen", "0.0.0.0:3240", "dinlenecek adres:port")
	allow := flag.String("allow", "", "yalniz bu IP adreslerinden baglanti kabul et (virgulle ayrilir)")
	logPath := flag.String("log", "", "JSONL gunluk dosyasi (bos: yalniz ekran)")
	hedef := flag.Bool("hedef", false, "HEDEF penceresi (WinFE): Wi-Fi, eslestirme kodu, tum diskleri sun")
	inceleme := flag.Bool("inceleme", false, "INCELEME penceresi: agdaki WinFE'yi bul, disklerini bagla")
	flag.BoolVar(&incelemeDeneme, "inceleme-deneme", false, "deneme: INCELEME penceresini ornek hedeflerle ac (aga cikmaz, dugmeler yalniz gunluge yazar)")
	flag.IntVar(&usbipPort, "port", 3240, "hedef penceresinde USB/IP dinleme portu")
	flag.BoolVar(&usb2Kal, "usb2", false, "Wi-Fi adaptorunu USB 3.0 kipine gecirme (surucunun varsayilan USB 2.0 kipinde birak)")
	surucuYukle := flag.Bool("surucu-yukle", false, "surucusuz aygitlara uyan gomulu suruculeri yukle ve cik (WinFE acilisi)")
	diskHizNo := flag.Int("disk-hiz", -1, "olcum: fiziksel disk N'yi yerelde sirali oku (ag yok)")
	agSun := flag.Bool("ag-hiz-sun", false, "olcum: ham ag hizi sunucusu (TCP 3260; -allow ile sinirlanir)")
	agAl := flag.String("ag-hiz-al", "", "olcum: ham ag hizi istemcisi, hedef IP")
	akis := flag.Int("akis", 1, "olcum: -ag-hiz-al icin paralel baglanti sayisi")
	iscsiKip := flag.Bool("iscsi", false, "-disk/-image ile: USB/IP yerine iSCSI hedefi olarak sun (deneme)")
	okuNo := flag.Int("oku-hiz", -1, "olcum: fiziksel disk N'yi -is adet es zamanli istekle sirali oku")
	okuIs := flag.Int("is", 1, "olcum: -oku-hiz icin es zamanli istek sayisi")
	okuBlok := flag.Int("blok", 1<<20, "olcum: -oku-hiz icin blok boyutu (bayt)")
	iscsiOlc := flag.String("iscsi-olc", "", "olcum: adres:port'taki iSCSI hedefinden kendi istemcimizle oku")
	derinlik := flag.Int("derinlik", 16, "olcum: -iscsi-olc icin ucustaki komut sayisi")
	komutBayt := flag.Int("komut", 262144, "olcum: -iscsi-olc icin komut basina bayt")
	parca := flag.Int("parca", 65536, "olcum: -iscsi-olc icin istenen veri parcasi (MaxRecvDataSegmentLength)")
	dosyalarGUI := flag.Bool("dosyalar", false, "Dosyalar penceresi: salt okunur dosya gezgini")
	otoSurucu := flag.Bool("oto-surucu", true, "hedef penceresi: ag gelince eksik suruculeri Microsoft Update Catalog'dan kendiliginden indir ve kur")
	suruculerGUI := flag.Bool("suruculer", false, "Suruculer penceresi: surucusuz aygitlari listele, kur")
	katalogKur := flag.Bool("katalog-kur", false, "surucusuz aygitlarin hepsini Microsoft Update Catalog'dan indirip kur (pencere olmadan)")
	katalogDene := flag.String("katalog-dene", "", "deneme: aygit kimligi icin katalogdan indir, dogrula, ac (kurma)")
	bekle := flag.Bool("bekle", false, "hedef penceresini WinFE yazma koruma penceresi kapandiktan sonra ac (acilista otomatik baslatma)")
	usbipYol := flag.String("usbip", "", "usbip-win2 usbip.exe yolu (inceleme penceresi icin)")
	iscsiAyirDene := flag.String("iscsi-ayir", "", "deneme: ip:port,iqn — inceleme penceresinin Ayir adimini calistir")
	pxeAdres := flag.String("pxe", "", "PXE sunucusu: hedefi flash olmadan kablo uzerinden acar; ayri adaptorun sabit IPv4 adresi (ornek 192.168.123.1)")
	pxeKok := flag.String("pxe-kok", "", "-pxe icin medya klasoru (bos: exe'nin yanindaki medya)")
	pxeZorla := flag.Bool("pxe-zorla", false, "-pxe: internete cikan adaptorde de calis (onerilmez; ag gecidi/DNS yine verilmez)")
	yerelDok := flag.Bool("yerel-diskler", false, "deneme: bu PC'deki diskleri (numara, model, seri, boyut, surucu harfi) listele ve cik")
	flag.Parse()
	otoSurucuKapali = !*otoSurucu
	if *pxeAdres != "" {
		kok := *pxeKok
		if kok == "" {
			exe, _ := os.Executable()
			kok = filepath.Join(filepath.Dir(exe), "medya")
		}
		if err := pxeBaslat(*pxeAdres, kok, *pxeZorla, func(s string) { fmt.Println(time.Now().Format("15:04:05") + "  " + s) }); err != nil {
			fmt.Println("HATA: " + err.Error())
			os.Exit(1)
		}
		return
	}
	if *yerelDok {
		for _, y := range yerelDiskler("") {
			fmt.Printf("disk %d | %s | seri %s | %d bayt | %s\n", y.No, y.Model, y.Seri, y.Boyut, strings.Join(y.Harfler, " "))
		}
		return
	}
	if *iscsiAyirDene != "" {
		var ip, iqn string
		var port int
		if p := strings.SplitN(*iscsiAyirDene, ",", 2); len(p) == 2 {
			iqn = p[1]
			if h, ps, err := net.SplitHostPort(p[0]); err == nil {
				ip = h
				fmt.Sscan(ps, &port)
			}
		}
		if ip == "" || port == 0 || !strings.HasPrefix(iqn, "iqn.2026-11.net.winfe:") {
			fmt.Fprintln(os.Stderr, "Kullanim: -iscsi-ayir ip:port,iqn.2026-11.net.winfe:...")
			os.Exit(2)
		}
		fmt.Println(iscsiAyir(ip, port, iqn))
		return
	}
	// WinFE menusu dosya gezginini "explorer.exe" adiyla calistirir; program bu adla kopyalanmissa gezgin acilir.
	if *dosyalarGUI || strings.EqualFold(filepath.Base(os.Args[0]), "explorer.exe") {
		runDosyalarGUI()
		return
	}

	// Parametresiz: WinPE'de HEDEF, normal Windows'ta INCELEME penceresi acilir.
	// Exe "WinFE-Hedef*.exe" adiyla kopyalanmissa acik Windows'ta da HEDEF penceresi acilir (canli hedef).
	if len(os.Args) == 1 {
		*hedef = isWinPE() || hedefAdiyla()
		*inceleme = !*hedef
	}
	if *iscsiOlc != "" {
		iscsiIstemciOlc(*iscsiOlc, *derinlik, *komutBayt, *parca, 10*time.Second)
		return
	}
	if *okuNo >= 0 {
		okuHiz(*okuNo, *okuIs, *okuBlok, 10*time.Second)
		return
	}
	if *diskHizNo >= 0 {
		diskHiz(*diskHizNo, 6*time.Second)
		return
	}
	if *agSun {
		agHizSun(strings.TrimSpace(*allow))
		return
	}
	if *agAl != "" {
		agHizAl(*agAl, *akis, 10*time.Second)
		return
	}
	if *suruculerGUI {
		runSuruculerGUI()
		return
	}
	if *katalogKur {
		katalogKurHepsi()
		return
	}
	if *katalogDene != "" {
		k, infs, err := katalogIndir(strings.ToUpper(*katalogDene), filepath.Join(surucuAlani(), "deneme"), func(s string) { fmt.Println(s) })
		fmt.Println("klasor:", k, "INF:", infs, "hata:", err)
		return
	}
	if *surucuYukle {
		n := gomuluSuruculeriYukle(func(s string) { fmt.Println(s) })
		fmt.Println("yuklenen surucu sayisi:", n)
		return
	}
	if *hedef {
		if *bekle {
			acilisiBekle()
		}
		hedefImaj = *image
		if canliKip() {
			otoSurucuKapali = true // acik Windows'a surucu kurulmaz
			if !yoneticiMi() {     // fiziksel disk okumak yonetici ister: UAC ile yeniden baslat
				pFreeConsole.Call()
				exe, _ := os.Executable()
				arg := []string{"-hedef"}
				for _, a := range os.Args[1:] {
					if a != "-hedef" {
						arg = append(arg, `"`+a+`"`)
					}
				}
				if err := runElevated(exe, strings.Join(arg, " ")); err != nil {
					mesajKutusu("WinFE Uzak Disk — HEDEF", "Yönetici yetkisi alınamadı: "+err.Error()+
						"\r\n\r\nFiziksel diskleri okumak için yönetici yetkisi gerekir.")
				}
				return
			}
		}
		runHedefGUI()
		return
	}
	if *inceleme {
		usbipExe = findUsbip(*usbipYol)
		runIncelemeGUI()
		return
	}
	if *list {
		listDisks()
		return
	}
	var disk *Disk
	var err error
	switch {
	case *birim != "":
		disk, err = openBirim(*birim)
	case *image != "":
		disk, err = openImage(*image)
	case *diskNo >= 0:
		disk, err = openPhysical(*diskNo)
	default:
		fmt.Fprintln(os.Stderr, "Kullanim: winfe-usbdisk -list | -disk N [-allow IP] [-listen adres:port] [-log dosya]")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "HATA:", err)
		os.Exit(1)
	}
	defer disk.Close()

	var logFile *os.File
	if *logPath != "" {
		if logFile, err = os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "HATA: gunluk acilamadi:", err)
			os.Exit(1)
		}
		defer logFile.Close()
	}
	var mu sync.Mutex
	seq := 0
	logf := func(event string, kv ...any) {
		mu.Lock()
		defer mu.Unlock()
		seq++
		rec := map[string]any{"zaman": time.Now().UTC().Format(time.RFC3339Nano), "sira": seq, "olay": event}
		for i := 0; i+1 < len(kv); i += 2 {
			rec[fmt.Sprint(kv[i])] = kv[i+1]
		}
		b, _ := json.Marshal(rec)
		fmt.Println(string(b))
		if logFile != nil {
			logFile.Write(append(b, '\n'))
		}
	}

	allowSet := map[string]bool{}
	for _, a := range strings.Split(*allow, ",") {
		if a = strings.TrimSpace(a); a != "" {
			allowSet[a] = true
		}
	}
	var allowed func(string) bool
	if len(allowSet) > 0 {
		allowed = func(ip string) bool { return allowSet[ip] }
	}
	srv := newServer([]*Disk{disk}, allowed, logf)
	if *iscsiKip {
		if _, err := startISCSI(srv, *listen); err != nil {
			fmt.Fprintln(os.Stderr, "HATA:", err)
			os.Exit(1)
		}
		logf("iscsi_dinleniyor", "adres", *listen, "kaynak", disk.Name, "boyut", disk.Size, "izinli", *allow, "erisim", "salt-okunur")
		select {}
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "HATA:", err)
		os.Exit(1)
	}
	logf("dinleniyor", "adres", *listen, "kaynak", disk.Name, "model", disk.Model, "seri", disk.Serial,
		"boyut", disk.Size, "sektor", disk.SectorSize, "izinli", *allow, "erisim", "salt-okunur")
	if allowed == nil {
		logf("uyari", "mesaj", "-allow verilmedi: agdaki her adres diski okuyabilir")
	}

	go func() { // ilerleme satiri: 5 sn'de bir, degisiklik varsa
		var last uint64
		for range time.Tick(5 * time.Second) {
			st := srv.stats
			if st.ReadBytes != last {
				logf("ilerleme", "okunan_bayt", st.ReadBytes, "okuma_komutu", st.ReadCmds,
					"hiz_MBps", float64(st.ReadBytes-last)/5/1e6, "reddedilen_yazma", st.WriteRejected, "okuma_hatasi", st.ReadErrors)
				last = st.ReadBytes
			}
		}
	}()
	if err := srv.Serve(ln); err != nil {
		fmt.Fprintln(os.Stderr, "HATA:", err)
		os.Exit(1)
	}
}
