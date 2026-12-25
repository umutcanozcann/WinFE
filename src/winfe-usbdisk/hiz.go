package main

import (
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Darbogaz ayrimi icin olcum kipleri (yalniz okur):
//   -disk-hiz N            : fiziksel disk N'yi yerelde sirali okur (ag yok)
//   -ag-hiz-sun -allow IP  : TCP 3262'de baglanan istemciye sifir baytlari yollar (disk yok)
//   -ag-hiz-al IP -akis K  : K baglantiyla alir, toplam hizi yazar

const agHizPort = 3262

func diskHiz(n int, sure time.Duration) {
	d, err := openPhysical(n)
	if err != nil {
		fmt.Println("HATA:", err)
		return
	}
	defer d.Close()
	for _, blok := range []int{64 << 10, 1 << 20, 4 << 20} {
		buf := make([]byte, blok)
		off := d.Size / 4 / (1 << 20) * (1 << 20)
		var top int64
		t0 := time.Now()
		for time.Since(t0) < sure {
			if off+int64(blok) > d.Size {
				off = 0
			}
			k, err := d.r.ReadAt(buf, off)
			if err != nil && err != io.EOF {
				fmt.Println("HATA:", err)
				return
			}
			top += int64(k)
			off += int64(k)
		}
		s := time.Since(t0).Seconds()
		fmt.Printf("disk=%d %s blok=%d: %d bayt / %.1f sn = %.1f MB/sn\n", n, d.Model, blok, top, s, float64(top)/1e6/s)
	}
}

func agHizSun(izinli string) {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", agHizPort))
	if err != nil {
		fmt.Println("HATA:", err)
		return
	}
	fmt.Println("ag hiz sunucusu dinliyor:", agHizPort)
	buf := make([]byte, 1<<20)
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		if izinli != "" && host != izinli {
			c.Close()
			continue
		}
		go func() {
			defer c.Close()
			t0 := time.Now()
			for time.Since(t0) < 60*time.Second {
				if _, err := c.Write(buf); err != nil {
					return
				}
			}
		}()
	}
}

func agHizAl(ip string, akis int, sure time.Duration) {
	var top atomic.Int64
	var wg sync.WaitGroup
	t0 := time.Now()
	for i := 0; i < akis; i++ {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", ip, agHizPort), 5*time.Second)
		if err != nil {
			fmt.Println("HATA:", err)
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer c.Close()
			buf := make([]byte, 1<<20)
			for time.Since(t0) < sure {
				c.SetReadDeadline(time.Now().Add(3 * time.Second))
				k, err := c.Read(buf)
				top.Add(int64(k))
				if err != nil {
					return
				}
			}
		}()
	}
	wg.Wait()
	s := time.Since(t0).Seconds()
	fmt.Printf("ag ham hiz: akis=%d %d bayt / %.1f sn = %.1f MB/sn (%.0f Mbit/sn)\n", akis, top.Load(), s,
		float64(top.Load())/1e6/s, float64(top.Load())*8/1e6/s)
}

// okuHiz: fiziksel disk N'yi "is" adet es zamanli istekle sirali okur (kuyruk derinligi olcumu).
// Her is parcacigi sirayla bir sonraki blogu alir; boylece okuma sirali kalir ama ayni anda "is" istek ucar.
func okuHiz(n int, is int, blok int, sure time.Duration) {
	d, err := openPhysical(n)
	if err != nil {
		fmt.Println("HATA:", err)
		return
	}
	defer d.Close()
	var sonraki, top atomic.Int64
	sonraki.Store(d.Size / 4 / (1 << 20) * (1 << 20))
	var hata atomic.Value
	var wg sync.WaitGroup
	t0 := time.Now()
	for i := 0; i < is; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Her is parcacigi kendi tanimlayicisini acar: es zamanli olmayan tek tanimlayicida
			// Windows okumalari siraya sokar ve istekler ayni anda gitmez.
			dd, err := openPhysical(n)
			if err != nil {
				hata.Store(err.Error())
				return
			}
			defer dd.Close()
			buf := make([]byte, blok)
			for time.Since(t0) < sure {
				off := sonraki.Add(int64(blok)) - int64(blok)
				if off+int64(blok) > d.Size {
					return
				}
				k, err := dd.r.ReadAt(buf, off)
				top.Add(int64(k))
				if err != nil {
					hata.Store(err.Error())
					return
				}
			}
		}()
	}
	wg.Wait()
	s := time.Since(t0).Seconds()
	h := ""
	if v := hata.Load(); v != nil {
		h = " HATA: " + v.(string)
	}
	fmt.Printf("oku disk=%d es_zamanli=%d blok=%d: %d bayt / %.1f sn = %.1f MB/sn%s\n", n, is, blok, top.Load(), s, float64(top.Load())/1e6/s, h)
}
