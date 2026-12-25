package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func pxeDenemeSunucu(t *testing.T) (*pxeSunucu, *net.UDPAddr, []byte) {
	t.Helper()
	kok := t.TempDir()
	veri := make([]byte, 3*1432*70000/1000+777) // ~300 KB; blok sayisi kucuk bloklarda 65535'i asmaz, asagida ayri sinanir
	rand.Read(veri)
	for _, d := range []string{`sources`, `EFI\Microsoft\Boot`, `Boot`} {
		os.MkdirAll(filepath.Join(kok, d), 0o755)
	}
	os.WriteFile(filepath.Join(kok, `sources\boot.wim`), veri, 0o644)
	os.WriteFile(filepath.Join(kok, `EFI\Microsoft\Boot\BCD`), []byte("UEFI-BCD"), 0o644)
	os.WriteFile(filepath.Join(kok, `Boot\BCD`), []byte("BIOS-BCD"), 0o644)
	os.WriteFile(filepath.Join(kok, `Boot\tam.bin`), veri[:4*512], 0o644) // blok boyutunun tam kati: bos son blok
	s := &pxeSunucu{ip: net.IPv4(127, 0, 0, 1).To4(), mask: net.CIDRMask(24, 32), kok: kok, logf: func(m string) { t.Log(m) },
		kira: map[string]net.IP{}, mimari: map[string]uint16{}}
	s.ek = filepath.Join(filepath.Dir(kok), "pxe-"+filepath.Base(kok))
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: s.ip})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go s.tftpDongu(c)
	return s, c.LocalAddr().(*net.UDPAddr), veri
}

// tftpIndir: kucuk bir TFTP istemcisi (RRQ + secenekler). dusur > 0 ise o kadar veri paketini yok sayar
// (yeniden gonderimi sinamak icin).
func tftpIndir(t *testing.T, sunucu *net.UDPAddr, ad string, blok, pencere, dusur int) []byte {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rrq := append([]byte{0, 1}, ad...)
	rrq = append(append(rrq, 0), "octet\x00"...)
	if blok > 0 {
		rrq = append(rrq, fmt.Sprintf("blksize\x00%d\x00tsize\x000\x00", blok)...)
	} else {
		blok = 512
	}
	if pencere > 1 {
		rrq = append(rrq, fmt.Sprintf("windowsize\x00%d\x00", pencere)...)
	} else {
		pencere = 1
	}
	c.WriteToUDP(rrq, sunucu)
	var out bytes.Buffer
	buf := make([]byte, 70000)
	ack := func(a *net.UDPAddr, no uint16) { c.WriteToUDP([]byte{0, 4, byte(no >> 8), byte(no)}, a) }
	beklenen := uint16(1)
	pencerede := 0
	for {
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, a, err := c.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("%s: okuma: %v (alinan %d bayt)", ad, err, out.Len())
		}
		switch binary.BigEndian.Uint16(buf) {
		case 5:
			t.Fatalf("%s: sunucu hatasi: %s", ad, buf[4:n-1])
		case 6:
			ack(a, 0)
		case 3:
			no := binary.BigEndian.Uint16(buf[2:])
			if no != beklenen { // sira disi: son iyi blogu yeniden onayla
				ack(a, beklenen-1)
				pencerede = 0
				continue
			}
			if dusur > 0 {
				dusur--
				continue
			}
			out.Write(buf[4:n])
			beklenen++
			pencerede++
			son := n-4 < blok
			if pencerede == pencere || son {
				ack(a, no)
				pencerede = 0
			}
			if son {
				return out.Bytes()
			}
		}
	}
}

