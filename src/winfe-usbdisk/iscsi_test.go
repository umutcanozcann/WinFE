package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

type testInit struct {
	t      *testing.T
	c      net.Conn
	r      *bufio.Reader
	cmdSN  uint32
	itt    uint32
	isid   [6]byte
	tsih   uint16
	target string
}

func (ti *testInit) send(bhs []byte, data []byte) {
	bhs[5], bhs[6], bhs[7] = byte(len(data)>>16), byte(len(data)>>8), byte(len(data))
	ti.c.Write(bhs)
	if len(data) > 0 {
		ti.c.Write(data)
		ti.c.Write(make([]byte, (4-len(data)%4)%4))
	}
}

func (ti *testInit) login(cid uint16, tsih uint16) [48]byte {
	b := make([]byte, 48)
	b[0], b[1] = 0x43, 0x87 // Login, T=1 CSG=1 NSG=3
	copy(b[8:14], ti.isid[:])
	binary.BigEndian.PutUint16(b[14:], tsih)
	binary.BigEndian.PutUint32(b[16:], 0x1000+uint32(cid))
	binary.BigEndian.PutUint16(b[20:], cid)
	binary.BigEndian.PutUint32(b[24:], ti.cmdSN)
	ti.send(b, joinKV([][2]string{{"InitiatorName", "iqn.test:i"}, {"SessionType", "Normal"}, {"TargetName", ti.target},
		{"HeaderDigest", "None"}, {"DataDigest", "None"}, {"MaxRecvDataSegmentLength", "1024"}, {"MaxConnections", "4"}}))
	resp, _, err := readPDU(ti.r)
	if err != nil {
		ti.t.Fatal(err)
	}
	return resp
}

func (ti *testInit) scsi(flags byte, edtl uint32, cdb ...byte) {
	b := make([]byte, 48)
	b[0], b[1] = 0x01, 0x80|flags
	ti.itt++
	binary.BigEndian.PutUint32(b[16:], ti.itt)
	binary.BigEndian.PutUint32(b[20:], edtl)
	binary.BigEndian.PutUint32(b[24:], ti.cmdSN)
	ti.cmdSN++
	copy(b[32:], cdb)
	ti.send(b, nil)
}

func newISCSITest(t *testing.T) (*iscsiServer, *memDisk, func() *testInit) {
	md := &memDisk{b: make([]byte, 1<<20)}
	for i := range md.b {
		md.b[i] = byte(i * 13)
	}
	d := &Disk{r: md, closer: md, Size: int64(len(md.b)), SectorSize: 512, Name: "mem", Model: "Mem", Serial: "S1"}
	srv := newServer([]*Disk{d}, nil, func(string, ...any) {})
	is := &iscsiServer{srv: srv, host: "t", logf: srv.log, sessions: map[uint16]*iscsiSession{}, nextTSIH: 1}
	return is, md, func() *testInit {
		a, b := net.Pipe()
		go is.handle(b, "192.0.2.10")
		a.SetDeadline(time.Now().Add(5 * time.Second))
		return &testInit{t: t, c: a, r: bufio.NewReader(a), cmdSN: 7, isid: [6]byte{1, 2, 3, 4, 5, 6}, target: is.iqn(srv.exports[0])}
	}
}

func TestISCSILoginReadAndWriteReject(t *testing.T) {
	is, md, dial := newISCSITest(t)
	ti := dial()
	resp := ti.login(0, 0)
	if resp[0] != opLoginResp || resp[36] != 0 || resp[1]&0x83 != 0x83 {
		t.Fatalf("oturum acilamadi: %x", resp[:40])
	}
	tsih := binary.BigEndian.Uint16(resp[14:])
	if tsih == 0 || binary.BigEndian.Uint32(resp[28:]) != 7 {
		t.Fatalf("TSIH/ExpCmdSN yanlis: tsih=%d exp=%d", tsih, binary.BigEndian.Uint32(resp[28:]))
	}
	// READ(10) lba=4, 5 sektor = 2560 bayt; parca 1024 -> 3 Data-In PDU
	ti.scsi(0x40, 2560, 0x28, 0, 0, 0, 0, 4, 0, 0, 5, 0)
	var got []byte
	for {
		h, data, err := readPDU(ti.r)
		if err != nil {
			t.Fatal(err)
		}
		if h[0] != opDataIn || binary.BigEndian.Uint32(h[40:]) != uint32(len(got)) {
			t.Fatalf("beklenmeyen PDU %02x ofset=%d", h[0], binary.BigEndian.Uint32(h[40:]))
		}
		got = append(got, data...)
		if h[1]&0x80 != 0 {
			if h[1]&0x01 == 0 || h[3] != 0 || binary.BigEndian.Uint32(h[28:]) != 8 {
				t.Fatalf("son PDU durum/ExpCmdSN yanlis: bayrak=%02x durum=%d exp=%d", h[1], h[3], binary.BigEndian.Uint32(h[28:]))
			}
			break
		}
	}
	if !bytes.Equal(got, md.b[4*512:9*512]) {
		t.Fatal("okunan veri diskle ayni degil")
	}
	// WRITE(10): veri istenmeden reddedilmeli
	once := append([]byte(nil), md.b...)
	ti.scsi(0x20, 1024, 0x2A, 0, 0, 0, 0, 0, 0, 0, 2, 0)
	h, seg, err := readPDU(ti.r)
	if err != nil {
		t.Fatal(err)
	}
	if h[0] != opScsiResp || h[3] != 0x02 || len(seg) < 16 || seg[4] != 0x07 || seg[14] != 0x27 {
		t.Fatalf("yazma DATA PROTECT ile reddedilmeli: op=%02x durum=%d sense=%x", h[0], h[3], seg)
	}
	if !bytes.Equal(once, md.b) || is.srv.stats.WriteRejected != 1 {
		t.Fatal("disk degisti ya da sayac artmadi")
	}
	// ikinci baglanti ayni oturuma eklenir (MCS) ve okuyabilir
	t2 := dial()
	t2.cmdSN, t2.itt = ti.cmdSN, 100
	r2 := t2.login(1, tsih)
	if r2[36] != 0 || binary.BigEndian.Uint16(r2[14:]) != tsih {
		t.Fatalf("ikinci baglanti eklenemedi: sinif=%d ayrinti=%d", r2[36], r2[37])
	}
	t2.scsi(0x40, 512, 0x28, 0, 0, 0, 0, 1, 0, 0, 1, 0)
	h, data, err := readPDU(t2.r)
	if err != nil || h[0] != opDataIn || !bytes.Equal(data, md.b[512:1024]) {
		t.Fatalf("ikinci baglantidan okuma basarisiz: %v op=%02x", err, h[0])
	}
	// yanlis hedef adi reddedilir
	t3 := dial()
	t3.target = "iqn.yok:x"
	if r3 := t3.login(0, 0); r3[36] != 2 {
		t.Fatalf("bilinmeyen hedef reddedilmeli: sinif=%d", r3[36])
	}
}
