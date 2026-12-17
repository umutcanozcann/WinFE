package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"time"
)

// iscsiIstemciOlc: kucuk bir iSCSI istemcisi (yalniz olcum). Tek baglantida "derinlik" adet okuma komutunu
// surekli ucusta tutar; Windows baslaticisindan bagimsiz olarak sunucunun ve agin hizini gosterir.
func iscsiIstemciOlc(adres string, derinlik, komutBayt, parca int, sure time.Duration) {
	c, err := net.DialTimeout("tcp", adres, 5*time.Second)
	if err != nil {
		fmt.Println("HATA:", err)
		return
	}
	defer c.Close()
	r := bufio.NewReaderSize(c, 1<<20)
	yaz := func(bhs []byte, data []byte) {
		bhs[5], bhs[6], bhs[7] = byte(len(data)>>16), byte(len(data)>>8), byte(len(data))
		c.Write(append(append(bhs, data...), make([]byte, (4-len(data)%4)%4)...))
	}
	giris := func(kv [][2]string) ([48]byte, []byte) {
		b := make([]byte, 48)
		b[0], b[1] = 0x43, 0x87
		copy(b[8:14], []byte{0x40, 0, 1, 0x37, 0, 9})
		binary.BigEndian.PutUint32(b[16:], 1)
		yaz(b, joinKV(kv))
		h, d, err := readPDU(r)
		if err != nil {
			fmt.Println("HATA:", err)
		}
		return h, d
	}
	// hedef adini kesif oturumuyla ogren
	giris([][2]string{{"InitiatorName", "iqn.2026-11.net.winfe:olcum"}, {"SessionType", "Discovery"}})
	t := make([]byte, 48)
	t[0], t[1] = 0x04, 0x80
	binary.BigEndian.PutUint32(t[16:], 2)
	binary.BigEndian.PutUint32(t[20:], 0xFFFFFFFF)
	yaz(t, []byte("SendTargets=All\x00"))
	_, d, _ := readPDU(r)
	hedef := ""
	for _, p := range parseKV(d) {
		if p[0] == "TargetName" && hedef == "" {
			hedef = p[1]
		}
	}
	c.Close()
	if c, err = net.DialTimeout("tcp", adres, 5*time.Second); err != nil {
		fmt.Println("HATA:", err)
		return
	}
	defer c.Close()
	r = bufio.NewReaderSize(c, 1<<20)
	h, _ := giris([][2]string{{"InitiatorName", "iqn.2026-11.net.winfe:olcum"}, {"SessionType", "Normal"}, {"TargetName", hedef},
		{"HeaderDigest", "None"}, {"DataDigest", "None"}, {"MaxRecvDataSegmentLength", fmt.Sprint(parca)}})
	if h[36] != 0 {
		fmt.Printf("HATA: oturum acilamadi (sinif %d ayrinti %d) hedef=%s\n", h[36], h[37], hedef)
		return
	}
	cmdSN := binary.BigEndian.Uint32(h[28:])
	itt, lba := uint32(10), uint32(100<<21) // 100 GiB (512 baytlik sektor)
	sektor := uint32(komutBayt / 512)
	gonder := func() {
		b := make([]byte, 48)
		b[0], b[1] = 0x01, 0xC0 // F + R
		itt++
		binary.BigEndian.PutUint32(b[16:], itt)
		binary.BigEndian.PutUint32(b[20:], uint32(komutBayt))
		binary.BigEndian.PutUint32(b[24:], cmdSN)
		cmdSN++
		b[32] = 0x28
		binary.BigEndian.PutUint32(b[34:], lba)
		binary.BigEndian.PutUint16(b[39:], uint16(sektor))
		lba += sektor
		c.Write(b)
	}
	for i := 0; i < derinlik; i++ {
		gonder()
	}
	var top int64
	t0 := time.Now()
	for time.Since(t0) < sure {
		h, d, err := readPDU(r)
		if err != nil {
			fmt.Println("HATA:", err)
			break
		}
		top += int64(len(d))
		if h[0] == opDataIn && h[1]&0x01 != 0 || h[0] == opScsiResp {
			if h[0] == opScsiResp && h[3] != 0 {
				fmt.Println("HATA: komut basarisiz, durum", h[3])
				break
			}
			gonder()
		}
	}
	s := time.Since(t0).Seconds()
	fmt.Printf("iscsi istemci: %s derinlik=%d komut=%d parca=%d: %d bayt / %.1f sn = %.1f MB/sn\n",
		strings.TrimPrefix(hedef, "iqn.2026-11.net.winfe:"), derinlik, komutBayt, parca, top, s, float64(top)/1e6/s)
}
