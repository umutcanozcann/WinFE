package main

import (
	"net"
	"syscall"
	"unsafe"
)

// komsuIPv4 Windows'un IPv4 komsu (ARP) tablosundaki adresleri dondurur (gecersiz satirlar haric).
// Kesif yayini Wi-Fi'de hedefe ulasmayabildigi icin (olcum 05.12.2026: 2 sn aralikli yayin 1/20,
// tekil sorgu 20/20 yanit) kesif bu adreslere tekil sorgu da gonderir.
func komsuIPv4() []net.IP {
	proc := syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetIpNetTable")
	var boyut uint32
	proc.Call(0, uintptr(unsafe.Pointer(&boyut)), 0)
	if boyut < 4 {
		return nil
	}
	boyut += 24 * 16 // iki cagri arasinda eklenen satirlar icin pay
	buf := make([]byte, boyut)
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&boyut)), 0); r != 0 {
		return nil
	}
	// MIB_IPNETTABLE: DWORD adet; MIB_IPNETROW[adet] (dwIndex, dwPhysAddrLen, bPhysAddr[8], dwAddr, dwType = 24 bayt)
	adet := int(*(*uint32)(unsafe.Pointer(&buf[0])))
	var res []net.IP
	for i := 0; i < adet; i++ {
		o := 4 + i*24
		if o+24 > len(buf) {
			break
		}
		if tur := *(*uint32)(unsafe.Pointer(&buf[o+20])); tur == 2 { // MIB_IPNET_TYPE_INVALID
			continue
		}
		res = append(res, net.IPv4(buf[o+16], buf[o+17], buf[o+18], buf[o+19]).To4())
	}
	return res
}

// tekilHedefler ia arayuzunun alt agindaki komsulari ve daha once yanit vermis hedefleri dondurur
// (arayuzun kendi adresi, yayin adresi ve alt ag disi adresler haric; en cok 64 adres).
func tekilHedefler(ia ifAddr, komsular []net.IP, gorulen map[string]bool) []net.IP {
	const enCok = 64
	var res []net.IP
	eklendi := map[string]bool{}
	ekle := func(ip net.IP) {
		ip = ip.To4()
		if ip == nil || len(res) >= enCok || ip.Equal(ia.IP) || ip.Equal(ia.Broadcast) || eklendi[ip.String()] {
			return
		}
		for i := range ip {
			if ip[i]&ia.Mask[i] != ia.IP[i]&ia.Mask[i] {
				return
			}
		}
		eklendi[ip.String()] = true
		res = append(res, ip)
	}
	for s := range gorulen { // once bilinen hedefler
		ekle(net.ParseIP(s))
	}
	for _, ip := range komsular {
		ekle(ip)
	}
	return res
}
