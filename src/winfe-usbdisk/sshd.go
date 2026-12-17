package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/crypto/ssh"
)

// Gomulu SSH sunucusu (hedef/WinFE): uzaktan tani icin.
//   - Yalniz acik anahtarla giris (exe yanindaki authorized_keys); parola yok.
//   - Yalniz eslesmis IP'den baglanti kabul edilir.
//   - Calistirilan her komut gunluge yazilir.
// Komutlar SYSTEM yetkisiyle calisir; yazma korumasi WinFE'nin disk politikasina dayanir,
// bu yuzden uzaktan yalniz okuyan komutlar calistirilmalidir.

const sshPort = 2222

func startSSH(a *Agent, logf func(string)) {
	exe, _ := os.Executable()
	path := filepath.Join(filepath.Dir(exe), "authorized_keys")
	data, err := os.ReadFile(path)
	if err != nil {
		logf("SSH kapali: authorized_keys yok (" + path + ")")
		return
	}
	izinli := map[string]bool{}
	for len(data) > 0 {
		k, _, _, rest, err := ssh.ParseAuthorizedKey(data)
		if err != nil {
			break
		}
		izinli[string(k.Marshal())] = true
		data = rest
	}
	if len(izinli) == 0 {
		logf("SSH kapali: authorized_keys icinde gecerli anahtar yok")
		return
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		logf("SSH kapali: " + err.Error())
		return
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		logf("SSH kapali: " + err.Error())
		return
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if izinli[string(k.Marshal())] {
				return nil, nil
			}
			return nil, fmt.Errorf("anahtar taninmiyor")
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", sshPort))
	if err != nil {
		logf("SSH kapali: " + err.Error())
		return
	}
	logf(fmt.Sprintf("SSH hazir: TCP %d, sunucu anahtari %s", sshPort, ssh.FingerprintSHA256(signer.PublicKey())))
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
			if !a.isAllowed(host) {
				logf("SSH baglantisi reddedildi (eslesmemis adres): " + host)
				c.Close()
				continue
			}
			go sshConn(c, cfg, host, logf)
		}
	}()
}

func sshConn(c net.Conn, cfg *ssh.ServerConfig, host string, logf func(string)) {
	defer c.Close()
	conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		logf("SSH girisi basarisiz " + host + ": " + err.Error())
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "yalniz session")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go sshSession(ch, creqs, host, logf)
	}
}

func sshSession(ch ssh.Channel, reqs <-chan *ssh.Request, host string, logf func(string)) {
	defer ch.Close()
	for req := range reqs {
		switch req.Type {
		case "exec", "shell":
			komut := ""
			if req.Type == "exec" && len(req.Payload) >= 4 {
				n := binary.BigEndian.Uint32(req.Payload)
				if int(n) <= len(req.Payload)-4 {
					komut = string(req.Payload[4 : 4+n])
				}
			}
			req.Reply(true, nil)
			logf(fmt.Sprintf("SSH %s komut: %s", host, komut))
			cmd := exec.Command("cmd.exe")
			if komut == "" {
				cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000, CmdLine: "cmd.exe /q"}
			} else {
				cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000, CmdLine: "cmd.exe /d /c " + komut}
			}
			cmd.Stdout, cmd.Stderr = ch, ch.Stderr()
			in, _ := cmd.StdinPipe()
			go func() { io.Copy(in, ch); in.Close() }()
			kod := uint32(0)
			if err := cmd.Run(); err != nil {
				kod = 1
				if ee, ok := err.(*exec.ExitError); ok {
					kod = uint32(ee.ExitCode())
				} else {
					fmt.Fprintln(ch.Stderr(), "calistirilamadi:", err)
				}
			}
			var st [4]byte
			binary.BigEndian.PutUint32(st[:], kod)
			ch.SendRequest("exit-status", false, st[:])
			return
		case "env":
			req.Reply(true, nil)
		default: // pty-req, subsystem vb. desteklenmez
			req.Reply(false, nil)
		}
	}
}
