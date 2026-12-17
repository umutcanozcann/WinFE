package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Kesif ve eslestirme (UDP 3241, JSON):
//   inceleme -> yayin   {"t":"ARA"}                  hedef -> tekil yanit {"t":"WINFE",...}
//   inceleme -> tekil   {"t":"ESLE","kod":"123456"}  hedef -> tekil yanit {"t":"ESLE_YANIT","tamam":true}
// Eslesen IP, USB/IP (TCP 3240) izin listesine girer. 5 yanlis koddan sonra o IP reddedilir.

const (
	kesifPort = 3241
)

// usbipPort: USB/IP dinleme portu (hedefte -port ile degistirilebilir; kesif yanitinda bildirilir).
var usbipPort = 3240

type diskBilgi struct {
	BusID  string `json:"busid"`
	Ad     string `json:"ad"`
	Model  string `json:"model"`
	Seri   string `json:"seri"`
	Boyut  int64  `json:"boyut"`
	Sektor int    `json:"sektor"`
	Bagli  bool   `json:"bagli"`
	Iqn    string `json:"iqn,omitempty"`   // bos: hedefte iSCSI yok
	Iscsi  int    `json:"iscsi,omitempty"` // acik iSCSI baglanti sayisi
}

type kesifMesaj struct {
	T       string      `json:"t"`
	Kod     string      `json:"kod,omitempty"`
	Ad      string      `json:"ad,omitempty"`
	Eslesti bool        `json:"eslesti,omitempty"`
	Tamam   bool        `json:"tamam,omitempty"`
	Port    int         `json:"port,omitempty"`
	Ag      string      `json:"ag,omitempty"`
	IscsiP  int         `json:"iscsi_port,omitempty"`
	Neden   string      `json:"neden,omitempty"`
	Diskler []diskBilgi `json:"diskler,omitempty"`
}

// ---------- hedef (WinFE) tarafi ----------

type Agent struct {
	Code   string
	agOzet atomic.Value // hedefin Wi-Fi baglanti ozeti (string)
	iscsi  *iscsiServer // nil: iSCSI kapali
	srv    *Server
	ln     net.Listener
	udp    *net.UDPConn
	logf   func(string)

	mu      sync.Mutex
	allowed map[string]bool
	fails   map[string]int
}

func enumDisks() []*Disk {
	var ds []*Disk
	for n := 0; n < 64; n++ {
		if d, err := openPhysical(n); err == nil {
			ds = append(ds, d)
		}
	}
	return ds
}

