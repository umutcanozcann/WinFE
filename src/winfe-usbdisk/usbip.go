package main

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"time"
)

// USB/IP (surum 1.1.1) uzerinden tek bir USB yigin depolama aygiti (BOT, 08/06/50) sunar.

const (
	usbipVersion = 0x0111
	opReqDevlist = 0x8005
	opReqImport  = 0x8003
	cmdSubmit    = 1
	cmdUnlink    = 2
	retSubmit    = 3
	retUnlink    = 4
	maxTransfer  = 4 << 20
	usbVID       = 0x1209 // pid.codes deneme kimligi
	usbPID       = 0x0001
	stall        = -32  // -EPIPE
	connReset    = -104 // -ECONNRESET
	cbwSignature = 0x43425355
	cswSignature = 0x53425355
)

// export: sunulan bir disk. busID "1-N", devnum N.
type export struct {
	disk     *Disk
	busID    string
	devnum   uint32
	imported atomic.Bool
	// iscsiConns: bu diske acik iSCSI baglanti sayisi
	iscsiConns int32
}

func (e *export) devID() uint32 { return 1<<16 | e.devnum }

var configDescriptor = []byte{
	9, 2, 32, 0, 1, 1, 0, 0x80, 50, // yapilandirma
	9, 4, 0, 0, 2, 0x08, 0x06, 0x50, 0, // arayuz: Mass Storage, SCSI, Bulk-Only
	7, 5, 0x81, 2, 0x00, 0x02, 0, // bulk IN
	7, 5, 0x02, 2, 0x00, 0x02, 0, // bulk OUT
}

func usbString(s string) []byte {
	b := []byte{0, 3}
	for _, r := range s {
		b = append(b, byte(r), byte(r>>8))
	}
	b[0] = byte(len(b))
	return b
}

type Server struct {
	exports []*export
	stats   Stats
	allowed func(ip string) bool // nil: herkes
	log     func(event string, kv ...any)
}

func newServer(disks []*Disk, allowed func(string) bool, log func(string, ...any)) *Server {
	s := &Server{allowed: allowed, log: log}
	for i, d := range disks {
		s.exports = append(s.exports, &export{disk: d, busID: fmt.Sprintf("1-%d", i+1), devnum: uint32(i + 1)})
	}
	return s
}

func (e *export) deviceDescriptor() []byte {
	b := make([]byte, 18)
	b[0], b[1] = 18, 1
	binary.LittleEndian.PutUint16(b[2:], 0x0200)
	b[7] = 64
	binary.LittleEndian.PutUint16(b[8:], usbVID)
	binary.LittleEndian.PutUint16(b[10:], usbPID)
	binary.LittleEndian.PutUint16(b[12:], 0x0100)
	b[14], b[15], b[16], b[17] = 1, 2, 3, 1
	return b
}

// BOT, seri numarasinin en az 12 onaltilik basamak olmasini ister.
func (e *export) usbSerial() string {
	h := strings.ToUpper(hex.EncodeToString([]byte(e.disk.Serial)))
	if len(h) > 32 {
		h = h[len(h)-32:]
	}
	return fmt.Sprintf("%012X", uint64(e.disk.Size))[:12] + h
}

func (e *export) stringDescriptor(i byte) []byte {
	switch i {
	case 0:
		return []byte{4, 3, 0x09, 0x04}
	case 1:
		return usbString("WinFE")
	case 2:
		return usbString("WinFE Read-Only Disk")
	case 3:
		return usbString(e.usbSerial())
	}
	return nil
}

