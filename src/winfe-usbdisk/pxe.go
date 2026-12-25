package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// PXE sunucusu (inceleme PC'si): hedefi flash olmadan, kablo uzerinden WinFE ile acar.
//
//	winfe-usbdisk.exe -pxe 192.168.123.1 [-pxe-kok <medya klasoru>]
//
// Yalniz verilen adrese sahip AYRI bir Ethernet adaptorunde calisir (ornegin USB Ethernet, sabit IP); bu PC'nin
// internete cikan adaptorunde calismayi reddeder. DHCP yanitinda ag gecidi ve DNS verilmez: hedef (delil) bu
// agdan internete cikamaz. Acilis zinciri Microsoft'un kendi imzali dosyalaridir (bootx64.efi -> BCD -> boot.sdi +
// boot.wim, hepsi TFTP), bu yuzden hedefte Secure Boot acik kalabilir. Dosyalar medya klasorunden (flash ile ayni
// agac) salt okunur sunulur.

const (
	pxeHavuzIlk, pxeHavuzSon = 50, 150
	pxeKiraSn                = 3600
)

type pxeSunucu struct {
	ip   net.IP // sunucunun (adaptorun) IPv4 adresi
	mask net.IPMask
	kok  string
	ek   string // BIOS/CSM acilis dosyalari (pxeboot.n12, bootmgr.exe); medya klasorunun yanindaki "pxe"
	logf func(string)

	mu      sync.Mutex
	kira    map[string]net.IP // MAC -> adres
	mimari  map[string]uint16 // istemci IP -> DHCP secenek 93 (0 BIOS, 7/9 x64 UEFI)
	biosVar bool
	dhcp    *net.UDPConn
	tftp    *net.UDPConn
}

// Durdur sunucuyu kapatir (suren TFTP aktarimlari zaman asimiyla biter).
func (s *pxeSunucu) Durdur() {
	s.dhcp.Close()
	s.tftp.Close()
	s.logf("PXE durduruldu: " + s.ip.String())
}

// pxeAday: PXE sunucusunun kurulabilecegi bir adaptor. IP bos ise adaptorun sabit adresi yoktur (Windows 169.254
// vermistir); pxeAdresVer ile sabit adres verilir.
type pxeAday struct {
	Ad string // adaptor adi ("Ethernet 3")
	IP string
	No int // arayuz numarasi
}

func (a pxeAday) Etiket() string {
	if a.IP == "" {
		return "adres yok   " + a.Ad + "   (" + pxeVarsayilanAdres + " verilir)"
	}
	return a.IP + "   " + a.Ad
}

const pxeVarsayilanAdres = "192.168.123.1"

// pxeAdaylar: internete cikan adaptor, geri dongu, Hyper-V'nin kendi ic aglari (Default Switch, WSL: kendi DHCP'leri
// var) ve tunel/kablosuz/Bluetooth arayuzleri disindaki acik adaptorler. Sabit adresi olanlar once gelir.
func pxeAdaylar() []pxeAday {
	varsayilan, _ := varsayilanRotaArayuzu()
	var adresli, adressiz []pxeAday
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || uint32(i.Index) == varsayilan ||
			strings.Contains(i.Name, "Default Switch") || strings.Contains(i.Name, "WSL") {
			continue
		}
		bulundu := false
		adr, _ := i.Addrs()
		for _, a := range adr {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() || len(n.Mask) != 4 || n.Mask[3] != 0 {
				continue
			}
			bulundu = true
			adresli = append(adresli, pxeAday{Ad: i.Name, IP: n.IP.To4().String(), No: i.Index})
		}
		ad := strings.ToLower(i.Name)
		sanal := false
		for _, k := range []string{"tailscale", "bluetooth", "local area connection*", "tap", "wi-fi", "wifi", "vethernet", "vpn", "wireguard"} {
			sanal = sanal || strings.Contains(ad, k)
		}
		if !bulundu && !sanal && len(i.HardwareAddr) == 6 {
			adressiz = append(adressiz, pxeAday{Ad: i.Name, No: i.Index})
		}
	}
	return append(adresli, adressiz...)
}

