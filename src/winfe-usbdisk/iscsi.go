package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Salt okunur iSCSI hedefi (RFC 7143, hata kurtarma duzeyi 0).
//   - Her disk ayri bir hedef (iqn...:diskN), LUN 0.
//   - Ayni anda cok komut (kuyruk) ve oturum basina cok baglanti (MCS) desteklenir.
//   - Yazma komutlari veri istenmeden (R2T gonderilmeden) DATA PROTECT ile reddedilir.
//   - Kimlik dogrulama yoktur; erisim, USB/IP ile ayni izin listesine (eslestirme) baglidir.

const (
	iscsiPort      = 3260
	iscsiWindow    = 128
	iscsiMaxConns  = 8
	iscsiMaxSegOut = 4 << 20

	opNopOut, opScsiCmd, opTaskMgmt, opLogin, opText, opLogout = 0x00, 0x01, 0x02, 0x03, 0x04, 0x06
	opNopIn, opScsiResp, opTaskResp, opLoginResp, opTextResp   = 0x20, 0x21, 0x22, 0x23, 0x24
	opDataIn, opLogoutResp                                     = 0x25, 0x26
)

type iscsiSession struct {
	mu       sync.Mutex
	tsih     uint16
	isid     [6]byte
	exp      *export
	expCmdSN uint32
	seen     map[uint32]bool
	conns    int
}

// cmdSeen gelen (hemen olmayan) komutun CmdSN'ini isler; ExpCmdSN bitisik alinanlar boyunca ilerler.
func (s *iscsiSession) cmdSeen(sn uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sn-s.expCmdSN >= 1<<31 { // eski/yinelenen
		return
	}
	s.seen[sn] = true
	for s.seen[s.expCmdSN] {
		delete(s.seen, s.expCmdSN)
		s.expCmdSN++
	}
}

func (s *iscsiSession) window() (exp, max uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expCmdSN, s.expCmdSN + iscsiWindow - 1
}

type iscsiServer struct {
	srv      *Server
	host     string
	logf     func(event string, kv ...any)
	mu       sync.Mutex
	sessions map[uint16]*iscsiSession
	nextTSIH uint16
}

// iqn: hedef adi diskin modeli ve seri numarasindan uretilir. Bilgisayar adina bagli degildir: WinFE her acilista
// yeni bir ad (minint-xxxx) aldigi icin ada bagli hedef adi, Windows baslaticisinda eski kayitlarin kalmasina yol aciyordu.
func (is *iscsiServer) iqn(e *export) string {
	t := strings.ToLower(strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, e.disk.Model+"-"+e.disk.Serial), "-"))
	for strings.Contains(t, "--") {
		t = strings.ReplaceAll(t, "--", "-")
	}
	if t == "" {
		t = fmt.Sprintf("disk%d", e.devnum)
	}
	return "iqn.2026-11.net.winfe:" + t
}

func startISCSI(srv *Server, addr string) (*iscsiServer, error) {
	host, _ := os.Hostname()
	host = strings.ToLower(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, host))
	is := &iscsiServer{srv: srv, host: host, logf: srv.log, sessions: map[uint16]*iscsiSession{}, nextTSIH: 1}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			h, _, _ := net.SplitHostPort(c.RemoteAddr().String())
			if srv.allowed != nil && !srv.allowed(h) {
				is.logf("iscsi_baglanti_reddedildi", "adres", h)
				c.Close()
				continue
			}
			go is.handle(c, h)
		}
	}()
	return is, nil
}

type iscsiConn struct {
	is        *iscsiServer
	c         net.Conn
	r         *bufio.Reader
	wmu       sync.Mutex
	statSN    uint32
	sess      *iscsiSession
	discovery bool
	maxSeg    int // baslaticinin MaxRecvDataSegmentLength degeri
	host      string
	cid       uint16
	wg        sync.WaitGroup
	sem       chan struct{}
}