func (e *export) deviceRecord() []byte {
	b := make([]byte, 312)
	copy(b[0:256], "/winfe/"+e.disk.Name)
	copy(b[256:288], e.busID)
	binary.BigEndian.PutUint32(b[288:], 1)        // busnum
	binary.BigEndian.PutUint32(b[292:], e.devnum) // devnum
	binary.BigEndian.PutUint32(b[296:], 3)        // USB_SPEED_HIGH
	binary.BigEndian.PutUint16(b[300:], usbVID)
	binary.BigEndian.PutUint16(b[302:], usbPID)
	binary.BigEndian.PutUint16(b[304:], 0x0100)
	b[306], b[307], b[308] = 0, 0, 0 // sinif arayuzde tanimli
	b[309], b[310], b[311] = 1, 1, 1 // bConfigurationValue, bNumConfigurations, bNumInterfaces
	return b
}

func (s *Server) Serve(ln net.Listener) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		if s.allowed != nil && !s.allowed(host) {
			s.log("baglanti_reddedildi", "adres", host)
			c.Close()
			continue
		}
		go s.handle(c, host)
	}
}

func (s *Server) handle(c net.Conn, host string) {
	defer c.Close()
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
		tc.SetKeepAlive(true)
		tc.SetKeepAlivePeriod(30 * time.Second)
	}
	r := bufio.NewReaderSize(c, 1<<20)
	w := bufio.NewWriterSize(c, 1<<20)
	var op [8]byte
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.ReadFull(r, op[:]); err != nil {
		return
	}
	version, code := binary.BigEndian.Uint16(op[0:]), binary.BigEndian.Uint16(op[2:])
	if version != usbipVersion {
		s.log("gecersiz_surum", "adres", host, "surum", version)
		return
	}
	hdr := func(code uint16, status uint32) []byte {
		b := make([]byte, 8)
		binary.BigEndian.PutUint16(b[0:], usbipVersion)
		binary.BigEndian.PutUint16(b[2:], code)
		binary.BigEndian.PutUint32(b[4:], status)
		return b
	}
	switch code {
	case opReqDevlist:
		w.Write(hdr(5, 0))
		w.Write([]byte{0, 0, 0, byte(len(s.exports))})
		for _, e := range s.exports {
			w.Write(e.deviceRecord())
			w.Write([]byte{0x08, 0x06, 0x50, 0})
		}
		w.Flush()
		s.log("aygit_listesi", "adres", host)
	case opReqImport:
		var id [32]byte
		if _, err := io.ReadFull(r, id[:]); err != nil {
			return
		}
		var e *export
		for _, x := range s.exports {
			if strings.TrimRight(string(id[:]), "\x00") == x.busID {
				e = x
			}
		}
		if e == nil || !e.imported.CompareAndSwap(false, true) {
			w.Write(hdr(3, 1))
			w.Flush()
			s.log("baglama_reddedildi", "adres", host)
			return
		}
		defer e.imported.Store(false)
		w.Write(hdr(3, 0))
		w.Write(e.deviceRecord())
		if w.Flush() != nil {
			return
		}
		c.SetReadDeadline(time.Time{})
		s.log("aygit_baglandi", "adres", host, "disk", e.disk.Name, "busid", e.busID)
		err := (&session{srv: s, exp: e, r: r, w: w, scsi: &scsiTarget{disk: e.disk, stats: &s.stats, log: s.log}}).run()
		s.log("aygit_ayrildi", "adres", host, "disk", e.disk.Name, "neden", fmt.Sprint(err),
			"okunan_bayt", s.stats.ReadBytes, "reddedilen_yazma", s.stats.WriteRejected)
	default:
		s.log("gecersiz_istek", "adres", host, "kod", code)
	}
}

type inURB struct {
	seq    uint32
	length int
}

type session struct {
	srv  *Server
	exp  *export
	r    *bufio.Reader
	w    *bufio.Writer
	scsi *scsiTarget

	config    byte
	pendingIn []inURB
	ready     [][]byte // her oge bir USB aktarimi (veri evresi ya da CSW)

	// veri-cikis evresi (yazma girisimi): gelen veri atilir, sonra CSW gonderilir
	outRemaining uint32
	outCSW       []byte
}