// pxeAdresVer adaptore sabit adres verir (yonetici ister): DHCP kapatilir, eski IPv4 adresleri silinir,
// 192.168.123.1/24 atanir; ag gecidi ve DNS verilmez. Bu PC'nin ag ayarinda KALICI bir degisikliktir.
func pxeAdresVer(a pxeAday) (string, error) {
	r := yoneticiPS(fmt.Sprintf(`$ErrorActionPreference='Stop'; try {
 Set-NetIPInterface -InterfaceIndex %[1]d -AddressFamily IPv4 -Dhcp Disabled
 Get-NetIPAddress -InterfaceIndex %[1]d -AddressFamily IPv4 -ErrorAction SilentlyContinue | Remove-NetIPAddress -Confirm:$false -ErrorAction SilentlyContinue
 Get-NetRoute -InterfaceIndex %[1]d -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue | Remove-NetRoute -Confirm:$false -ErrorAction SilentlyContinue
 New-NetIPAddress -InterfaceIndex %[1]d -IPAddress '%[2]s' -PrefixLength 24 | Out-Null
 Set-DnsClientServerAddress -InterfaceIndex %[1]d -ResetServerAddresses
 'TAMAM'
} catch { 'HATA ' + $_.Exception.Message }`, a.No, pxeVarsayilanAdres))
	if !strings.HasPrefix(lastLine(r), "TAMAM") {
		return "", errors.New(strings.TrimSpace(r))
	}
	for i := 0; i < 40; i++ { // adres kullanilabilir olana kadar (cift adres denetimi birkac saniye surer)
		if ifc, err := net.InterfaceByIndex(a.No); err == nil {
			adr, _ := ifc.Addrs()
			for _, x := range adr {
				if n, ok := x.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.To4().String() == pxeVarsayilanAdres {
					// Adres listede gorunse de cift adres denetimi bitene kadar baglanilamaz (olculdu 24.12.2026:
					// "requested address is not valid in its context"); gercekten baglanilabilene kadar beklenir.
					for j := 0; j < 60; j++ {
						if c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(pxeVarsayilanAdres)}); err == nil {
							c.Close()
							return pxeVarsayilanAdres, nil
						}
						time.Sleep(250 * time.Millisecond)
					}
					return "", errors.New("adres verildi ama 15 sn icinde kullanilabilir olmadi")
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return "", errors.New("adres verildi ama adaptorde gorunmedi")
}

// pxeBaslat sunucuyu kurar ve sonsuza dek calistirir (komut satiri; hata olursa doner).
func pxeBaslat(adres, kok string, zorla bool, logf func(string)) error {
	if _, err := pxeKur(adres, kok, zorla, logf); err != nil {
		return err
	}
	select {}
}

// pxeKur sunucuyu kurar ve arka planda calistirir; Durdur ile kapatilir.
func pxeKur(adres, kok string, zorla bool, logf func(string)) (*pxeSunucu, error) {
	ip := net.ParseIP(adres).To4()
	if ip == nil {
		return nil, fmt.Errorf("gecersiz IPv4 adresi: %q", adres)
	}
	var mask net.IPMask
	arayuzNo := 0
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		adr, _ := i.Addrs()
		for _, a := range adr {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.To4().Equal(ip) {
				mask, arayuzNo = n.Mask, i.Index
			}
		}
	}
	if arayuzNo == 0 {
		return nil, fmt.Errorf("%s bu bilgisayarin hicbir adaptorunde yok; once PXE adaptorune bu sabit adresi verin", adres)
	}
	if len(mask) != 4 || mask[3] != 0 {
		return nil, fmt.Errorf("%s adaptorunun ag maskesi /24 ya da daha genis olmali", adres)
	}
	// Internet adaptorunde DHCP yanitlamak ev/is agini bozar ve hedefi internete cikarir: reddedilir.
	if no, ok := varsayilanRotaArayuzu(); ok && no == uint32(arayuzNo) && !zorla {
		return nil, fmt.Errorf("%s bu bilgisayarin internete cikan adaptorunde; PXE yalniz ayri bir adaptorde calisir", adres)
	}
	for _, f := range []string{`EFI\Boot\bootx64.efi`, `EFI\Microsoft\Boot\BCD`, `Boot\boot.sdi`, `sources\boot.wim`} {
		if _, err := os.Stat(filepath.Join(kok, f)); err != nil {
			return nil, fmt.Errorf("medya klasorunde eksik: %s (%s)", f, kok)
		}
	}
	s := &pxeSunucu{ip: ip, mask: mask, kok: kok, logf: logf, kira: map[string]net.IP{}, mimari: map[string]uint16{}}
	s.ek = filepath.Join(filepath.Dir(kok), "pxe")
	_, e1 := os.Stat(filepath.Join(s.ek, "pxeboot.n12"))
	_, e2 := os.Stat(filepath.Join(s.ek, "bootmgr.exe"))
	s.biosVar = e1 == nil && e2 == nil
	dhcp, err := pxeDinle(ip, 67)
	if err != nil {
		return nil, fmt.Errorf("DHCP (UDP 67) dinlenemedi: %w", err)
	}
	tftp, err := pxeDinle(ip, 69)
	if err != nil {
		dhcp.Close()
		return nil, fmt.Errorf("TFTP (UDP 69) dinlenemedi: %w", err)
	}
	logf(fmt.Sprintf("PXE hazir: %s (arayuz %d), havuz .%d-.%d, medya %s", ip, arayuzNo, pxeHavuzIlk, pxeHavuzSon, kok))
	logf("ag gecidi ve DNS verilmez: hedef bu agdan internete cikamaz")
	if !s.biosVar {
		logf("not: " + s.ek + " icinde pxeboot.n12 ve bootmgr.exe yok; yalniz UEFI hedefler acilir (tools\\Pxe-Dosyalari-Cikar.ps1)")
	} else {
		logf("BIOS/CSM acilis dosyalari: " + s.ek)
	}
	s.dhcp, s.tftp = dhcp, tftp
	go s.tftpDongu(tftp)
	go s.dhcpDongu(dhcp)
	return s, nil
}

// pxeDinle: adresi yeniden kullanilabilir ve yayin gonderebilir bir UDP soketi (UDP 67'yi baska hizmetler de
// kendi adreslerinde tutar; yalniz bu adaptorun adresine baglanilir).
func pxeDinle(ip net.IP, port int) (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var e error
		c.Control(func(fd uintptr) {
			e = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
			if e == nil {
				e = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
			}
		})
		return e
	}}
	pc, err := lc.ListenPacket(nil, "udp4", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	return pc.(*net.UDPConn), nil
}