func readPDU(r *bufio.Reader) (bhs [48]byte, data []byte, err error) {
	if _, err = io.ReadFull(r, bhs[:]); err != nil {
		return
	}
	ahs := int(bhs[4]) * 4
	n := int(bhs[5])<<16 | int(bhs[6])<<8 | int(bhs[7])
	if n > 16<<20 {
		err = errors.New("veri bolumu cok buyuk")
		return
	}
	if ahs > 0 {
		if _, err = r.Discard(ahs); err != nil {
			return
		}
	}
	if n > 0 {
		data = make([]byte, (n+3)&^3)
		if _, err = io.ReadFull(r, data); err != nil {
			return
		}
		data = data[:n]
	}
	return
}

var pad4 [4]byte

// send bir PDU yazar (wmu tutulurken cagrilir).
func (c *iscsiConn) send(bhs []byte, data []byte) error {
	bhs[5], bhs[6], bhs[7] = byte(len(data)>>16), byte(len(data)>>8), byte(len(data))
	bufs := net.Buffers{bhs}
	if len(data) > 0 {
		bufs = append(bufs, data)
		if p := (4 - len(data)%4) % 4; p > 0 {
			bufs = append(bufs, pad4[:p])
		}
	}
	_, err := bufs.WriteTo(c.c)
	return err
}

func parseKV(data []byte) [][2]string {
	var kv [][2]string
	for _, p := range strings.Split(string(data), "\x00") {
		if k, v, ok := strings.Cut(p, "="); ok {
			kv = append(kv, [2]string{k, v})
		}
	}
	return kv
}

func joinKV(kv [][2]string) []byte {
	var b []byte
	for _, p := range kv {
		b = append(b, p[0]+"="+p[1]...)
		b = append(b, 0)
	}
	return b
}

func minNum(v string, lim int) string {
	n, err := strconv.Atoi(v)
	if err != nil || n > lim {
		n = lim
	}
	return strconv.Itoa(n)
}

// negotiate: islemsel anahtarlara yanit uretir (yalniz baslaticinin onerdigi anahtarlar icin).
func (c *iscsiConn) negotiate(kv [][2]string) [][2]string {
	var out [][2]string
	for _, p := range kv {
		k, v := p[0], p[1]
		switch k {
		case "HeaderDigest", "DataDigest":
			out = append(out, [2]string{k, "None"})
		case "ErrorRecoveryLevel", "DefaultTime2Retain":
			out = append(out, [2]string{k, "0"})
		case "InitialR2T", "DataPDUInOrder", "DataSequenceInOrder":
			out = append(out, [2]string{k, "Yes"})
		case "ImmediateData":
			out = append(out, [2]string{k, "No"})
		case "MaxRecvDataSegmentLength":
			if n, err := strconv.Atoi(v); err == nil && n >= 512 {
				c.maxSeg = n
				if c.maxSeg > iscsiMaxSegOut {
					c.maxSeg = iscsiMaxSegOut
				}
			}
			out = append(out, [2]string{k, "65536"}) // bizim alabildigimiz (bildirim)
		case "MaxBurstLength":
			out = append(out, [2]string{k, minNum(v, 262144)})
		case "FirstBurstLength":
			out = append(out, [2]string{k, minNum(v, 65536)})
		case "MaxConnections":
			out = append(out, [2]string{k, minNum(v, iscsiMaxConns)})
		case "MaxOutstandingR2T":
			out = append(out, [2]string{k, "1"})
		case "DefaultTime2Wait":
			out = append(out, [2]string{k, v})
		case "InitiatorName", "InitiatorAlias", "SessionType", "TargetName", "AuthMethod":
		default:
			out = append(out, [2]string{k, "NotUnderstood"})
		}
	}
	return out
}

