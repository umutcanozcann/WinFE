package main

import (
	"encoding/binary"
	"fmt"
	"io"
)

// Salt okunur SCSI hedefi. Yazan ya da aygit durumunu degistiren her komut
// DATA PROTECT / WRITE PROTECTED (07h/27h/00h) ile reddedilir; ATA gecis
// komutlari (A1h, 85h) hic islenmez.

const maxDataIn = 8 << 20

type sense struct{ key, asc, ascq byte }

var (
	senseNone         = sense{0, 0, 0}
	senseInvalidOp    = sense{0x05, 0x20, 0x00}
	senseInvalidField = sense{0x05, 0x24, 0x00}
	senseLBARange     = sense{0x05, 0x21, 0x00}
	senseWriteProtect = sense{0x07, 0x27, 0x00}
	senseReadError    = sense{0x03, 0x11, 0x00}
)

type Stats struct {
	ReadCmds, ReadBytes     uint64
	WriteRejected           uint64
	ReadErrors, UnknownCmds uint64
}

type scsiTarget struct {
	disk  *Disk
	sense sense
	stats *Stats
	log   func(event string, kv ...any)
}

func pad(s string, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = ' '
	}
	copy(b, s)
	return b
}

// exec bir CDB yurutur. data: host'a gidecek veri (yalniz veri-giris komutlarinda), ok: durum.
func (t *scsiTarget) exec(cdb []byte, xferLen uint32) (data []byte, ok bool) {
	op := cdb[0]
	fail := func(s sense) ([]byte, bool) { t.sense = s; return nil, false }
	if op != 0x03 { // REQUEST SENSE disindaki her komut onceki sense'i temizler
		t.sense = senseNone
	}
	switch op {
	case 0x00, 0x1E, 0x1B, 0x2F, 0x35, 0x91:
		// TEST UNIT READY, PREVENT/ALLOW, START STOP, VERIFY(10), SYNCHRONIZE CACHE(10/16): etkisiz
		return nil, true
	case 0x03: // REQUEST SENSE
		b := make([]byte, 18)
		b[0], b[2], b[7], b[12], b[13] = 0x70, t.sense.key, 10, t.sense.asc, t.sense.ascq
		t.sense = senseNone
		return clip(b, uint32(cdb[4])), true
	case 0x12: // INQUIRY
		alloc := uint32(binary.BigEndian.Uint16(cdb[3:5]))
		if cdb[1]&1 == 0 {
			if cdb[2] != 0 {
				return fail(senseInvalidField)
			}
			b := make([]byte, 36)
			b[0], b[1], b[2], b[3], b[4] = 0x00, 0x00, 0x06, 0x02, 31 // sabit disk (RMB=0)
			// CmdQue: komut kuyrugu desteklenir. Bu bit olmadan Windows LUN'a ayni anda tek komut yollar
			// (iSCSI'de olculen: 19 MB/sn; kuyrukla 110+ MB/sn).
			b[7] = 0x02
			copy(b[8:16], pad("WinFE", 8))
			copy(b[16:32], pad("RO "+t.disk.Model, 16))
			copy(b[32:36], pad("0001", 4))
			return clip(b, alloc), true
		}
		serial := pad(t.serial(), 20)
		switch cdb[2] {
		case 0x00:
			return clip([]byte{0, 0x00, 0, 3, 0x00, 0x80, 0x83}, alloc), true
		case 0x80:
			return clip(append([]byte{0, 0x80, 0, byte(len(serial))}, serial...), alloc), true
		case 0x83:
			id := append(pad("WinFE", 8), serial...)
			b := []byte{0, 0x83, 0, byte(4 + len(id)), 0x02, 0x01, 0, byte(len(id))}
			return clip(append(b, id...), alloc), true
		}
		return fail(senseInvalidField)
	case 0x1A: // MODE SENSE(6): WP biti (80h) her zaman set
		page := cdb[2] & 0x3F
		pages := t.modePages(page)
		b := append([]byte{byte(3 + len(pages)), 0, 0x80, 0}, pages...)
		return clip(b, uint32(cdb[4])), true
	case 0x5A: // MODE SENSE(10)
		page := cdb[2] & 0x3F
		pages := t.modePages(page)
		b := make([]byte, 8, 8+len(pages))
		binary.BigEndian.PutUint16(b[0:2], uint16(6+len(pages)))
		b[3] = 0x80
		b = append(b, pages...)
		return clip(b, uint32(binary.BigEndian.Uint16(cdb[7:9]))), true
	case 0x25: // READ CAPACITY(10)
		last := t.disk.Sectors() - 1
		b := make([]byte, 8)
		if last > 0xFFFFFFFE {
			binary.BigEndian.PutUint32(b[0:4], 0xFFFFFFFF)
		} else {
			binary.BigEndian.PutUint32(b[0:4], uint32(last))
		}
		binary.BigEndian.PutUint32(b[4:8], uint32(t.disk.SectorSize))
		return b, true
	case 0x9E: // SERVICE ACTION IN(16)
		if cdb[1]&0x1F != 0x10 {
			return fail(senseInvalidField)
		}
		b := make([]byte, 32)
		binary.BigEndian.PutUint64(b[0:8], t.disk.Sectors()-1)
		binary.BigEndian.PutUint32(b[8:12], uint32(t.disk.SectorSize))
		return clip(b, binary.BigEndian.Uint32(cdb[10:14])), true
	case 0xA0: // REPORT LUNS
		b := make([]byte, 16)
		binary.BigEndian.PutUint32(b[0:4], 8)
		return clip(b, binary.BigEndian.Uint32(cdb[6:10])), true
	case 0x28: // READ(10)
		return t.read(uint64(binary.BigEndian.Uint32(cdb[2:6])), uint64(binary.BigEndian.Uint16(cdb[7:9])), xferLen)
	case 0xA8: // READ(12)
		return t.read(uint64(binary.BigEndian.Uint32(cdb[2:6])), uint64(binary.BigEndian.Uint32(cdb[6:10])), xferLen)
	case 0x88: // READ(16)
		return t.read(binary.BigEndian.Uint64(cdb[2:10]), uint64(binary.BigEndian.Uint32(cdb[10:14])), xferLen)
	case 0x04, 0x0A, 0x2A, 0xAA, 0x8A, 0x2E, 0x8E, 0xAE, // FORMAT, WRITE(6/10/12/16), WRITE AND VERIFY
		0x41, 0x93, 0x42, 0x15, 0x55, 0x3B, 0x48, 0x07, 0x18, 0x3F, 0x7F:
		// WRITE SAME, UNMAP, MODE SELECT, WRITE BUFFER, SANITIZE, REASSIGN, COPY, WRITE LONG, degisken CDB
		t.stats.WriteRejected++
		t.log("yazma_reddedildi", "opcode", fmt.Sprintf("%02X", op), "uzunluk", xferLen)
		return fail(senseWriteProtect)
	}
	t.stats.UnknownCmds++
	t.log("desteklenmeyen_komut", "opcode", fmt.Sprintf("%02X", op))
	return fail(senseInvalidOp)
}