func startAgent(logf func(string)) (*Agent, error) {
	a := &Agent{logf: logf, allowed: map[string]bool{}, fails: map[string]int{}}
	a.agOzet.Store("")
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	a.Code = fmt.Sprintf("%06d", (uint32(b[0])<<24|uint32(b[1])<<16|uint32(b[2])<<8|uint32(b[3]))%1000000)
	disks := append(enumDisks(), ekDiskler...)
	if hedefImaj != "" { // deneme: fiziksel diskler yerine tek imaj dosyasi
		d, err := openImage(hedefImaj)
		if err != nil {
			return nil, err
		}
		disks = []*Disk{d}
	}
	if len(disks) == 0 {
		return nil, fmt.Errorf("okunabilir fiziksel disk yok (yonetici/SYSTEM yetkisi gerekir)")
	}
	// WinPE'de X:\ (RAM disk); acik Windows'ta exe'nin yani (flash). Imaj denemesinde gunluk dosyasi yazilmaz.
	var logFile *os.File
	if isWinPE() || hedefImaj == "" {
		logFile, _ = os.OpenFile(gunlukYolu("usbdisk.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	}
	var lmu sync.Mutex
	seq := 0
	jlog := func(event string, kv ...any) {
		lmu.Lock()
		defer lmu.Unlock()
		seq++
		rec := map[string]any{"zaman": time.Now().UTC().Format(time.RFC3339Nano), "sira": seq, "olay": event}
		parts := []string{event}
		for i := 0; i+1 < len(kv); i += 2 {
			rec[fmt.Sprint(kv[i])] = kv[i+1]
			parts = append(parts, fmt.Sprintf("%v=%v", kv[i], kv[i+1]))
		}
		if logFile != nil {
			j, _ := json.Marshal(rec)
			logFile.Write(append(j, '\n'))
		}
		logf(strings.Join(parts, " "))
	}
	a.srv = newServer(disks, a.isAllowed, jlog)
	var err error
	if a.ln, err = net.Listen("tcp", fmt.Sprintf(":%d", usbipPort)); err != nil {
		return nil, err
	}
	if a.udp, err = net.ListenUDP("udp4", &net.UDPAddr{Port: kesifPort}); err != nil {
		a.ln.Close()
		return nil, err
	}
	go a.srv.Serve(a.ln)
	if is, err := startISCSI(a.srv, fmt.Sprintf(":%d", iscsiPort)); err != nil {
		logf("UYARI: iSCSI baslatilamadi: " + err.Error())
	} else {
		a.iscsi = is
		for _, e := range a.srv.exports {
			jlog("iscsi_hedef", "busid", e.busID, "kaynak", e.disk.Name, "erisim", "salt-okunur")
		}
	}
	go a.kesifLoop()
	for _, e := range a.srv.exports {
		jlog("disk_sunuluyor", "busid", e.busID, "kaynak", e.disk.Name, "model", e.disk.Model,
			"seri", e.disk.Serial, "boyut", e.disk.Size, "erisim", "salt-okunur")
	}
	return a, nil
}

func (a *Agent) isAllowed(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.allowed[ip]
}

func (a *Agent) Paired() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var s []string
	for ip := range a.allowed {
		s = append(s, ip)
	}
	return s
}

func (a *Agent) Disks() []diskBilgi {
	var ds []diskBilgi
	for _, e := range a.srv.exports {
		d := diskBilgi{e.busID, e.disk.Name, e.disk.Model, e.disk.Serial, e.disk.Size, e.disk.SectorSize,
			e.imported.Load() || atomic.LoadInt32(&e.iscsiConns) > 0, "", int(atomic.LoadInt32(&e.iscsiConns))}
		if a.iscsi != nil {
			d.Iqn = a.iscsi.iqn(e)
		}
		ds = append(ds, d)
	}
	return ds
}

func (a *Agent) Stats() Stats { return a.srv.stats }

func (a *Agent) kesifLoop() {
	buf := make([]byte, 2048)
	host, _ := os.Hostname()
	for {
		n, from, err := a.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		var m kesifMesaj
		if json.Unmarshal(buf[:n], &m) != nil {
			continue
		}
		ip := from.IP.String()
		var r kesifMesaj
		switch m.T {
		case "ARA":
			r = kesifMesaj{T: "WINFE", Ad: host, Eslesti: a.isAllowed(ip), Port: usbipPort, Ag: a.agOzet.Load().(string), Diskler: a.Disks()}
			if a.iscsi != nil {
				r.IscsiP = iscsiPort
			}
		case "ESLE":
			a.mu.Lock()
			switch {
			case a.fails[ip] >= 5:
				r = kesifMesaj{T: "ESLE_YANIT", Neden: "cok fazla yanlis deneme; hedefte uygulamayi yeniden baslatin"}
			case m.Kod == a.Code:
				a.allowed[ip] = true
				r = kesifMesaj{T: "ESLE_YANIT", Tamam: true}
			default:
				a.fails[ip]++
				r = kesifMesaj{T: "ESLE_YANIT", Neden: "kod yanlis"}
			}
			a.mu.Unlock()
			a.logf(fmt.Sprintf("eslestirme istegi %s: tamam=%v %s", ip, r.Tamam, r.Neden))
		default:
			continue
		}
		j, _ := json.Marshal(r)
		a.udp.WriteToUDP(j, from)
	}
}

// ---------- inceleme PC'si tarafi ----------

type hedefBilgi struct {
	IP      string
	Ad      string
	Eslesti bool
	Port    int
	Ag      string
	IscsiP  int
	Diskler []diskBilgi
	Gorulme time.Time
}

type Kesif struct {
	mu      sync.Mutex
	hedef   map[string]*hedefBilgi
	gorulen map[string]bool // bir kez yanit vermis hedefler; listeden dusse de tekil sorgu almaya devam eder
	istat   map[string]*kesifIstat
	conns   []*net.UDPConn
	yanitCh chan kesifMesaj
}

// startKesif her yerel arayuzden 2 sn'de bir yayin yapar ve yanitlari toplar.
// Giden yayina gelen tekil yanit oldugu icin inceleme PC'sinde guvenlik duvari kurali gerekmez.
func startKesif() *Kesif {
	k := &Kesif{hedef: map[string]*hedefBilgi{}, gorulen: map[string]bool{}, istat: map[string]*kesifIstat{}, yanitCh: make(chan kesifMesaj, 4)}
	go func() {
		known := map[string]bool{}
		ara, _ := json.Marshal(kesifMesaj{T: "ARA"})
		for {
			for _, ia := range localIPv4() {
				key := ia.IP.String()
				if !known[key] {
					c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ia.IP})
					if err != nil {
						continue
					}
					known[key] = true
					k.mu.Lock()
					k.conns = append(k.conns, c)
					k.mu.Unlock()
					go k.oku(c)
				}
			}
			k.mu.Lock()
			conns := append([]*net.UDPConn(nil), k.conns...)
			gorulen := map[string]bool{}
			for ip := range k.gorulen {
				gorulen[ip] = true
			}
			k.mu.Unlock()
			komsular := komsuIPv4()
			for _, c := range conns {
				la := c.LocalAddr().(*net.UDPAddr)
				for _, ia := range localIPv4() {
					if ia.IP.Equal(la.IP) {
						c.WriteToUDP(ara, &net.UDPAddr{IP: ia.Broadcast, Port: kesifPort})
						// Yayin Wi-Fi'de hedefe ulasmayabilir: komsulara ve bilinen hedeflere tekil sorgu da gider.
						for _, ip := range tekilHedefler(ia, komsular, gorulen) {
							c.WriteToUDP(ara, &net.UDPAddr{IP: ip, Port: kesifPort})
						}
					}
				}
			}
			time.Sleep(2 * time.Second)
		}
	}()
	return k
}