// varsayilanRotaArayuzu: internete giden (0.0.0.0/0) rotanin arayuz numarasi.
func varsayilanRotaArayuzu() (uint32, bool) {
	var no uint32
	hedef := uint32(8) | 8<<8 | 8<<16 | 8<<24 // 8.8.8.8 (ag bayt sirasi)
	r, _, _ := syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetBestInterface").Call(uintptr(hedef), uintptr(unsafe.Pointer(&no)))
	return no, r == 0 && no != 0
}

// ---------- DHCP ----------

func (s *pxeSunucu) adresVer(mac string) net.IP {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ip, ok := s.kira[mac]; ok {
		return ip
	}
	kullanilan := map[byte]bool{}
	for _, ip := range s.kira {
		kullanilan[ip[3]] = true
	}
	for son := pxeHavuzIlk; son <= pxeHavuzSon; son++ {
		if !kullanilan[byte(son)] {
			ip := net.IPv4(s.ip[0], s.ip[1], s.ip[2], byte(son)).To4()
			s.kira[mac] = ip
			return ip
		}
	}
	return nil
}

// dhcpSecenekler: secenek alanini (sihirli sayidan sonrasi) kod -> deger olarak ayristirir.
func dhcpSecenekler(b []byte) map[byte][]byte {
	m := map[byte][]byte{}
	for i := 0; i < len(b); {
		kod := b[i]
		if kod == 255 {
			break
		}
		if kod == 0 {
			i++
			continue
		}
		if i+1 >= len(b) || i+2+int(b[i+1]) > len(b) {
			break
		}
		m[kod] = b[i+2 : i+2+int(b[i+1])]
		i += 2 + int(b[i+1])
	}
	return m
}

