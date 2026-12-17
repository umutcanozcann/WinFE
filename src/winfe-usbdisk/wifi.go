package main

import (
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Wi-Fi islemleri netsh uzerinden yapilir (WinPE'de en az bagimlilik).

type wifiNet struct {
	SSID    string
	Auth    string
	Signal  int
	BSSID   string // bos degilse bu erisim noktasina dogrudan baglanilir
	Band    string
	Channel string
}

func run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// usb2Kal: -usb2 verilirse adaptor surucunun varsayilan (USB 2.0) kipinde birakilir.
var usb2Kal bool

const netClassKey = `HKLM\SYSTEM\CurrentControlSet\Control\Class\{4d36e972-e325-11ce-bfc1-08002be10318}`

// usb3Kipi: Realtek surucusunun INF'i 8812BU icin ForcedUsbMode="1" (USB 2.0) yazar; bu, veri hizini
// ~30 MB/sn ile sinirlar. Deger "2" (USB 3.0) yapilir ve adaptor yeniden baslatilir.
// Degerlerin anlami kullanici raporlarina dayanir; surucu belgesi yoktur.
func usbKipi(deger string, logf func(string)) {
	out, _ := run("reg.exe", "query", netClassKey, "/s", "/v", "ForcedUsbMode")
	n := 0
	for _, line := range strings.Split(out, "\n") {
		key := strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToUpper(key), "HKEY_LOCAL_MACHINE") {
			continue
		}
		o, err := run("reg.exe", "add", key, "/v", "ForcedUsbMode", "/t", "REG_SZ", "/d", deger, "/f")
		logf(fmt.Sprintf("USB kipi: %s -> ForcedUsbMode=%s: %s (hata=%v)", key[strings.LastIndex(key, `\`)+1:], deger, lastLine(o), err))
		n++
	}
	if n == 0 {
		logf("USB 3.0 kipi: ForcedUsbMode degeri bulunamadi (adaptor takili degil ya da baska surucu); atlandi.")
		return
	}
	out, _ = run("pnputil.exe", "/enum-devices", "/connected", "/class", "Net")
	yeniden := 0
	for _, line := range strings.Split(out, "\n") {
		_, id, ok := strings.Cut(line, ":")
		id = strings.TrimSpace(id)
		if !ok || !strings.HasPrefix(strings.ToUpper(id), `USB\VID_0BDA`) {
			continue
		}
		o, err := run("pnputil.exe", "/restart-device", id)
		logf(fmt.Sprintf("adaptor yeniden baslatiliyor %s: %s (hata=%v)", id, lastLine(o), err))
		if err == nil {
			yeniden++
		}
	}
	if yeniden == 0 {
		logf("UYARI: adaptor yeniden baslatilamadi; USB 3.0 kipi icin adaptoru cikarip MAVI porta yeniden takin.")
		return
	}
	time.Sleep(6 * time.Second)
}

func isWinPE() bool {
	_, err := exec.LookPath("wpeutil.exe")
	return err == nil
}

func lastLine(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(l[len(l)-1])
}

// wifiPrepare: WinPE'de surucuyu drvload ile yukler, wlansvc'yi baslatir ve guvenlik duvarini kapatir
// (erisim denetimi uygulamanin kendi izin listesiyle yapilir). Normal Windows'ta hicbir sey yapmaz.
func wifiPrepare(logf func(string)) {
	if !isWinPE() {
		logf("WinPE degil: surucu yukleme, hizmet ve guvenlik duvari adimlari atlandi.")
		return
	}
	out, _ := run("wpeutil.exe", "InitializeNetwork")
	logf("wpeutil InitializeNetwork: " + lastLine(out))
	exe, _ := os.Executable()
	dir := filepath.Join(filepath.Dir(exe), "surucu")
	infs, _ := filepath.Glob(filepath.Join(dir, "*.inf"))
	if len(infs) == 0 {
		logf("UYARI: surucu klasorunde .inf yok: " + dir)
	}
	for _, inf := range infs {
		out, err := run("drvload.exe", inf)
		logf(fmt.Sprintf("drvload %s: %s (hata=%v)", filepath.Base(inf), lastLine(out), err))
	}
	// Dahili Wi-Fi, dokunmatik yuzey denetleyicisi vb.: takili aygita uyan gomulu surucu
	gomuluSuruculeriYukle(logf)
	if usb2Kal {
		usbKipi("1", logf) // geri donus: USB 2.0
	} else {
		usbKipi("2", logf) // USB 3.0
	}
	out, err := run("net.exe", "start", "wlansvc")
	logf(fmt.Sprintf("net start wlansvc: %s (hata=%v)", lastLine(out), err))
	out, err = run("wpeutil.exe", "DisableFirewall")
	logf(fmt.Sprintf("wpeutil DisableFirewall: %s (hata=%v)", lastLine(out), err))
}

// wifiScan her erisim noktasini (BSSID) ayri satir olarak dondurur: ayni ag adi 2,4 ve 5 GHz'te
// ayri cihazlardan yayinlanabilir ve hiz banda gore cok degisir.
func wifiScan() ([]wifiNet, error) {
	out, err := run("netsh.exe", "wlan", "show", "networks", "mode=bssid")
	if err != nil {
		return nil, fmt.Errorf("%s", lastLine(out))
	}
	return parseNetworks(out), nil
}

func parseNetworks(out string) []wifiNet {
	var nets []wifiNet
	var ssid, auth string
	var cur *wifiNet
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case strings.HasPrefix(k, "SSID "):
			ssid, auth, cur = v, "", nil
		case k == "Authentication":
			auth = v
		case strings.HasPrefix(k, "BSSID "):
			// deger "aa:bb:cc:dd:ee:ff" oldugu icin ilk ":" sonrasinin tamami alinir
			_, mac, _ := strings.Cut(strings.TrimSpace(line), ":")
			nets = append(nets, wifiNet{SSID: ssid, Auth: auth, BSSID: strings.TrimSpace(mac)})
			cur = &nets[len(nets)-1]
		case cur == nil:
		case k == "Signal":
			cur.Signal, _ = strconv.Atoi(strings.TrimSuffix(v, "%"))
		case k == "Band":
			cur.Band = v
		case k == "Channel":
			cur.Channel = strings.Fields(v + " ")[0]
		}
	}
	vis := nets[:0]
	for _, n := range nets {
		if n.SSID != "" {
			vis = append(vis, n)
		}
	}
	// once 5/6 GHz, sonra sinyal
	sort.SliceStable(vis, func(i, j int) bool {
		a, b := strings.HasPrefix(vis[i].Band, "2.4"), strings.HasPrefix(vis[j].Band, "2.4")
		if a != b {
			return !a
		}
		return vis[i].Signal > vis[j].Signal
	})
	return vis
}
func xmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace(s)
}

func wifiProfileXML(n wifiNet, pass string) string {
	auth, enc, key := "WPA2PSK", "AES", true
	switch a := strings.ToUpper(n.Auth); {
	case strings.Contains(a, "OPEN"):
		auth, enc, key = "open", "none", false
	case strings.Contains(a, "WPA3") && !strings.Contains(a, "WPA2"):
		auth = "WPA3SAE"
	}
	shared := ""
	if key {
		shared = "<sharedKey><keyType>passPhrase</keyType><protected>false</protected><keyMaterial>" + xmlEsc(pass) + "</keyMaterial></sharedKey>"
	}
	return `<?xml version="1.0"?><WLANProfile xmlns="http://www.microsoft.com/networking/WLAN/profile/v1">` +
		"<name>" + xmlEsc(n.SSID) + "</name><SSIDConfig><SSID><hex>" + strings.ToUpper(hex.EncodeToString([]byte(n.SSID))) +
		"</hex><name>" + xmlEsc(n.SSID) + "</name></SSID></SSIDConfig><connectionType>ESS</connectionType><connectionMode>manual</connectionMode>" +
		"<MSM><security><authEncryption><authentication>" + auth + "</authentication><encryption>" + enc +
		"</encryption><useOneX>false</useOneX></authEncryption>" + shared + "</security></MSM></WLANProfile>"
}

// wifiConnect profili gecici dosyaya yazar, ekler, baglanir ve dosyayi siler. Parola gunluge yazilmaz.
func wifiConnect(n wifiNet, pass string, logf func(string)) error {
	f, err := os.CreateTemp("", "wfp-*.xml")
	if err != nil {
		return err
	}
	path := f.Name()
	defer os.Remove(path)
	f.WriteString(wifiProfileXML(n, pass))
	f.Close()
	out, err := run("netsh.exe", "wlan", "add", "profile", "filename="+path, "user=all")
	logf("profil ekleme: " + lastLine(out))
	if err != nil {
		return fmt.Errorf("profil eklenemedi: %s", lastLine(out))
	}
	if n.BSSID != "" {
		if e := wlanConnectBSSID(n.SSID, n.BSSID); e == nil {
			logf("baglanma istegi: erisim noktasi " + n.BSSID + " (" + n.Band + ", kanal " + n.Channel + ")")
			return nil
		} else {
			logf("UYARI: erisim noktasi secilemedi (" + e.Error() + "); Windows kendi secimiyle baglanacak")
		}
	}
	out, err = run("netsh.exe", "wlan", "connect", "name="+n.SSID, "ssid="+n.SSID)
	logf("baglanma istegi: " + lastLine(out))
	if err != nil {
		return fmt.Errorf("baglanti istegi basarisiz: %s", lastLine(out))
	}
	return nil
}

// wifiStatus: baglanti durumu ve "5 GHz kanal 40, 866.7/866.7 Mbit/sn, sinyal 100%" bicimli ozet.
//
// Durum wlanapi.dll'den okunur, surec baslatilmaz. Eski surum 2 sn'de bir "netsh wlan show interfaces"
// calistiriyordu; canli hedefte (Windows 11 26100.7171) her cagri Sistem olay gunlugune bir
// Configuration-Change-Monitor kaydi yazdirdi (olcum 06.12.2026: saatte 1.800 kayit, dairesel gunluk).
// netsh'e yalniz WinPE'de ve API basarisizsa dusulur; canli hedefte hic calistirilmaz.
func wifiStatus() (state, ssid, ozet string) {
	if s, id, o, ok := wifiStatusAPI(); ok {
		return s, id, o
	}
	if !isWinPE() {
		return "", "", ""
	}
	return wifiStatusNetsh()
}

// wifiStatusAPI ilk kablosuz arayuzun baglanti durumunu WlanQueryInterface ile okur.
func wifiStatusAPI() (state, ssid, ozet string, ok bool) {
	api := syscall.NewLazyDLL("wlanapi.dll")
	if api.Load() != nil {
		return
	}
	var ver uint32
	var h uintptr
	if r, _, _ := api.NewProc("WlanOpenHandle").Call(2, 0, uintptr(unsafe.Pointer(&ver)), uintptr(unsafe.Pointer(&h))); r != 0 {
		return
	}
	defer api.NewProc("WlanCloseHandle").Call(h, 0)
	var list *struct {
		N, Index uint32
		GUID     [16]byte
	}
	if r, _, _ := api.NewProc("WlanEnumInterfaces").Call(h, 0, uintptr(unsafe.Pointer(&list))); r != 0 || list == nil {
		return
	}
	free := api.NewProc("WlanFreeMemory")
	defer free.Call(uintptr(unsafe.Pointer(list)))
	if list.N == 0 {
		return
	}
	ok = true
	sorgu := func(opcode uintptr) []byte {
		var boyut uint32
		var veri unsafe.Pointer
		r, _, _ := api.NewProc("WlanQueryInterface").Call(h, uintptr(unsafe.Pointer(&list.GUID)), opcode, 0,
			uintptr(unsafe.Pointer(&boyut)), uintptr(unsafe.Pointer(&veri)), 0)
		if r != 0 || veri == nil {
			return nil
		}
		defer free.Call(uintptr(veri))
		return append([]byte(nil), unsafe.Slice((*byte)(veri), boyut)...)
	}
	u32 := func(b []byte, o int) uint32 {
		return uint32(b[o]) | uint32(b[o+1])<<8 | uint32(b[o+2])<<16 | uint32(b[o+3])<<24
	}
	// WLAN_CONNECTION_ATTRIBUTES: isState(0) mode(4) profil WCHAR[256](8) | SSID uzunluk(520) SSID[32](524)
	// bssType(556) BSSID[6](560) phyType(568) phyIndex(572) sinyal(576) rx kbit/sn(580) tx kbit/sn(584)
	b := sorgu(7) // wlan_intf_opcode_current_connection
	if len(b) < 588 || u32(b, 0) != 1 {
		return "disconnected", "", "", true
	}
	n := int(u32(b, 520))
	if n > 32 {
		n = 32
	}
	ssid = string(b[524 : 524+n])
	bant, kanal := "", ""
	if k := sorgu(8); len(k) >= 4 { // wlan_intf_opcode_channel_number
		kn := u32(k, 0)
		kanal = strconv.Itoa(int(kn))
		if kn <= 14 {
			bant = "2.4 GHz"
		} else {
			bant = "5 GHz"
		}
	}
	mbit := func(kbit uint32) string { return strconv.FormatFloat(float64(kbit)/1000, 'f', 1, 64) }
	ozet = fmt.Sprintf("%s kanal %s, %s/%s Mbit/sn, sinyal %d%%", bant, kanal, mbit(u32(b, 580)), mbit(u32(b, 584)), u32(b, 576))
	return "connected", ssid, ozet, true
}

func wifiStatusNetsh() (state, ssid, ozet string) {
	out, _ := run("netsh.exe", "wlan", "show", "interfaces")
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	state, ssid = m["State"], m["SSID"]
	if state == "connected" {
		ozet = fmt.Sprintf("%s kanal %s, %s/%s Mbit/sn, sinyal %s", m["Band"], strings.Fields(m["Channel"] + " ")[0],
			m["Receive rate (Mbps)"], m["Transmit rate (Mbps)"], m["Signal"])
	}
	return
}

// wlanConnectBSSID: var olan profile, yalniz belirtilen erisim noktasi uzerinden baglanir (wlanapi.dll).
func wlanConnectBSSID(profile, bssid string) error {
	hw, err := net.ParseMAC(bssid)
	if err != nil || len(hw) != 6 {
		return fmt.Errorf("gecersiz BSSID %q", bssid)
	}
	api := syscall.NewLazyDLL("wlanapi.dll")
	if err := api.Load(); err != nil {
		return err
	}
	var ver uint32
	var h uintptr
	if r, _, _ := api.NewProc("WlanOpenHandle").Call(2, 0, uintptr(unsafe.Pointer(&ver)), uintptr(unsafe.Pointer(&h))); r != 0 {
		return fmt.Errorf("WlanOpenHandle hata %d", r)
	}
	defer api.NewProc("WlanCloseHandle").Call(h, 0)
	var list *struct {
		N, Index uint32
		GUID     [16]byte // ilk arayuzun GUID'i (WLAN_INTERFACE_INFO'nun ilk alani)
	}
	if r, _, _ := api.NewProc("WlanEnumInterfaces").Call(h, 0, uintptr(unsafe.Pointer(&list))); r != 0 {
		return fmt.Errorf("WlanEnumInterfaces hata %d", r)
	}
	defer api.NewProc("WlanFreeMemory").Call(uintptr(unsafe.Pointer(list)))
	if list.N == 0 {
		return fmt.Errorf("kablosuz arayuz yok")
	}
	type ssidT struct {
		Len  uint32
		SSID [32]byte
	}
	type bssListT struct {
		Type, Rev uint8
		Size      uint16
		Num, Tot  uint32
		BSSID     [6]byte
	}
	var s ssidT
	s.Len = uint32(copy(s.SSID[:], profile))
	bl := bssListT{Type: 0x80, Rev: 1, Num: 1, Tot: 1}
	bl.Size = uint16(unsafe.Sizeof(bl))
	copy(bl.BSSID[:], hw)
	p, _ := syscall.UTF16PtrFromString(profile)
	params := struct {
		Mode    uint32 // wlan_connection_mode_profile
		Profile *uint16
		SSID    *ssidT
		BSSList *bssListT
		BssType uint32 // dot11_BSS_type_infrastructure
		Flags   uint32
	}{0, p, &s, &bl, 1, 0}
	if r, _, _ := api.NewProc("WlanConnect").Call(h, uintptr(unsafe.Pointer(&list.GUID)), uintptr(unsafe.Pointer(&params)), 0); r != 0 {
		return fmt.Errorf("WlanConnect hata %d", r)
	}
	return nil
}

type ifAddr struct {
	IP, Broadcast net.IP
	Mask          net.IPMask
}

// localIPv4 yerel (loopback/link-local olmayan) IPv4 adreslerini ve yayin adreslerini dondurur.
func localIPv4() []ifAddr {
	var res []ifAddr
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := n.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || len(n.Mask) != 4 {
			continue
		}
		b := make(net.IP, 4)
		for i := range b {
			b[i] = ip[i] | ^n.Mask[i]
		}
		res = append(res, ifAddr{IP: ip, Broadcast: b, Mask: n.Mask})
	}
	return res
}
