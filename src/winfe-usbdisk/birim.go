package main

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// COZULMUS BIRIM (canli hedef + BitLocker): acik Windows'ta kilidi acik BitLocker birimi \\.\C: uzerinden
// okununca veri COZULMUS gelir (fiziksel disk uzerinden okununca sifrelidir). Birim, basina tek bolumlu
// yapay bir MBR eklenerek salt okunur bir disk gibi sunulur; inceleme bilgisayari onu siradan bir NTFS
// diski olarak gorur, kurtarma anahtari gerekmez. Yazma yolu yoktur: yalniz GENERIC_READ ve ReadAt.

const (
	ioctlDiskGetLengthInfo    = 0x0007405C
	ioctlDiskGetDriveGeometry = 0x00070000
	fsctlAllowExtendedDasdIO  = 0x00090083
	sarmalBas                 = 1 << 20 // birimin yapay diskteki baslangici (1 MiB)
)

// sarmalDisk: [yapay MBR + bosluk (1 MiB)] + birim + sifir dolgu (MiB'ye tamamlanir).
type sarmalDisk struct {
	bas  []byte // ilk sektor: MBR
	r    io.ReaderAt
	boy  int64 // birimin bayt boyu
	top  int64
	kapa io.Closer
}

func (s *sarmalDisk) Close() error { return s.kapa.Close() }

func (s *sarmalDisk) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= s.top {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) && off < s.top {
		kalan := p[n:]
		switch {
		case off < int64(len(s.bas)):
			k := copy(kalan, s.bas[off:])
			n, off = n+k, off+int64(k)
		case off < sarmalBas:
			k := sifirla(kalan, sarmalBas-off)
			n, off = n+k, off+int64(k)
		case off < sarmalBas+s.boy:
			m := int64(len(kalan))
			if son := sarmalBas + s.boy - off; m > son {
				m = son
			}
			k, err := s.r.ReadAt(kalan[:m], off-sarmalBas)
			n, off = n+k, off+int64(k)
			if err != nil && int64(k) < m {
				return n, err
			}
		default:
			k := sifirla(kalan, s.top-off)
			n, off = n+k, off+int64(k)
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func sifirla(p []byte, en int64) int {
	if int64(len(p)) > en {
		p = p[:en]
	}
	for i := range p {
		p[i] = 0
	}
	return len(p)
}

// yapayMBR: tek bolumlu MBR (bolum 1 MiB'de baslar, birimin tamamini kapsar).
func yapayMBR(sektor int, birimBoy int64, tur byte) ([]byte, error) {
	say := birimBoy / int64(sektor)
	if say > 0xFFFFFFFF {
		return nil, fmt.Errorf("birim MBR sinirini asiyor (%d sektor); desteklenmiyor", say)
	}
	b := make([]byte, sektor)
	rand.Read(b[0x1B8:0x1BC]) // disk imzasi
	e := b[0x1BE:]
	e[1], e[2], e[3] = 0xFE, 0xFF, 0xFF
	e[4] = tur
	e[5], e[6], e[7] = 0xFE, 0xFF, 0xFF
	binary.LittleEndian.PutUint32(e[8:], uint32(sarmalBas/sektor))
	binary.LittleEndian.PutUint32(e[12:], uint32(say))
	b[510], b[511] = 0x55, 0xAA
	return b, nil
}

// sarmala: birim okuyucusunu yapay diske cevirir. ilk = birimin ilk sektoru (dosya sistemi turu icin).
func sarmala(r io.ReaderAt, kapa io.Closer, birimBoy int64, sektor int, ilk []byte) (*sarmalDisk, error) {
	tur := byte(0x07) // NTFS / exFAT
	if len(ilk) >= 0x5A && string(ilk[0x52:0x57]) == "FAT32" {
		tur = 0x0C
	}
	mbr, err := yapayMBR(sektor, birimBoy, tur)
	if err != nil {
		return nil, err
	}
	top := sarmalBas + birimBoy
	if a := top % (1 << 20); a != 0 {
		top += (1 << 20) - a
	}
	return &sarmalDisk{bas: mbr, r: r, boy: birimBoy, top: top, kapa: kapa}, nil
}

// openBirim: harf "C" ya da "C:" — \\.\C: yalniz GENERIC_READ ile acilir ve yapay disk olarak dondurulur.
// Birim kilitliyse (ilk sektor "-FVE-FS-") hata doner: kilitli birimden cozulmus veri okunamaz.
func openBirim(harf string) (*Disk, error) {
	harf = strings.ToUpper(strings.TrimRight(strings.TrimSpace(harf), `:\`))
	if len(harf) != 1 || harf[0] < 'A' || harf[0] > 'Z' {
		return nil, fmt.Errorf("gecersiz birim harfi: %q", harf)
	}
	path := `\\.\` + harf + `:`
	h, err := syscall.CreateFile(u16(path), syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("%s acilamadi: %w", path, err)
	}
	var ret uint32
	// Dosya sisteminin kullandigi alanin disindaki son sektorler (NTFS yedek onyukleme sektoru) de okunabilsin.
	syscall.DeviceIoControl(h, fsctlAllowExtendedDasdIO, nil, 0, nil, 0, &ret, nil)
	var boy int64
	if err := syscall.DeviceIoControl(h, ioctlDiskGetLengthInfo, nil, 0, (*byte)(unsafe.Pointer(&boy)), 8, &ret, nil); err != nil {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("%s boyut okunamadi: %w", path, err)
	}
	var geo [24]byte
	if err := syscall.DeviceIoControl(h, ioctlDiskGetDriveGeometry, nil, 0, &geo[0], 24, &ret, nil); err != nil {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("%s geometri okunamadi: %w", path, err)
	}
	sektor := int(binary.LittleEndian.Uint32(geo[20:]))
	if sektor < 512 || sektor&(sektor-1) != 0 || boy < int64(sektor) {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("%s gecersiz geometri: sektor=%d boyut=%d", path, sektor, boy)
	}
	boy -= boy % int64(sektor)
	f := os.NewFile(uintptr(h), path)
	ilk := make([]byte, sektor)
	if _, err := f.ReadAt(ilk, 0); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s ilk sektor okunamadi: %w", path, err)
	}
	if string(ilk[3:11]) == "-FVE-FS-" {
		f.Close()
		return nil, fmt.Errorf("%s kilitli (BitLocker): cozulmus veri okunamaz", path)
	}
	s, err := sarmala(f, f, boy, sektor, ilk)
	if err != nil {
		f.Close()
		return nil, err
	}
	var seri uint32
	kernel32.NewProc("GetVolumeInformationW").Call(uintptr(unsafe.Pointer(u16(harf+`:\`))), 0, 0,
		uintptr(unsafe.Pointer(&seri)), 0, 0, 0, 0)
	return &Disk{r: s, closer: s, Size: s.top, SectorSize: sektor, Name: path,
		Model: "Cozulmus " + harf + ":", Serial: fmt.Sprintf("%08X", seri)}, nil
}
