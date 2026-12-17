package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// Disk, sunucunun okudugu kaynaktir. Yazma yolu hic yoktur: arayuzde yalniz ReadAt bulunur.
type Disk struct {
	r          io.ReaderAt
	closer     io.Closer
	Size       int64
	SectorSize int
	Name       string
	Model      string
	Serial     string
}

func (d *Disk) Sectors() uint64 { return uint64(d.Size) / uint64(d.SectorSize) }
func (d *Disk) Close() error    { return d.closer.Close() }

const (
	ioctlDiskGetDriveGeometryEx = 0x000700A0
	ioctlStorageQueryProperty   = 0x002D1400
)

// openImage: deneme icin ham imaj dosyasi (512 baytlik sektor).
func openImage(path string) (*Disk, error) {
	f, err := os.Open(path) // O_RDONLY
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	size := st.Size() - st.Size()%512
	if size == 0 {
		f.Close()
		return nil, fmt.Errorf("imaj bos")
	}
	return &Disk{r: f, closer: f, Size: size, SectorSize: 512, Name: path, Model: "Image File", Serial: "IMG"}, nil
}

// openPhysical: \\.\PhysicalDriveN yalniz GENERIC_READ ile acilir.
func openPhysical(n int) (*Disk, error) {
	path := fmt.Sprintf(`\\.\PhysicalDrive%d`, n)
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("%s acilamadi: %w", path, err)
	}
	var out [256]byte
	var ret uint32
	if err := syscall.DeviceIoControl(h, ioctlDiskGetDriveGeometryEx, nil, 0, &out[0], uint32(len(out)), &ret, nil); err != nil {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("%s geometri okunamadi: %w", path, err)
	}
	sector := int(*(*uint32)(unsafe.Pointer(&out[20])))
	size := *(*int64)(unsafe.Pointer(&out[24]))
	if sector < 512 || sector&(sector-1) != 0 || size < int64(sector) {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("%s gecersiz geometri: sektor=%d boyut=%d", path, sector, size)
	}
	d := &Disk{Size: size - size%int64(sector), SectorSize: sector, Name: path}
	d.Model, d.Serial = queryModel(h)
	f := os.NewFile(uintptr(h), path)
	d.r, d.closer = f, f
	return d, nil
}

func queryModel(h syscall.Handle) (model, serial string) {
	var in [12]byte // STORAGE_PROPERTY_QUERY: StorageDeviceProperty, PropertyStandardQuery
	var out [1024]byte
	var ret uint32
	if err := syscall.DeviceIoControl(h, ioctlStorageQueryProperty, &in[0], uint32(len(in)), &out[0], uint32(len(out)), &ret, nil); err != nil || ret < 36 {
		return "", ""
	}
	str := func(off uint32) string {
		if off == 0 || off >= ret {
			return ""
		}
		end := off
		for end < ret && out[end] != 0 {
			end++
		}
		return strings.TrimSpace(string(out[off:end]))
	}
	u32 := func(o int) uint32 { return *(*uint32)(unsafe.Pointer(&out[o])) }
	model = strings.TrimSpace(str(u32(12)) + " " + str(u32(16)))
	serial = str(u32(24))
	return
}

func listDisks() {
	found := 0
	for n := 0; n < 64; n++ {
		d, err := openPhysical(n)
		if err != nil {
			continue
		}
		found++
		fmt.Printf("Disk %d: %s  boyut=%d bayt (%.1f GB)  sektor=%d  seri=%s\n",
			n, d.Model, d.Size, float64(d.Size)/1e9, d.SectorSize, d.Serial)
		d.Close()
	}
	if found == 0 {
		fmt.Println("Okunabilir fiziksel disk bulunamadi (yonetici/SYSTEM yetkisi gerekir).")
	}
}