// dhcpYanit istege (DISCOVER/REQUEST) verilecek yaniti kurar; yanit yoksa nil.
func (s *pxeSunucu) dhcpYanit(ist []byte) ([]byte, string) {
	if len(ist) < 240 || ist[0] != 1 || binary.BigEndian.Uint32(ist[236:240]) != 0x63825363 {
		return nil, ""
	}
	sec := dhcpSecenekler(ist[240:])
	tur := byte(0)
	if v := sec[53]; len(v) == 1 {
		tur = v[0]
	}
	if tur != 1 && tur != 3 { // DISCOVER, REQUEST
		return nil, ""
	}
	if v := sec[54]; tur == 3 && len(v) == 4 && !net.IP(v).Equal(s.ip) { // baska sunucuya yapilmis istek
		return nil, ""
	}
	mac := net.HardwareAddr(ist[28:34]).String()
	mimari := uint16(0xFFFF) // PXE istemcisi degil (ornegin acilmis WinPE)
	if v := sec[93]; len(v) >= 2 {
		mimari = binary.BigEndian.Uint16(v)
	}
	dosya := ""
	switch mimari {
	case 7, 9: // x64 UEFI
		dosya = `EFI\Boot\bootx64.efi`
	case 0: // BIOS
		if !s.biosVar {
			return nil, fmt.Sprintf("DHCP %s: BIOS/CSM PXE istegi; pxeboot.n12 olmadigi icin yanit verilmedi (hedefte UEFI ag acilisi secilmeli)", mac)
		}
		dosya = `pxeboot.n12`
	case 0xFFFF:
	default:
		return nil, fmt.Sprintf("DHCP %s: desteklenmeyen istemci mimarisi %d; yanit verilmedi", mac, mimari)
	}
	ip := s.adresVer(mac)
	if ip == nil {
		return nil, "DHCP: havuz doldu"
	}
	if mimari != 0xFFFF {
		s.mu.Lock()
		s.mimari[ip.String()] = mimari
		s.mu.Unlock()
	}
	y := make([]byte, 240, 400)
	y[0], y[1], y[2] = 2, ist[1], ist[2]
	copy(y[4:8], ist[4:8])     // xid
	copy(y[10:12], ist[10:12]) // bayraklar
	copy(y[16:20], ip)         // yiaddr
	copy(y[20:24], s.ip)       // siaddr: TFTP sunucusu
	copy(y[24:28], ist[24:28]) // giaddr
	copy(y[28:44], ist[28:44]) // chaddr
	copy(y[108:236], dosya)    // acilis dosyasi
	binary.BigEndian.PutUint32(y[236:240], 0x63825363)
	ek := func(kod byte, v []byte) { y = append(append(y, kod, byte(len(v))), v...) }
	yt := byte(2) // OFFER
	if tur == 3 {
		yt = 5 // ACK
	}
	ek(53, []byte{yt})
	ek(54, s.ip)
	var sure [4]byte
	binary.BigEndian.PutUint32(sure[:], pxeKiraSn)
	ek(51, sure[:])
	ek(1, s.mask)
	// Ag gecidi (3) ve DNS (6) BILEREK verilmez.
	if dosya != "" {
		ek(66, []byte(s.ip.String()))
		ek(67, []byte(dosya))
	}
	y = append(y, 255)
	ad := map[byte]string{1: "DISCOVER", 3: "REQUEST"}[tur]
	not := fmt.Sprintf("DHCP %s %s -> %s", ad, mac, ip)
	if dosya != "" {
		not += fmt.Sprintf(" (mimari %d, acilis dosyasi %s)", mimari, dosya)
	}
	return y, not
}

func (s *pxeSunucu) dhcpDongu(c *net.UDPConn) error {
	buf := make([]byte, 1500)
	yayin := &net.UDPAddr{IP: net.IPv4bcast, Port: 68}
	for {
		n, _, err := c.ReadFromUDP(buf)
		if err != nil {
			return err
		}
		y, not := s.dhcpYanit(buf[:n])
		if not != "" {
			s.logf(not)
		}
		if y != nil {
			if _, err := c.WriteToUDP(y, yayin); err != nil {
				s.logf("DHCP yaniti gonderilemedi: " + err.Error())
			}
		}
	}
}

// ---------- TFTP (yalniz okuma; blksize, tsize, windowsize) ----------