func (k *Kesif) oku(c *net.UDPConn) {
	buf := make([]byte, 65535)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			return
		}
		var m kesifMesaj
		if json.Unmarshal(buf[:n], &m) != nil {
			continue
		}
		switch m.T {
		case "WINFE":
			k.mu.Lock()
			if m.Port == 0 {
				m.Port = 3240
			}
			k.gorulen[from.IP.String()] = true
			st := k.istat[from.IP.String()]
			if st == nil {
				st = &kesifIstat{}
				k.istat[from.IP.String()] = st
			} else if ara := time.Since(st.Son); ara > kesifKesintiEsik {
				st.Kesinti++
				if ara > st.EnUzun {
					st.EnUzun = ara
				}
			}
			st.Son = time.Now()
			k.hedef[from.IP.String()] = &hedefBilgi{from.IP.String(), m.Ad, m.Eslesti, m.Port, m.Ag, m.IscsiP, m.Diskler, time.Now()}
			k.mu.Unlock()
		case "ESLE_YANIT":
			select {
			case k.yanitCh <- m:
			default:
			}
		}
	}
}

// kesifIstat bir hedefin kesif yanitlarinin surekliligi. Kesinti, iki yanit arasi kesifKesintiEsik'ten uzun
// suren sessizliktir (kesif 2 sn'de bir sorar); ag baglantisinin koptugunu degil, yanitin gelmedigini gosterir.
type kesifIstat struct {
	Son     time.Time
	Kesinti int
	EnUzun  time.Duration
}

const kesifKesintiEsik = 7 * time.Second

// Istat ip icin kesif surekliligini dondurur (hic yanit yoksa ok=false).
func (k *Kesif) Istat(ip string) (kesifIstat, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if st := k.istat[ip]; st != nil {
		return *st, true
	}
	return kesifIstat{}, false
}

// Hedefler son 8 sn icinde yanit vermis hedefleri IP sirasiyla dondurur.
func (k *Kesif) Hedefler() []hedefBilgi {
	k.mu.Lock()
	defer k.mu.Unlock()
	var hs []hedefBilgi
	for ip, h := range k.hedef {
		if time.Since(h.Gorulme) > 8*time.Second {
			delete(k.hedef, ip)
			continue
		}
		hs = append(hs, *h)
	}
	for i := 1; i < len(hs); i++ {
		for j := i; j > 0 && hs[j].IP < hs[j-1].IP; j-- {
			hs[j], hs[j-1] = hs[j-1], hs[j]
		}
	}
	return hs
}

func (k *Kesif) Esle(ip, kod string) error {
	for len(k.yanitCh) > 0 {
		<-k.yanitCh
	}
	j, _ := json.Marshal(kesifMesaj{T: "ESLE", Kod: kod})
	k.mu.Lock()
	conns := append([]*net.UDPConn(nil), k.conns...)
	k.mu.Unlock()
	for _, c := range conns {
		c.WriteToUDP(j, &net.UDPAddr{IP: net.ParseIP(ip), Port: kesifPort})
	}
	select {
	case m := <-k.yanitCh:
		if m.Tamam {
			return nil
		}
		return fmt.Errorf("%s", m.Neden)
	case <-time.After(4 * time.Second):
		return fmt.Errorf("hedeften yanit gelmedi")
	}
}