func (ss *session) reply(seq uint32, status int32, data []byte, actual int) {
	b := make([]byte, 48)
	binary.BigEndian.PutUint32(b[0:], retSubmit)
	binary.BigEndian.PutUint32(b[4:], seq)
	binary.BigEndian.PutUint32(b[20:], uint32(status))
	binary.BigEndian.PutUint32(b[24:], uint32(actual))
	ss.w.Write(b)
	ss.w.Write(data)
}

func (ss *session) run() error {
	var h [48]byte
	for {
		if _, err := io.ReadFull(ss.r, h[:]); err != nil {
			return err
		}
		cmd := binary.BigEndian.Uint32(h[0:])
		seq := binary.BigEndian.Uint32(h[4:])
		dir := binary.BigEndian.Uint32(h[12:])
		ep := binary.BigEndian.Uint32(h[16:])
		if binary.BigEndian.Uint32(h[8:]) != ss.exp.devID() || dir > 1 || ep > 15 {
			return errors.New("gecersiz URB kimligi")
		}
		switch cmd {
		case cmdUnlink:
			target := binary.BigEndian.Uint32(h[20:])
			status := int32(0)
			for i, u := range ss.pendingIn {
				if u.seq == target {
					ss.pendingIn = append(ss.pendingIn[:i], ss.pendingIn[i+1:]...)
					status = connReset
					break
				}
			}
			b := make([]byte, 48)
			binary.BigEndian.PutUint32(b[0:], retUnlink)
			binary.BigEndian.PutUint32(b[4:], seq)
			binary.BigEndian.PutUint32(b[20:], uint32(status))
			ss.w.Write(b)
		case cmdSubmit:
			length := int32(binary.BigEndian.Uint32(h[24:]))
			if length < 0 || length > maxTransfer {
				return fmt.Errorf("gecersiz aktarim uzunlugu %d", length)
			}
			var out []byte
			if dir == 0 && length > 0 {
				out = make([]byte, length)
				if _, err := io.ReadFull(ss.r, out); err != nil {
					return err
				}
			}
			switch {
			case ep == 0:
				data, status := ss.control(h[40:48], int(length))
				if dir == 1 {
					ss.reply(seq, status, data, len(data))
				} else {
					ss.reply(seq, status, nil, len(out))
				}
			case ep == 1 && dir == 1 && ss.config != 0:
				ss.pendingIn = append(ss.pendingIn, inURB{seq, int(length)})
			case ep == 2 && dir == 0 && ss.config != 0:
				ss.bulkOut(out)
				ss.reply(seq, 0, nil, len(out))
			default:
				ss.reply(seq, stall, nil, 0)
			}
		default:
			return fmt.Errorf("bilinmeyen komut %d", cmd)
		}
		ss.pump()
		if ss.r.Buffered() == 0 {
			if err := ss.w.Flush(); err != nil {
				return err
			}
		}
	}
}

// pump bekleyen IN isteklerini hazir aktarimlarla eslestirir.
func (ss *session) pump() {
	for len(ss.pendingIn) > 0 && len(ss.ready) > 0 {
		u := ss.pendingIn[0]
		item := ss.ready[0]
		n := len(item)
		if n > u.length {
			n = u.length
		}
		ss.reply(u.seq, 0, item[:n], n)
		ss.pendingIn = ss.pendingIn[1:]
		if n == len(item) {
			ss.ready = ss.ready[1:]
		} else {
			ss.ready[0] = item[n:]
		}
	}
}

func (ss *session) resetBOT() {
	ss.ready, ss.outRemaining, ss.outCSW = nil, 0, nil
}