func TestPxeTftp(t *testing.T) {
	s, adr, veri := pxeDenemeSunucu(t)
	for _, d := range []struct{ blok, pencere, dusur int }{{0, 1, 0}, {1432, 1, 0}, {1456, 8, 0}, {16384, 4, 0}, {1432, 4, 3}} {
		if got := tftpIndir(t, adr, `\sources\boot.wim`, d.blok, d.pencere, d.dusur); !bytes.Equal(got, veri) {
			t.Fatalf("blok=%d pencere=%d dusur=%d: icerik farkli (%d / %d bayt)", d.blok, d.pencere, d.dusur, len(got), len(veri))
		}
	}
	if got := tftpIndir(t, adr, "boot/TAM.BIN", 0, 1, 0); !bytes.Equal(got, veri[:4*512]) {
		t.Fatalf("tam katli dosya: %d bayt", len(got))
	}
	// UEFI istemci (ya da mimarisi bilinmeyen) \Boot\BCD isteyince UEFI yapilandirmasini alir; BIOS istemci kendisininkini.
	if got := tftpIndir(t, adr, `\Boot\BCD`, 0, 1, 0); string(got) != "UEFI-BCD" {
		t.Fatalf("UEFI BCD: %q", got)
	}
	s.mu.Lock()
	s.mimari["127.0.0.1"] = 0
	s.mu.Unlock()
	if got := tftpIndir(t, adr, `\Boot\BCD`, 0, 1, 0); string(got) != "BIOS-BCD" {
		t.Fatalf("BIOS BCD: %q", got)
	}
	os.MkdirAll(s.ek, 0o755)
	os.WriteFile(filepath.Join(s.ek, "bootmgr.exe"), []byte("BOOTMGR"), 0o644)
	for _, ad := range []string{`bootmgr.exe`, `\Boot\bootmgr.exe`, `boot/x64/BOOTMGR.EXE`} {
		if got := tftpIndir(t, adr, ad, 0, 1, 0); string(got) != "BOOTMGR" {
			t.Fatalf("ek klasor %s: %q", ad, got)
		}
	}
	for _, kotu := range []string{`..\..\Windows\win.ini`, `C:\Windows\win.ini`, `sources\..\..\x`} {
		if _, err := s.tftpYol(kotu, "127.0.0.1"); err == nil {
			t.Fatalf("klasor disina cikildi: %s", kotu)
		}
	}
}

// 16 bitlik blok numarasinin sarmasi: 8 baytlik bloklarla 65535'ten cok blok.
func TestPxeTftpSarma(t *testing.T) {
	s, adr, _ := pxeDenemeSunucu(t)
	veri := make([]byte, 8*70000+3)
	rand.Read(veri)
	os.WriteFile(filepath.Join(s.kok, `Boot\uzun.bin`), veri, 0o644)
	if got := tftpIndir(t, adr, `Boot\uzun.bin`, 8, 16, 0); !bytes.Equal(got, veri) {
		t.Fatalf("sarma: icerik farkli (%d / %d bayt)", len(got), len(veri))
	}
}

func dhcpIstek(tur byte, mimari int) []byte {
	b := make([]byte, 240)
	b[0], b[1], b[2] = 1, 1, 6
	copy(b[4:8], []byte{1, 2, 3, 4})
	copy(b[28:34], []byte{0xAA, 0xBB, 0xCC, 0, 0, 1})
	binary.BigEndian.PutUint32(b[236:], 0x63825363)
	b = append(b, 53, 1, tur)
	if mimari >= 0 {
		b = append(b, 93, 2, byte(mimari>>8), byte(mimari))
	}
	return append(b, 255)
}

func TestPxeDhcp(t *testing.T) {
	s := &pxeSunucu{ip: net.IPv4(192, 168, 123, 1).To4(), mask: net.CIDRMask(24, 32), kira: map[string]net.IP{}, mimari: map[string]uint16{}}
	y, not := s.dhcpYanit(dhcpIstek(1, 7))
	if y == nil {
		t.Fatal("UEFI DISCOVER yanitsiz: " + not)
	}
	sec := dhcpSecenekler(y[240:])
	if !net.IP(y[16:20]).Equal(net.IPv4(192, 168, 123, 50)) || !net.IP(y[20:24]).Equal(s.ip) || sec[53][0] != 2 {
		t.Fatalf("OFFER yanlis: yiaddr=%v siaddr=%v tur=%v", net.IP(y[16:20]), net.IP(y[20:24]), sec[53])
	}
	if string(sec[67]) != `EFI\Boot\bootx64.efi` || string(bytes.TrimRight(y[108:236], "\x00")) != `EFI\Boot\bootx64.efi` {
		t.Fatalf("acilis dosyasi: %q", sec[67])
	}
	if _, var_ := sec[3]; var_ {
		t.Fatal("ag gecidi verildi")
	}
	if _, var_ := sec[6]; var_ {
		t.Fatal("DNS verildi")
	}
	// ayni MAC ayni adresi alir; REQUEST -> ACK; acilmis WinPE (secenek 93 yok) acilis dosyasi almaz
	y, _ = s.dhcpYanit(dhcpIstek(3, -1))
	sec = dhcpSecenekler(y[240:])
	if sec[53][0] != 5 || !net.IP(y[16:20]).Equal(net.IPv4(192, 168, 123, 50)) || sec[67] != nil {
		t.Fatalf("ACK yanlis: tur=%v yiaddr=%v dosya=%q", sec[53], net.IP(y[16:20]), sec[67])
	}
	// BIOS istemciye pxeboot.n12 yokken yanit verilmez
	if y, _ := s.dhcpYanit(dhcpIstek(1, 0)); y != nil {
		t.Fatal("BIOS istemciye yanit verildi")
	}
}