// ---------- usbip.exe (usbip-win2) sarmalayicisi ----------

var usbipExe string

// hedefImaj: -hedef ile birlikte -image verilirse (deneme) sunulacak imaj.
var hedefImaj string

func findUsbip(flagPath string) string {
	cands := []string{flagPath}
	if p, err := exec.LookPath("usbip.exe"); err == nil {
		cands = append(cands, p)
	}
	cands = append(cands, `C:\Program Files\USBip\usbip.exe`)
	for _, c := range cands {
		if c != "" {
			if _, err := os.Stat(c); err == nil {
				return c
			}
		}
	}
	return ""
}

var portRe = regexp.MustCompile(`(?s)Port (\d+):.*?usbip://([0-9.]+):\d+/(\S+)`)

// usbipPorts: bagli aygitlar, anahtar "ip/busid" -> port numarasi.
func usbipPorts() map[string]string {
	res := map[string]string{}
	if usbipExe == "" {
		return res
	}
	out, _ := run(usbipExe, "port")
	for _, blk := range strings.Split(out, "Port ")[1:] {
		if m := portRe.FindStringSubmatch("Port " + blk); m != nil {
			res[m[2]+"/"+m[3]] = m[1]
		}
	}
	return res
}

func usbipAttach(ip string, port int, busid string) (string, error) {
	out, err := run(usbipExe, "--tcp-port", fmt.Sprint(port), "attach", "-r", ip, "-b", busid, "--once")
	return lastLine(out), err
}

func usbipDetach(port string) (string, error) {
	out, err := run(usbipExe, "detach", "-p", port)
	return lastLine(out), err
}

var kalanPortRe = regexp.MustCompile(`^(\d+):`)

// usbipKalanPortlar: bu PC'de bagli duran, bu programin sundugu (1209:0001) USB/IP aygitlarinin portlari.
// Hedef gorunmese de (Wi-Fi koptu, hedef kapandi) calisir.
func usbipKalanPortlar() []string {
	var res []string
	if usbipExe == "" {
		return res
	}
	out, _ := run(usbipExe, "port")
	for _, blk := range strings.Split(out, "Port ")[1:] {
		if m := kalanPortRe.FindStringSubmatch(blk); m != nil && strings.Contains(blk, "(1209:0001)") {
			res = append(res, m[1])
		}
	}
	return res
}

// iscsiKalanSayisi: bu PC'deki WinFE iSCSI oturumlarinin sayisi (yonetici istemez).
func iscsiKalanSayisi() int {
	out, _ := run("powershell.exe", "-NoProfile", "-Command",
		`@(Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object { $_.TargetNodeAddress -like 'iqn.2026-11.net.winfe:*' } | Select-Object -ExpandProperty TargetNodeAddress -Unique).Count`)
	n := 0
	fmt.Sscan(lastLine(out), &n)
	return n
}

// iscsiKalanlariAyir: hedefe ulasilsin ulasilmasin bu PC'deki butun WinFE iSCSI oturumlarini kapatir.
func iscsiKalanlariAyir() string {
	return yoneticiPS(iscsiAyirOn + `$ad = @(Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object { $_.TargetNodeAddress -like 'iqn.2026-11.net.winfe:*' } | Select-Object -ExpandProperty TargetNodeAddress -Unique)
 $r = AyirHepsi $ad
 $not = ''
 foreach ($a in $r.kalan) { $not += ' [AYRILAMADI ' + $a + ': ' + $r.son[$a] + ']' }
 if ($r.kesilen.Count -gt 0) { $not += ' (canli baglanti bu PC den kesildi: ' + $r.uclar + ')' }
 $(if ($r.kalan.Count -eq 0) { 'TAMAM ' } else { 'HATA ' }) + ($ad.Count - $r.kalan.Count) + '/' + $ad.Count + ' oturum ayrildi' + $not`)
}

// kesKuralAdi: Ayir sirasinda bu PC'nin guvenlik duvarina eklenen gecici giden-engel kuralinin adi.
const kesKuralAdi = "WinFE-Ayir-gecici"

