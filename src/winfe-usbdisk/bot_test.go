package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

type memDisk struct{ b []byte }

func (m *memDisk) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(m.b)) {
		return 0, io.EOF
	}
	return copy(p, m.b[off:]), nil
}
func (m *memDisk) Close() error { return nil }

func newSession(t *testing.T) (*session, *memDisk, *bytes.Buffer) {
	md := &memDisk{b: make([]byte, 1<<20)}
	for i := range md.b {
		md.b[i] = byte(i * 7)
	}
	d := &Disk{r: md, closer: md, Size: int64(len(md.b)), SectorSize: 512, Name: "mem", Model: "Mem", Serial: "S1"}
	srv := newServer([]*Disk{d}, nil, func(string, ...any) {})
	out := &bytes.Buffer{}
	ss := &session{srv: srv, exp: srv.exports[0], w: bufio.NewWriter(out), config: 1,
		scsi: &scsiTarget{disk: d, stats: &srv.stats, log: srv.log}}
	return ss, md, out
}

func cbw(tag, xfer uint32, in bool, cdb ...byte) []byte {
	b := make([]byte, 31)
	binary.LittleEndian.PutUint32(b[0:], cbwSignature)
	binary.LittleEndian.PutUint32(b[4:], tag)
	binary.LittleEndian.PutUint32(b[8:], xfer)
	if in {
		b[12] = 0x80
	}
	b[14] = byte(len(cdb))
	copy(b[15:], cdb)
	return b
}

func TestReadReturnsDiskBytes(t *testing.T) {
	ss, md, _ := newSession(t)
	ss.bulkOut(cbw(1, 1024, true, 0x28, 0, 0, 0, 0, 3, 0, 0, 2, 0)) // READ(10) lba=3, 2 sektor
	if len(ss.ready) != 2 || !bytes.Equal(ss.ready[0], md.b[3*512:5*512]) {
		t.Fatalf("okunan veri diskle ayni degil")
	}
	if ss.ready[1][12] != 0 || binary.LittleEndian.Uint32(ss.ready[1][8:]) != 0 {
		t.Fatalf("CSW basarili/kalan=0 olmali: %x", ss.ready[1])
	}
}

// Yazan her komut reddedilmeli, gelen veri atilmali, disk degismemeli.
func TestWritesAreRejected(t *testing.T) {
	for _, op := range []byte{0x0A, 0x2A, 0xAA, 0x8A, 0x2E, 0x41, 0x93, 0x42, 0x15, 0x55, 0x04, 0x3B, 0x48} {
		ss, md, _ := newSession(t)
		before := append([]byte(nil), md.b...)
		ss.bulkOut(cbw(7, 1024, false, op, 0, 0, 0, 0, 0, 0, 0, 2, 0))
		if len(ss.ready) != 0 || ss.outRemaining != 1024 {
			t.Fatalf("op %02X: veri evresi beklenmeli", op)
		}
		ss.bulkOut(bytes.Repeat([]byte{0xEE}, 1024))
		if len(ss.ready) != 1 || ss.ready[0][12] != 1 {
			t.Fatalf("op %02X: CSW basarisiz olmali", op)
		}
		if ss.scsi.sense != senseWriteProtect {
			t.Fatalf("op %02X: sense WRITE PROTECTED olmali, %+v", op, ss.scsi.sense)
		}
		if !bytes.Equal(before, md.b) {
			t.Fatalf("op %02X: disk degisti", op)
		}
		if ss.srv.stats.WriteRejected != 1 {
			t.Fatalf("op %02X: sayac artmadi", op)
		}
	}
}

func TestAtaPassThroughRejected(t *testing.T) {
	for _, op := range []byte{0xA1, 0x85} {
		ss, _, _ := newSession(t)
		ss.bulkOut(cbw(9, 0, false, op))
		if ss.ready[0][12] != 1 || ss.scsi.sense != senseInvalidOp {
			t.Fatalf("op %02X reddedilmeli", op)
		}
	}
}

func TestModeSenseReportsWriteProtect(t *testing.T) {
	ss, _, _ := newSession(t)
	ss.bulkOut(cbw(2, 192, true, 0x1A, 0, 0x3F, 0, 192, 0))
	if ss.ready[0][2]&0x80 == 0 {
		t.Fatalf("MODE SENSE(6) WP biti set degil")
	}
	ss, _, _ = newSession(t)
	ss.bulkOut(cbw(3, 192, true, 0x5A, 0, 0x3F, 0, 0, 0, 0, 0, 192, 0))
	if ss.ready[0][3]&0x80 == 0 {
		t.Fatalf("MODE SENSE(10) WP biti set degil")
	}
}

func TestReadBeyondEndFails(t *testing.T) {
	ss, _, _ := newSession(t)
	ss.bulkOut(cbw(4, 512, true, 0x28, 0, 0, 0, 0x08, 0x00, 0, 0, 1, 0)) // lba=2048 = disk sonu
	if ss.ready[1][12] != 1 || ss.scsi.sense != senseLBARange {
		t.Fatalf("disk sonu otesi okuma reddedilmeli")
	}
}