func (t *scsiTarget) serial() string {
	s := t.disk.Serial
	if s == "" {
		s = "NOSERIAL"
	}
	return s
}

func (t *scsiTarget) modePages(page byte) []byte {
	if page == 0x08 || page == 0x3F { // onbellek sayfasi: yazma onbellegi kapali
		p := make([]byte, 20)
		p[0], p[1] = 0x08, 0x12
		return p
	}
	return nil
}

func (t *scsiTarget) read(lba, blocks uint64, xferLen uint32) ([]byte, bool) {
	if blocks == 0 {
		return nil, true
	}
	total := t.disk.Sectors()
	if lba >= total || blocks > total-lba {
		t.sense = senseLBARange
		return nil, false
	}
	n := blocks * uint64(t.disk.SectorSize)
	if n > uint64(xferLen) {
		n = uint64(xferLen) - uint64(xferLen)%uint64(t.disk.SectorSize)
	}
	if n == 0 || n > maxDataIn {
		t.sense = senseInvalidField
		return nil, false
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(io.NewSectionReader(t.disk.r, int64(lba)*int64(t.disk.SectorSize), int64(n)), buf); err != nil {
		t.stats.ReadErrors++
		t.log("okuma_hatasi", "lba", lba, "sektor", blocks, "hata", err.Error())
		t.sense = senseReadError
		return nil, false
	}
	t.stats.ReadCmds++
	t.stats.ReadBytes += n
	return buf, true
}

func clip(b []byte, alloc uint32) []byte {
	if uint32(len(b)) > alloc {
		return b[:alloc]
	}
	return b
}