// iscsiAyirOn: Ayir betiklerinin ortak basi (PowerShell). "AyirHepsi <iqn listesi>" oturumlari kapatir ve sonucu
// oturum listesinden dogrular (cmdlet'in hata vermesi/vermemesi tek basina olcut degildir: kopuk oturumda
// "Invalid Session Id" verip kapatir). HopeBK'de olculenler (05.12.2026):
//   - Windows diski "kullanimda" sayarken oturumu kapatmaz ("device ... is currently being used"); acik dosyayi
//     kapatmak, birimi zorla birakmak (FSCTL_DISMOUNT_VOLUME) ve diski cevrimdisi yapmak bunu DEGISTIRMEDI,
//     ustelik cevrimdisi durumu sonraki baglantiya tasindi. Bu yuzden bunlar yapilmaz.
//   - Baglanti kopunca disk aygiti MaxRequestHoldTime (60 sn) sonra sistemden duser; oturum ancak o zaman kapanir.
//
// Bu yuzden duz ayirma reddedilirse baglanti BU PC'DEN kesilir: hedefin iSCSI adres:portuna giden gecici bir
// guvenlik duvari engeli eklenir, aygitin dusmesi beklenir, oturum kapatilir, kural silinir. Hedefe hicbir sey
// gonderilmez. Gercek hedefte olculdu (05.12.2026, 4 baglantili oturum): kuraldan 2 sn sonra baglanti ve disk
// dustu, +3 sn'de oturum kapandi. Adresler iscsicli SessionList'ten okunur (Get-IscsiConnection bu oturumda bos dondu).
// Betikte cift tirnak ve ters tirnak yoktur (Go ham dizgisi + -Command kacisi).
const iscsiAyirOn = `$bitis = (Get-Date).AddSeconds(105)
 function OturumVar($a) { [bool](Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object TargetNodeAddress -eq $a) }
 function Dene($a, $son) { try { Disconnect-IscsiTarget -NodeAddress $a -Confirm:$false -ErrorAction Stop } catch { $son[$a] = $_.Exception.Message } }
 function AyirHepsi($ad, $ek) {
  $son = @{}; $kesilen = @(); $uclar = @{}
  foreach ($a in $ad) { if (OturumVar $a) { Dene $a $son } }
  $kalan = @($ad | Where-Object { OturumVar $_ })
  if ($kalan.Count -gt 0) {
   try {
    $kesilen = @($kalan | Where-Object { $a = $_; @(Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object { $_.TargetNodeAddress -eq $a -and $_.IsConnected }).Count -gt 0 })
    if ($kesilen.Count -gt 0) {
     if ($ek) { $uclar[$ek] = 1 }
     foreach ($blk in ((& iscsicli.exe SessionList | Out-String) -split 'Session Id')) {
      if (@($kesilen | Where-Object { $blk.Contains($_) }).Count -gt 0) {
       foreach ($m in [regex]::Matches($blk, 'Target Portal\s*:\s*([0-9.]+)/(\d+)')) { $uclar[$m.Groups[1].Value + ' ' + $m.Groups[2].Value] = 1 }
      }
     }
    }
    foreach ($u in $uclar.Keys) {
     $ip, $pt = $u.Split(' ')
     & netsh.exe advfirewall firewall add rule name=WinFE-Ayir-gecici dir=out action=block protocol=TCP remoteip=$ip remoteport=$pt | Out-Null
    }
    while ((Get-Date) -lt $bitis -and $kalan.Count -gt 0) {
     Start-Sleep 3
     foreach ($a in $kalan) { Dene $a $son }
     $kalan = @($kalan | Where-Object { OturumVar $_ })
    }
   } finally { if ($uclar.Count -gt 0) { & netsh.exe advfirewall firewall delete rule name=WinFE-Ayir-gecici | Out-Null } }
  }
  return @{ kalan = $kalan; son = $son; kesilen = $kesilen; uclar = (@($uclar.Keys) -join ', ').Replace(' ', ':').Replace(',:', ', ') }
 }
 `

// ayirIpucu: Ayir sonucu "kullanimda" hatasiysa kullaniciya ne yapacagini soyler; degilse bos doner.
func ayirIpucu(sonuc string) string {
	if !strings.Contains(sonuc, "being used") && !strings.Contains(sonuc, "kullan") {
		return ""
	}
	// Olculen (05.12.2026): acik dosya kapatildiktan 37 sn sonra bile Windows oturumu kapatmadi; baglanti
	// kesilince 68 sn'de kapandi. Bu yuzden once olculen yol soylenir.
	return "Windows bu diski \"kullanımda\" sayıyor ve bağlantı canlıyken ayırmıyor. Yapılacak: hedefteki " +
		"pencereyi kapatın (hedef zaten kopuksa gerek yok), 1 dakika bekleyin, \"Kalanları ayır\"a basın."
}