func (c *iscsiConn) loginResp(req [48]byte, flags byte, tsih uint16, class, detail byte, exp, max uint32, kv [][2]string) error {
	b := make([]byte, 48)
	b[0], b[1] = opLoginResp, flags
	copy(b[8:14], req[8:14])
	binary.BigEndian.PutUint16(b[14:], tsih)
	copy(b[16:20], req[16:20])
	binary.BigEndian.PutUint32(b[24:], c.statSN)
	c.statSN++
	binary.BigEndian.PutUint32(b[28:], exp)
	binary.BigEndian.PutUint32(b[32:], max)
	b[36], b[37] = class, detail
	return c.send(b, joinKV(kv))
}

// login oturum acma evresini yurutur; tam ozellik evresine gecilince nil doner.
func (c *iscsiConn) login() error {
	vals := map[string]string{}
	for {
		req, data, err := readPDU(c.r)
		if err != nil {
			return err
		}
		if req[0]&0x3F != opLogin {
			return fmt.Errorf("oturum acmadan once islem kodu %02x", req[0])
		}
		kv := parseKV(data)
		for _, p := range kv {
			vals[p[0]] = p[1]
		}
		csg, nsg, trans := req[1]>>2&3, req[1]&3, req[1]&0x80 != 0
		tsih := binary.BigEndian.Uint16(req[14:])
		cmdSN := binary.BigEndian.Uint32(req[24:])
		c.cid = binary.BigEndian.Uint16(req[20:])
		var out [][2]string
		if csg == 0 {
			if _, ok := vals["AuthMethod"]; ok {
				out = append(out, [2]string{"AuthMethod", "None"})
			}
		} else {
			out = c.negotiate(kv)
		}
		c.discovery = vals["SessionType"] == "Discovery"
		var exp *export
		if !c.discovery {
			for _, e := range c.is.srv.exports {
				if c.is.iqn(e) == vals["TargetName"] {
					exp = e
				}
			}
			if exp == nil {
				c.is.logf("iscsi_hedef_bulunamadi", "adres", c.host, "hedef", vals["TargetName"])
				return errors.Join(c.loginResp(req, 0, 0, 2, 3, cmdSN, cmdSN, nil), errors.New("hedef yok"))
			}
			out = append(out, [2]string{"TargetPortalGroupTag", "1"})
		}
		if !trans || nsg != 3 {
			flags := csg << 2
			if trans {
				flags |= 0x80 | nsg
			}
			if err := c.loginResp(req, flags, tsih, 0, 0, cmdSN, cmdSN+iscsiWindow-1, out); err != nil {
				return err
			}
			continue
		}
		// tam ozellik evresine gecis: oturumu olustur ya da var olana baglanti ekle
		c.is.mu.Lock()
		switch {
		case c.discovery:
			c.sess = &iscsiSession{expCmdSN: cmdSN, seen: map[uint32]bool{}, conns: 1}
		case tsih == 0:
			s := &iscsiSession{tsih: c.is.nextTSIH, exp: exp, expCmdSN: cmdSN, seen: map[uint32]bool{}, conns: 1}
			copy(s.isid[:], req[8:14])
			c.is.nextTSIH++
			if c.is.nextTSIH == 0 {
				c.is.nextTSIH = 1
			}
			c.is.sessions[s.tsih] = s
			c.sess = s
		default:
			s := c.is.sessions[tsih]
			if s == nil || s.exp != exp || string(s.isid[:]) != string(req[8:14]) {
				c.is.mu.Unlock()
				return errors.Join(c.loginResp(req, 0, 0, 2, 0x0A, cmdSN, cmdSN, nil), errors.New("oturum yok"))
			}
			s.mu.Lock()
			if s.conns >= iscsiMaxConns {
				s.mu.Unlock()
				c.is.mu.Unlock()
				return errors.Join(c.loginResp(req, 0, 0, 2, 6, cmdSN, cmdSN, nil), errors.New("cok fazla baglanti"))
			}
			s.conns++
			s.mu.Unlock()
			c.sess = s
		}
		c.is.mu.Unlock()
		e, m := c.sess.window()
		if !c.discovery {
			c.sess.mu.Lock()
			n := c.sess.conns
			c.sess.mu.Unlock()
			c.is.logf("iscsi_baglandi", "adres", c.host, "disk", exp.disk.Name, "hedef", c.is.iqn(exp),
				"oturum", c.sess.tsih, "baglanti_no", c.cid, "baglanti_sayisi", n, "parca", c.maxSeg)
		}
		return c.loginResp(req, 0x80|csg<<2|3, c.sess.tsih, 0, 0, e, m, out)
	}
}