// tftpYol istenen adi medya klasorundeki dosyaya cevirir (buyuk/kucuk harf duyarsiz; klasor disina cikilamaz).
// UEFI istemci \Boot\BCD isterse UEFI yapilandirmasi (EFI\Microsoft\Boot\BCD) verilir.
func (s *pxeSunucu) tftpYol(ad, istemciIP string) (string, error) {
	ad = strings.Trim(strings.ReplaceAll(ad, "/", `\`), `\`)
	s.mu.Lock()
	m, var_ := s.mimari[istemciIP]
	s.mu.Unlock()
	if strings.EqualFold(ad, `Boot\BCD`) {
		uefi := !var_ || m == 7 || m == 9
		// Hizlandirilmis kopya (tools\Pxe-BCD-Hizli.ps1: TFTP blok/pencere ayarli) varsa o verilir; medyadaki BCD degismez.
		hizli := "BCD.bios"
		if uefi {
			hizli = "BCD.efi"
		}
		if st, err := os.Stat(filepath.Join(s.ek, hizli)); s.ek != "" && err == nil && !st.IsDir() {
			return filepath.Join(s.ek, hizli), nil
		}
		if uefi {
			ad = `EFI\Microsoft\Boot\BCD`
		}
	}
	yol := s.kok
	for _, p := range strings.Split(ad, `\`) {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, `:*?"<>|`) {
			return "", errors.New("gecersiz yol")
		}
		girdiler, err := os.ReadDir(yol)
		if err != nil {
			return "", err
		}
		bulundu := ""
		for _, g := range girdiler {
			if strings.EqualFold(g.Name(), p) {
				bulundu = g.Name()
				break
			}
		}
		if bulundu == "" {
			return s.ekYol(ad)
		}
		yol = filepath.Join(yol, bulundu)
	}
	if st, err := os.Stat(yol); err != nil || st.IsDir() {
		return s.ekYol(ad)
	}
	return yol, nil
}