func (ss *session) control(setup []byte, length int) ([]byte, int32) {
	bm, req := setup[0], setup[1]
	value := binary.LittleEndian.Uint16(setup[2:])
	index := binary.LittleEndian.Uint16(setup[4:])
	limit := int(binary.LittleEndian.Uint16(setup[6:]))
	if length < limit {
		limit = length
	}
	in := func(b []byte) ([]byte, int32) {
		if len(b) > limit {
			b = b[:limit]
		}
		return b, 0
	}
	switch {
	case bm == 0x80 && req == 6: // GET_DESCRIPTOR
		switch value >> 8 {
		case 1:
			return in(ss.exp.deviceDescriptor())
		case 2:
			return in(configDescriptor)
		case 3:
			if d := ss.exp.stringDescriptor(byte(value)); d != nil {
				return in(d)
			}
		}
	case bm == 0x00 && req == 9 && value <= 1: // SET_CONFIGURATION
		ss.config = byte(value)
		ss.resetBOT()
		return nil, 0
	case bm == 0x80 && req == 8: // GET_CONFIGURATION
		return in([]byte{ss.config})
	case bm == 0x00 && req == 5: // SET_ADDRESS
		return nil, 0
	case (bm == 0x80 || bm == 0x81 || bm == 0x82) && req == 0: // GET_STATUS
		return in([]byte{0, 0})
	case bm == 0x81 && req == 10 && index == 0: // GET_INTERFACE
		return in([]byte{0})
	case bm == 0x01 && req == 11 && index == 0 && value == 0: // SET_INTERFACE
		return nil, 0
	case bm == 0x02 && req == 1 && value == 0: // CLEAR_FEATURE(ENDPOINT_HALT)
		return nil, 0
	case bm == 0xA1 && req == 0xFE && index == 0: // GET MAX LUN
		return in([]byte{0})
	case bm == 0x21 && req == 0xFF && index == 0: // Bulk-Only Mass Storage Reset
		ss.resetBOT()
		return nil, 0
	}
	return nil, stall
}

func csw(tag, residue uint32, ok bool) []byte {
	b := make([]byte, 13)
	binary.LittleEndian.PutUint32(b[0:], cswSignature)
	binary.LittleEndian.PutUint32(b[4:], tag)
	binary.LittleEndian.PutUint32(b[8:], residue)
	if !ok {
		b[12] = 1
	}
	return b
}

func (ss *session) bulkOut(data []byte) {
	if ss.outRemaining > 0 { // yazma girisiminin verisi: atilir
		if uint32(len(data)) >= ss.outRemaining {
			ss.outRemaining = 0
			ss.ready = append(ss.ready, ss.outCSW)
			ss.outCSW = nil
		} else {
			ss.outRemaining -= uint32(len(data))
		}
		return
	}
	if len(data) != 31 || binary.LittleEndian.Uint32(data[0:]) != cbwSignature {
		ss.srv.log("gecersiz_cbw", "uzunluk", len(data))
		return
	}
	tag := binary.LittleEndian.Uint32(data[4:])
	xfer := binary.LittleEndian.Uint32(data[8:])
	dirIn := data[12]&0x80 != 0
	cdb := make([]byte, 16)
	copy(cdb, data[15:31])
	resp, ok := []byte(nil), false
	if data[13]&0x0F == 0 { // yalniz LUN 0
		resp, ok = ss.scsi.exec(cdb, xfer)
	} else {
		ss.scsi.sense = senseInvalidField
	}
	switch {
	case xfer == 0:
		ss.ready = append(ss.ready, csw(tag, 0, ok))
	case dirIn:
		if uint32(len(resp)) > xfer {
			resp = resp[:xfer]
		}
		residue := xfer - uint32(len(resp))
		if len(resp) == 0 { // veri yok: dolgu verisi gonderilir, kalan = tum uzunluk
			if xfer > maxDataIn {
				xfer = maxDataIn
			}
			resp = make([]byte, xfer)
		}
		ss.ready = append(ss.ready, resp, csw(tag, residue, ok))
	default: // veri-cikis: yazma girisimi ya da desteklenmeyen komut
		ss.outRemaining = xfer
		ss.outCSW = csw(tag, xfer, ok)
	}
}