func (is *iscsiServer) handle(nc net.Conn, host string) {
	defer nc.Close()
	if tc, ok := nc.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
		tc.SetKeepAlive(true)
		tc.SetKeepAlivePeriod(30 * time.Second)
		tc.SetWriteBuffer(4 << 20)
	}
	c := &iscsiConn{is: is, c: nc, r: bufio.NewReaderSize(nc, 256<<10), maxSeg: 8192, host: host, sem: make(chan struct{}, 32)}
	nc.SetReadDeadline(time.Now().Add(15 * time.Second))
	if err := c.login(); err != nil {
		return
	}
	nc.SetReadDeadline(time.Time{})
	if !c.discovery {
		atomic.AddInt32(&c.sess.exp.iscsiConns, 1)
	}
	err := c.fullFeature()
	c.wg.Wait()
	if c.discovery {
		return
	}
	atomic.AddInt32(&c.sess.exp.iscsiConns, -1)
	c.sess.mu.Lock()
	c.sess.conns--
	kalan := c.sess.conns
	c.sess.mu.Unlock()
	if kalan == 0 {
		is.mu.Lock()
		delete(is.sessions, c.sess.tsih)
		is.mu.Unlock()
	}
	is.logf("iscsi_ayrildi", "adres", host, "disk", c.sess.exp.disk.Name, "baglanti_no", c.cid, "kalan_baglanti", kalan,
		"neden", fmt.Sprint(err), "okunan_bayt", atomic.LoadUint64(&is.srv.stats.ReadBytes),
		"reddedilen_yazma", atomic.LoadUint64(&is.srv.stats.WriteRejected))
}

// hdr ortak yanit basligini doldurur: ITT, StatSN (statlu ise), ExpCmdSN, MaxCmdSN.
func (c *iscsiConn) hdr(op, flags byte, itt []byte, withStat bool) []byte {
	b := make([]byte, 48)
	b[0], b[1] = op, flags
	copy(b[16:20], itt)
	if withStat {
		binary.BigEndian.PutUint32(b[24:], c.statSN)
		c.statSN++
	}
	e, m := c.sess.window()
	binary.BigEndian.PutUint32(b[28:], e)
	binary.BigEndian.PutUint32(b[32:], m)
	return b
}

func (c *iscsiConn) fullFeature() error {
	for {
		req, data, err := readPDU(c.r)
		if err != nil {
			return err
		}
		op := req[0] & 0x3F
		if req[0]&0x40 == 0 && op != opLogin {
			c.sess.cmdSeen(binary.BigEndian.Uint32(req[24:]))
		}
		switch op {
		case opNopOut:
			if binary.BigEndian.Uint32(req[16:]) == 0xFFFFFFFF {
				continue
			}
			c.wmu.Lock()
			b := c.hdr(opNopIn, 0x80, req[16:20], true)
			copy(b[8:16], req[8:16])
			binary.BigEndian.PutUint32(b[20:], 0xFFFFFFFF)
			err = c.send(b, data)
			c.wmu.Unlock()
		case opScsiCmd:
			if c.discovery {
				return errors.New("kesif oturumunda SCSI komutu")
			}
			c.sem <- struct{}{}
			c.wg.Add(1)
			go func(req [48]byte) {
				defer func() { <-c.sem; c.wg.Done() }()
				c.scsi(req)
			}(req)
		case opTaskMgmt:
			c.wmu.Lock()
			err = c.send(c.hdr(opTaskResp, 0x80, req[16:20], true), nil)
			c.wmu.Unlock()
		case opText:
			var out []byte
			for _, p := range parseKV(data) {
				if p[0] == "SendTargets" {
					addr := c.c.LocalAddr().String()
					for _, e := range c.is.srv.exports {
						out = append(out, joinKV([][2]string{{"TargetName", c.is.iqn(e)}, {"TargetAddress", addr + ",1"}})...)
					}
				}
			}
			c.wmu.Lock()
			b := c.hdr(opTextResp, 0x80, req[16:20], true)
			binary.BigEndian.PutUint32(b[20:], 0xFFFFFFFF)
			err = c.send(b, out)
			c.wmu.Unlock()
		case opLogout:
			c.wg.Wait()
			c.wmu.Lock()
			c.send(c.hdr(opLogoutResp, 0x80, req[16:20], true), nil)
			c.wmu.Unlock()
			return errors.New("oturum kapatildi")
		default:
			return fmt.Errorf("desteklenmeyen islem kodu %02x", op)
		}
		if err != nil {
			return err
		}
	}
}

