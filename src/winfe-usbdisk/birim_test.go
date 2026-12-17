package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

type bosKapa struct{}

func (bosKapa) Close() error { return nil }

func TestSarmalDisk(t *testing.T) {
	const sektor = 512
	birim := make([]byte, 3*1024*1024+4096) // MiB'ye tam oturmayan boy
	for i := range birim {
		birim[i] = byte(i*7 + i>>9)
	}
	copy(birim[3:], "NTFS    ")
	s, err := sarmala(bytes.NewReader(birim), bosKapa{}, int64(len(birim)), sektor, birim[:sektor])
	if err != nil {
		t.Fatal(err)
	}
	if s.top != 5<<20 {
		t.Fatalf("toplam boy %d, beklenen %d", s.top, 5<<20)
	}
	tum := make([]byte, s.top)
	if n, err := s.ReadAt(tum, 0); err != nil || int64(n) != s.top {
		t.Fatalf("tam okuma n=%d err=%v", n, err)
	}
	if tum[510] != 0x55 || tum[511] != 0xAA || tum[0x1BE+4] != 0x07 {
		t.Fatalf("MBR imzasi/turu yanlis")
	}
	if b := binary.LittleEndian.Uint32(tum[0x1BE+8:]); b != sarmalBas/sektor {
		t.Fatalf("bolum baslangici %d", b)
	}
	if c := binary.LittleEndian.Uint32(tum[0x1BE+12:]); int(c) != len(birim)/sektor {
		t.Fatalf("bolum sektor sayisi %d", c)
	}
	if !bytes.Equal(tum[sektor:sarmalBas], make([]byte, sarmalBas-sektor)) {
		t.Fatal("MBR ile birim arasi sifir degil")
	}
	if !bytes.Equal(tum[sarmalBas:sarmalBas+len(birim)], birim) {
		t.Fatal("birim icerigi farkli")
	}
	if !bytes.Equal(tum[sarmalBas+len(birim):], make([]byte, len(tum)-sarmalBas-len(birim))) {
		t.Fatal("son dolgu sifir degil")
	}
	// Sinirlari asan parcali okumalar tam okumayla ayni olmali.
	for _, o := range []struct{ off, n int64 }{{0, 512}, {sarmalBas - 512, 4096}, {sarmalBas + int64(len(birim)) - 1024, 8192}, {s.top - 512, 512}, {1234, 2 << 20}} {
		p := make([]byte, o.n)
		n, err := s.ReadAt(p, o.off)
		if err != nil || int64(n) != o.n || !bytes.Equal(p, tum[o.off:o.off+o.n]) {
			t.Fatalf("off=%d n=%d: okunan=%d err=%v", o.off, o.n, n, err)
		}
	}
	if _, err := s.ReadAt(make([]byte, 512), s.top); err != io.EOF {
		t.Fatalf("sondan sonra okuma: %v", err)
	}
	if _, err := yapayMBR(512, int64(0x100000000)*512, 7); err == nil {
		t.Fatal("2 TiB ustu kabul edildi")
	}
	fat := make([]byte, 512)
	copy(fat[0x52:], "FAT32   ")
	if m, _ := sarmala(bytes.NewReader(fat), bosKapa{}, 512, 512, fat); m.bas[0x1BE+4] != 0x0C {
		t.Fatal("FAT32 turu 0x0C olmali")
	}
}
