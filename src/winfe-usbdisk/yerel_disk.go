package main

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

// Bu PC'deki disklerin numarasi, modeli, seri numarasi, boyutu ve surucu harfleri. Inceleme penceresi, baglanan
// uzak diskin bu PC'de hangi disk ve hangi harf oldugunu gostermek icin kullanir. Yalniz sorgu IOCTL'leri
// kullanilir; aygitlar erisim hakki istenmeden (0) acilir, yonetici gerekmez, diskten veri okunmaz.

type yerelDisk struct {
	No      int
	Model   string // "satici urun" (SCSI INQUIRY); uzak diskler "WinFE RO <model>" olarak gorunur
	Seri    string
	Boyut   int64
	Harfler []string // "G:" gibi
}

const ioctlStorageGetDeviceNumber = 0x002D1080

func sorguAc(yol string) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(yol)
	if err != nil {
		return 0, err
	}
	return syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
}

// yerelDiskler: onEk bos degilse yalniz modeli onEk ile baslayan diskler dondurulur.
func yerelDiskler(onEk string) []yerelDisk {
	var ds []yerelDisk
	no := map[int]int{} // disk numarasi -> ds indeksi
	for n := 0; n < 64; n++ {
		h, err := sorguAc(fmt.Sprintf(`\\.\PhysicalDrive%d`, n))
		if err != nil {
			continue
		}
		model, seri := queryModel(h)
		var out [256]byte
		var ret uint32
		var boyut int64
		if syscall.DeviceIoControl(h, ioctlDiskGetDriveGeometryEx, nil, 0, &out[0], uint32(len(out)), &ret, nil) == nil && ret >= 32 {
			boyut = *(*int64)(unsafe.Pointer(&out[24]))
		}
		syscall.CloseHandle(h)
		if onEk != "" && !strings.HasPrefix(model, onEk) {
			continue
		}
		no[n] = len(ds)
		ds = append(ds, yerelDisk{No: n, Model: model, Seri: seri, Boyut: boyut})
	}
	if len(ds) == 0 {
		return nil
	}
	maske, _, _ := kernel32.NewProc("GetLogicalDrives").Call()
	turProc := kernel32.NewProc("GetDriveTypeW")
	for i := 0; i < 26; i++ {
		if maske&(1<<uint(i)) == 0 {
			continue
		}
		harf := string(rune('A'+i)) + ":"
		if tur, _, _ := turProc.Call(uintptr(unsafe.Pointer(u16(harf + `\`)))); tur != 2 && tur != 3 { // yalniz cikarilabilir ve sabit
			continue
		}
		h, err := sorguAc(`\\.\` + harf)
		if err != nil {
			continue
		}
		var sdn struct{ Tur, No, Bolum uint32 }
		var ret uint32
		err = syscall.DeviceIoControl(h, ioctlStorageGetDeviceNumber, nil, 0, (*byte)(unsafe.Pointer(&sdn)), uint32(unsafe.Sizeof(sdn)), &ret, nil)
		syscall.CloseHandle(h)
		if err != nil || sdn.Tur != 7 { // FILE_DEVICE_DISK
			continue
		}
		if k, ok := no[int(sdn.No)]; ok {
			ds[k].Harfler = append(ds[k].Harfler, harf)
		}
	}
	return ds
}

func kirp(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = strings.TrimSpace(s[:n])
	}
	return s
}

// yerelEsle: hedefin sundugu d diskinin bu PC'deki karsiligini bulur. Seri numarasi (SCSI'de 20 karaktere
// kirpilir) ya da "RO <model>" urun adi (16 karaktere kirpilir) ile boyut birlikte uyusmalidir; iki aday
// uyarsa belirsiz sayilir ve eslesme dondurulmez.
func yerelEsle(d diskBilgi, yerel []yerelDisk) (yerelDisk, bool) {
	var bulunan []yerelDisk
	urun := "WinFE " + kirp("RO "+d.Model, 16)
	for _, y := range yerel {
		seriUyar := d.Seri != "" && y.Seri != "" && kirp(d.Seri, 20) == kirp(y.Seri, 20)
		urunUyar := strings.Join(strings.Fields(y.Model), " ") == strings.Join(strings.Fields(urun), " ")
		boyutUyar := y.Boyut > 0 && y.Boyut <= d.Boyut && d.Boyut-y.Boyut < 64<<20 // geometri yuvarlamasi payi
		if (seriUyar && (urunUyar || boyutUyar)) || (urunUyar && boyutUyar) {
			bulunan = append(bulunan, y)
		}
	}
	if len(bulunan) != 1 {
		return yerelDisk{}, false
	}
	return bulunan[0], true
}