// scsi bir SCSI komutunu yurutur ve yanitini ayni baglantidan gonderir.
func (c *iscsiConn) scsi(req [48]byte) {
	edtl := binary.BigEndian.Uint32(req[20:])
	okuma := req[1]&0x40 != 0
	var st Stats
	t := scsiTarget{disk: c.sess.exp.disk, stats: &st, log: c.is.logf}
	var data []byte
	ok := false
	if req[8] == 0 && req[9] == 0 { // yalniz LUN 0
		data, ok = t.exec(req[32:48], edtl)
	} else {
		t.sense = sense{0x05, 0x25, 0x00} // LOGICAL UNIT NOT SUPPORTED
	}
	g := &c.is.srv.stats
	atomic.AddUint64(&g.ReadCmds, st.ReadCmds)
	atomic.AddUint64(&g.ReadBytes, st.ReadBytes)
	atomic.AddUint64(&g.WriteRejected, st.WriteRejected)
	atomic.AddUint64(&g.ReadErrors, st.ReadErrors)
	atomic.AddUint64(&g.UnknownCmds, st.UnknownCmds)

	c.wmu.Lock()
	defer c.wmu.Unlock()
	if ok && okuma && len(data) > 0 {
		if uint32(len(data)) > edtl {
			data = data[:edtl]
		}
		kalan := edtl - uint32(len(data))
		for off, sn := 0, uint32(0); off < len(data); sn++ {
			n := len(data) - off
			if n > c.maxSeg {
				n = c.maxSeg
			}
			son := off+n == len(data)
			var b []byte
			if son {
				flags := byte(0x81) // F + S (durum bu PDU'da)
				if kalan > 0 {
					flags |= 0x02 // U
				}
				b = c.hdr(opDataIn, flags, req[16:20], true)
				binary.BigEndian.PutUint32(b[44:], kalan)
			} else {
				b = c.hdr(opDataIn, 0, req[16:20], false)
			}
			copy(b[8:16], req[8:16])
			binary.BigEndian.PutUint32(b[20:], 0xFFFFFFFF)
			binary.BigEndian.PutUint32(b[36:], sn)
			binary.BigEndian.PutUint32(b[40:], uint32(off))
			if c.send(b, data[off:off+n]) != nil {
				return
			}
			off += n
		}
		return
	}
	flags := byte(0x80)
	if okuma && edtl > 0 {
		flags |= 0x02 // U: beklenen veri gonderilmedi
	}
	b := c.hdr(opScsiResp, flags, req[16:20], true)
	if okuma && edtl > 0 {
		binary.BigEndian.PutUint32(b[44:], edtl)
	}
	var seg []byte
	if !ok {
		b[3] = 0x02 // CHECK CONDITION
		seg = make([]byte, 2+18)
		seg[1] = 18
		seg[2], seg[4], seg[9], seg[14], seg[15] = 0x70, t.sense.key, 10, t.sense.asc, t.sense.ascq
	}
	c.send(b, seg)
}