func boyutYaz(b int64) string {
	return fmt.Sprintf("%.1f GB", float64(b)/1e9)
}

// ---------- Windows iSCSI baslaticisi (yonetici yetkisi ister; UAC onayi acilir) ----------

const iscsiBaglantiSayisi = 4

// yoneticiPS bir PowerShell betigini yonetici olarak calistirir, bitmesini bekler ve yazdigi sonuc satirini dondurur.
func yoneticiPS(betik string) string {
	f, err := os.CreateTemp("", "winfe-iscsi-*.txt")
	if err != nil {
		return "HATA " + err.Error()
	}
	sonuc := f.Name()
	f.Close()
	defer os.Remove(sonuc)
	tam := "& { " + betik + " } *> '" + sonuc + "'"
	if err := runElevated("powershell.exe", `-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -Command "`+strings.ReplaceAll(tam, `"`, `\"`)+`"`); err != nil {
		return "HATA " + err.Error()
	}
	b, _ := os.ReadFile(sonuc)
	// PowerShell 5.1 "*>" ile UTF-16 yazar
	s := string(b)
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
		s = string(utf16Decode(u))
	}
	return lastLine(strings.TrimSpace(s))
}

func iscsiBagla(ip string, port int, iqn string) string {
	return yoneticiPS(fmt.Sprintf(`$ErrorActionPreference='Stop'; try {
 if ((Get-Service MSiSCSI).Status -ne 'Running') { Start-Service MSiSCSI }
 & netsh.exe advfirewall firewall delete rule name=WinFE-Ayir-gecici | Out-Null
 Get-IscsiSession -ErrorAction SilentlyContinue | Where-Object { $_.TargetNodeAddress -like 'iqn.2026-11.net.winfe:*' -and -not $_.IsConnected } | ForEach-Object { Disconnect-IscsiTarget -NodeAddress $_.TargetNodeAddress -Confirm:$false -ErrorAction SilentlyContinue }
 if (-not (Get-IscsiTargetPortal | Where-Object { $_.TargetPortalAddress -eq '%[1]s' -and $_.TargetPortalPortNumber -eq %[2]d })) { New-IscsiTargetPortal -TargetPortalAddress '%[1]s' -TargetPortalPortNumber %[2]d -ErrorAction Stop | Out-Null } else { Update-IscsiTargetPortal -TargetPortalAddress '%[1]s' -TargetPortalPortNumber %[2]d -ErrorAction Stop }
 $s = Connect-IscsiTarget -NodeAddress '%[3]s' -TargetPortalAddress '%[1]s' -TargetPortalPortNumber %[2]d -ErrorAction Stop
 for ($i = 1; $i -lt %[4]d; $i++) { & iscsicli.exe AddConnection $s.SessionIdentifier 'ROOT\ISCSIPRT\0000_0' '*' '%[1]s' %[2]d '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' '*' | Out-Null }
 Start-Sleep 4
 $d = $s | Get-Disk
 'TAMAM baglanti=' + (Get-IscsiSession | Where-Object SessionIdentifier -eq $s.SessionIdentifier).NumberOfConnections + ' disk=' + ($d.Number -join ',') + ' saltokunur=' + ($d.IsReadOnly -join ',')
} catch { 'HATA ' + $_.Exception.Message }`, ip, port, iqn, iscsiBaglantiSayisi))
}

func iscsiAyir(ip string, port int, iqn string) string {
	return yoneticiPS(iscsiAyirOn + fmt.Sprintf(`try {
 $r = AyirHepsi @('%[3]s') '%[1]s %[2]d'
 if (-not (Get-IscsiSession -ErrorAction SilentlyContinue)) { & iscsicli.exe RemoveTargetPortal '%[1]s' %[2]d | Out-Null }
 if ($r.kalan.Count -gt 0) { throw ($r.son['%[3]s'] + $(if ($r.uclar) { ' [baglanti kesme denendi: ' + $r.uclar + ']' } else { '' })) }
 'TAMAM ayrildi' + $(if ($r.kesilen.Count -gt 0) { ' (disk kullanimdaydi: baglanti bu PC den kesildi [' + $r.uclar + '], acik dosyalar kapandi)' } else { '' })
} catch { 'HATA ' + $_.Exception.Message }`, ip, port, iqn))
}
