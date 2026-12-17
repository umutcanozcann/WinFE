package main

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func surecVar(ad string) bool {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(snap)
	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = syscall.Process32First(snap, &pe); err == nil; err = syscall.Process32Next(snap, &pe) {
		if strings.EqualFold(syscall.UTF16ToString(pe.ExeFile[:]), ad) {
			return true
		}
	}
	return false
}

// acilisiBekle: WinFE acilisinda once WinFE'nin kendi pencereleri (dil secimi, uyari, yazma koruma)
// gelir. Bu islev Protect.exe gorulene kadar (en cok 90 sn) ve sonra kapanana kadar bekler;
// boylece baglanti penceresi yazma koruma adimi bittikten sonra one gelir.
func acilisiBekle() {
	goruldu := false
	for i := 0; i < 90 && !goruldu; i++ {
		goruldu = surecVar("Protect.exe")
		time.Sleep(time.Second)
	}
	for goruldu && surecVar("Protect.exe") {
		time.Sleep(time.Second)
	}
	time.Sleep(2 * time.Second)
}