// ekYol: medyada olmayan dosya, ek klasorde yalniz dosya adiyla aranir (pxeboot.n12 bootmgr.exe'yi kendi
// klasorunden ya da kokten isteyebilir).
func (s *pxeSunucu) ekYol(ad string) (string, error) {
	if s.ek == "" {
		return "", os.ErrNotExist
	}
	taban := ad[strings.LastIndex(ad, `\`)+1:]
	girdiler, err := os.ReadDir(s.ek)
	if err != nil {
		return "", os.ErrNotExist
	}
	for _, g := range girdiler {
		if !g.IsDir() && strings.EqualFold(g.Name(), taban) {
			return filepath.Join(s.ek, g.Name()), nil
		}
	}
	return "", os.ErrNotExist
}

func (s *pxeSunucu) tftpDongu(c *net.UDPConn) {
	buf := make([]byte, 1500)
	for {
		n, kim, err := c.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n < 4 || binary.BigEndian.Uint16(buf) != 1 { // yalniz RRQ
			continue
		}
		alan := strings.Split(string(buf[2:n]), "\x00")
		if len(alan) < 2 {
			continue
		}
		sec := map[string]string{}
		for i := 2; i+1 < len(alan); i += 2 {
			sec[strings.ToLower(alan[i])] = alan[i+1]
		}
		go s.tftpGonder(kim, alan[0], sec)
	}
}

func tftpHata(c *net.UDPConn, kim *net.UDPAddr, kod uint16, ileti string) {
	p := append([]byte{0, 5, byte(kod >> 8), byte(kod)}, ileti...)
	c.WriteToUDP(append(p, 0), kim)
}

func (s *pxeSunucu) tftpGonder(kim *net.UDPAddr, ad string, sec map[string]string) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: s.ip})
	if err != nil {
		return
	}
	defer c.Close()
	yol, err := s.tftpYol(ad, kim.IP.String())
	if err != nil {
		s.logf(fmt.Sprintf("TFTP %s: %s YOK", kim.IP, ad))
		tftpHata(c, kim, 1, "File not found")
		return
	}
	f, err := os.Open(yol)
	if err != nil {
		tftpHata(c, kim, 2, "Access violation")
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	boyut := st.Size()
	blok, pencere := 512, 1
	oack := []byte{0, 6}
	if v, ok := sec["blksize"]; ok {
		if n, e := strconv.Atoi(v); e == nil && n >= 8 {
			if n > 16384 {
				n = 16384
			}
			blok = n
			oack = append(append(append(oack, "blksize"...), 0), append([]byte(strconv.Itoa(n)), 0)...)
		}
	}
	if _, ok := sec["tsize"]; ok {
		oack = append(append(append(oack, "tsize"...), 0), append([]byte(strconv.FormatInt(boyut, 10)), 0)...)
	}
	if v, ok := sec["windowsize"]; ok {
		if n, e := strconv.Atoi(v); e == nil && n >= 1 {
			if n > 64 {
				n = 64
			}
			pencere = n
			oack = append(append(append(oack, "windowsize"...), 0), append([]byte(strconv.Itoa(n)), 0)...)
		}
	}
	// bekle: istemciden ACK okur; beklenen blok numaralarindan (16 bit) birine denk gelen en buyuk mutlak blogu dondurur.
	gelen := make([]byte, 64)
	bekle := func(taban, son int64) (int64, bool) {
		c.SetReadDeadline(time.Now().Add(time.Second))
		for {
			n, a, err := c.ReadFromUDP(gelen)
			if err != nil {
				return 0, false
			}
			if !a.IP.Equal(kim.IP) || a.Port != kim.Port || n < 4 {
				continue
			}
			switch binary.BigEndian.Uint16(gelen) {
			case 5: // istemci vazgecti
				return -1, true
			case 4:
				no := int64(binary.BigEndian.Uint16(gelen[2:]))
				for m := son; m >= taban-1 && m >= 0; m-- {
					if m&0xFFFF == no {
						return m, true
					}
				}
			}
		}
	}
	if len(oack) > 2 {
		tamam := false
		for d := 0; d < 6 && !tamam; d++ {
			c.WriteToUDP(oack, kim)
			if m, ok := bekle(1, 0); ok {
				if m < 0 {
					return
				}
				tamam = true
			}
		}
		if !tamam {
			s.logf(fmt.Sprintf("TFTP %s: %s secenek onayi gelmedi", kim.IP, ad))
			return
		}
	}
	toplamBlok := boyut/int64(blok) + 1 // son blok kisa (ya da bos) olur
	paket := make([]byte, 4+blok)
	t0 := time.Now()
	taban := int64(1) // onaylanmamis ilk blok
	deneme := 0
	gonder, tekrarlandi := true, false
	for taban <= toplamBlok {
		son := taban + int64(pencere) - 1
		if son > toplamBlok {
			son = toplamBlok
		}
		for b := taban; gonder && b <= son; b++ {
			n, _ := f.ReadAt(paket[4:], (b-1)*int64(blok))
			paket[0], paket[1] = 0, 3
			binary.BigEndian.PutUint16(paket[2:], uint16(b))
			c.WriteToUDP(paket[:4+n], kim)
		}
		m, ok := bekle(taban, son)
		switch {
		case ok && m < 0:
			s.logf(fmt.Sprintf("TFTP %s: %s istemci tarafindan kesildi", kim.IP, ad))
			return
		case ok && m >= taban:
			taban, deneme = m+1, 0
			gonder, tekrarlandi = true, false
		case ok: // eski bloga ACK (paket kaybi): pencere bir kez hemen yeniden gonderilir, yinelenen ACK'ler yutulur
			gonder, tekrarlandi = !tekrarlandi, true
		default:
			gonder, tekrarlandi = true, false
			if deneme++; deneme > 10 {
				s.logf(fmt.Sprintf("TFTP %s: %s zaman asimi (blok %d/%d)", kim.IP, ad, taban, toplamBlok))
				return
			}
		}
	}
	sure := time.Since(t0).Seconds()
	hiz := ""
	if sure > 0.5 {
		hiz = fmt.Sprintf(", %.1f MB/sn", float64(boyut)/1e6/sure)
	}
	s.logf(fmt.Sprintf("TFTP %s: %s gonderildi (%d bayt, blok %d, pencere %d, %.1f sn%s)", kim.IP, ad, boyut, blok, pencere, sure, hiz))
}
