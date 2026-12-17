package main

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// Bagimliliksiz, kucuk Win32 arayuz yardimcilari.

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassEx  = user32.NewProc("RegisterClassExW")
	pCreateWindowEx   = user32.NewProc("CreateWindowExW")
	pDefWindowProc    = user32.NewProc("DefWindowProcW")
	pGetMessage       = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessage  = user32.NewProc("DispatchMessageW")
	pIsDialogMessage  = user32.NewProc("IsDialogMessageW")
	pPostQuitMessage  = user32.NewProc("PostQuitMessage")
	pPostMessage      = user32.NewProc("PostMessageW")
	pSendMessage      = user32.NewProc("SendMessageW")
	pSetWindowText    = user32.NewProc("SetWindowTextW")
	pGetWindowText    = user32.NewProc("GetWindowTextW")
	pGetWindowTextLen = user32.NewProc("GetWindowTextLengthW")
	pLoadCursor       = user32.NewProc("LoadCursorW")
	pEnableWindow     = user32.NewProc("EnableWindow")
	pShowWindow       = user32.NewProc("ShowWindow")
	pCreateFont       = gdi32.NewProc("CreateFontW")
	pGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	pFreeConsole      = kernel32.NewProc("FreeConsole")
	pSetFocus         = user32.NewProc("SetFocus")
	pSetForeground    = user32.NewProc("SetForegroundWindow")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
)

const (
	wsOverlapped = 0x00CA0000 // caption + sysmenu + minimize
	wsMinBox     = 0x00020000
	wsVisible    = 0x10000000
	wsChild      = 0x40000000
	wsTabStop    = 0x00010000
	wsVScroll    = 0x00200000
	wsBorder     = 0x00800000
	wsExClient   = 0x00000200
	wsExCtlPar   = 0x00010000

	lbsNotify      = 0x0001
	lbsNoIntHeight = 0x0100
	esPassword     = 0x0020
	esAutoHScroll  = 0x0080
	esMultiline    = 0x0004
	esReadOnly     = 0x0800
	esAutoVScroll  = 0x0040
	ssCenter       = 0x0001

	wmDestroy  = 0x0002
	wmSetFont  = 0x0030
	wmCommand  = 0x0111
	wmApp      = 0x8000
	lbAdd      = 0x0180
	lbReset    = 0x0184
	lbSetCur   = 0x0186
	lbGetCur   = 0x0188
	emSetSel   = 0x00B1
	emReplace  = 0x00C2
	emLimit    = 0x00C5
	lbnSelChg  = 1
	bnClicked  = 0
	swShow     = 5
	maxLogChar = 60000
)

type wndClassEx struct {
	cbSize, style                      uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x, y    int32
	private uint32
}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

type window struct {
	hwnd     uintptr
	first    uintptr // pencere acilinca odaklanacak denetim
	font     uintptr
	onCmd    func(id, code int)
	mu       sync.Mutex
	queue    []func()
	lastText map[uintptr]string
}

func newFont(height int32, weight uintptr) uintptr { return newFontAd(height, weight, "Segoe UI") }

func newFontAd(height int32, weight uintptr, ad string) uintptr {
	h, _, _ := pCreateFont.Call(uintptr(uint32(height)), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 0, 0, uintptr(unsafe.Pointer(u16(ad))))
	return h
}

// createWindow ana pencereyi olusturur. Cagiran is parcacigi mesaj dongusunu de calistirmalidir.
func createWindow(title string, w, h int32, onCmd func(id, code int)) *window {
	runtime.LockOSThread()
	pFreeConsole.Call()
	win := &window{onCmd: onCmd, lastText: map[uintptr]string{}}
	inst, _, _ := pGetModuleHandle.Call(0)
	cursor, _, _ := pLoadCursor.Call(0, 32512)
	cls := u16("WinFEUzakDisk")
	wc := wndClassEx{wndProc: syscall.NewCallback(func(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case wmCommand:
			if win.onCmd != nil {
				win.onCmd(int(wp&0xFFFF), int(wp>>16&0xFFFF))
			}
			return 0
		case wmApp:
			win.mu.Lock()
			q := win.queue
			win.queue = nil
			win.mu.Unlock()
			for _, f := range q {
				f()
			}
			return 0
		case wmDestroy:
			pPostQuitMessage.Call(0)
			return 0
		}
		r, _, _ := pDefWindowProc.Call(hwnd, uintptr(msg), wp, lp)
		return r
	}), instance: inst, cursor: cursor, background: 16, className: cls}
	// exe'ye gomulu ikon (kaynak kimligi 1; rsrc_windows_amd64.syso). Kaynak yoksa 0 doner, varsayilan ikon kalir.
	wc.icon, _, _ = user32.NewProc("LoadIconW").Call(inst, 1)
	wc.iconSm = wc.icon
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	win.font = newFont(-15, 400)
	win.hwnd, _, _ = pCreateWindowEx.Call(wsExCtlPar, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16(title))),
		wsOverlapped|wsMinBox, 0x80000000, 0x80000000, uintptr(w), uintptr(h), 0, 0, inst, 0)
	return win
}

func (w *window) add(class, text string, style, exStyle uintptr, x, y, cw, ch int32, id int) uintptr {
	h, _, _ := pCreateWindowEx.Call(exStyle, uintptr(unsafe.Pointer(u16(class))), uintptr(unsafe.Pointer(u16(text))),
		wsChild|wsVisible|style, uintptr(x), uintptr(y), uintptr(cw), uintptr(ch), w.hwnd, uintptr(id), 0, 0)
	pSendMessage.Call(h, wmSetFont, w.font, 1)
	return h
}

func (w *window) label(text string, x, y, cw, ch int32) uintptr {
	return w.add("STATIC", text, 0, 0, x, y, cw, ch, 0)
}
func (w *window) button(text string, x, y, cw, ch int32, id int) uintptr {
	return w.add("BUTTON", text, wsTabStop, 0, x, y, cw, ch, id)
}
func (w *window) listbox(x, y, cw, ch int32, id int) uintptr {
	return w.add("LISTBOX", "", wsTabStop|wsVScroll|lbsNotify|lbsNoIntHeight, wsExClient, x, y, cw, ch, id)
}
func (w *window) edit(x, y, cw, ch int32, id int, style uintptr) uintptr {
	return w.add("EDIT", "", wsTabStop|esAutoHScroll|style, wsExClient, x, y, cw, ch, id)
}
func (w *window) logbox(x, y, cw, ch int32) uintptr {
	h := w.add("EDIT", "", wsVScroll|esMultiline|esReadOnly|esAutoVScroll, wsExClient, x, y, cw, ch, 0)
	pSendMessage.Call(h, emLimit, 0, 0)
	return h
}

// post, f'yi arayuz is parcaciginda calistirir (her is parcacigindan cagrilabilir).
func (w *window) post(f func()) {
	w.mu.Lock()
	w.queue = append(w.queue, f)
	w.mu.Unlock()
	pPostMessage.Call(w.hwnd, wmApp, 0, 0)
}

// focus klavye odagini bir denetime verir (fare olmadan kullanim icin).
func (w *window) focus(h uintptr) { pSetFocus.Call(h) }

// toFront pencereyi one getirir.
func (w *window) toFront() {
	pSetWindowPos.Call(w.hwnd, ^uintptr(0), 0, 0, 0, 0, 0x0003) // HWND_TOPMOST, NOMOVE|NOSIZE
	pSetWindowPos.Call(w.hwnd, ^uintptr(1), 0, 0, 0, 0, 0x0003) // HWND_NOTOPMOST
	pSetForeground.Call(w.hwnd)
}

func (w *window) run() {
	pShowWindow.Call(w.hwnd, swShow)
	pShowWindow.Call(w.hwnd, 9) // SW_RESTORE: baslatici kucultulmus istese bile normal boyutta ac
	w.toFront()
	if w.first != 0 {
		pSetFocus.Call(w.first)
	}
	var m winMsg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if d, _, _ := pIsDialogMessage.Call(w.hwnd, uintptr(unsafe.Pointer(&m))); d != 0 {
			continue
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// setText yalniz metin degistiyse yazar (titremeyi onler).
func (w *window) setText(h uintptr, s string) {
	if w.lastText[h] == s {
		return
	}
	w.lastText[h] = s
	pSetWindowText.Call(h, uintptr(unsafe.Pointer(u16(s))))
}

func getText(h uintptr) string {
	n, _, _ := pGetWindowTextLen.Call(h)
	buf := make([]uint16, n+1)
	pGetWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func enable(h uintptr, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	pEnableWindow.Call(h, v)
}

func lbSel(h uintptr) int {
	r, _, _ := pSendMessage.Call(h, lbGetCur, 0, 0)
	return int(int32(r))
}

// setList liste icerigini yalniz degistiyse yeniler ve secimi korur.
func (w *window) setList(h uintptr, items []string) {
	key := ""
	for _, s := range items {
		key += s + "\n"
	}
	if w.lastText[h] == key && key != "" {
		return
	}
	w.lastText[h] = key
	sel := lbSel(h)
	pSendMessage.Call(h, lbReset, 0, 0)
	for _, s := range items {
		pSendMessage.Call(h, lbAdd, 0, uintptr(unsafe.Pointer(u16(s))))
	}
	if sel < 0 && len(items) > 0 { // klavye kullanimi: ilk satir secili gelir
		sel = 0
	}
	if sel >= 0 && sel < len(items) {
		pSendMessage.Call(h, lbSetCur, uintptr(sel), 0)
	}
}

func appendLog(h uintptr, line string) {
	n, _, _ := pGetWindowTextLen.Call(h)
	if n > maxLogChar {
		pSetWindowText.Call(h, uintptr(unsafe.Pointer(u16(""))))
		n = 0
	}
	pSendMessage.Call(h, emSetSel, n, n)
	pSendMessage.Call(h, emReplace, 0, uintptr(unsafe.Pointer(u16(line+"\r\n"))))
}

type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     uintptr
}

// runElevated bir programi yonetici olarak (UAC onayiyla) calistirir ve bitmesini bekler.
func runElevated(dosya, parametre string) error {
	sei := shellExecuteInfo{fMask: 0x00000040, lpVerb: u16("runas"), lpFile: u16(dosya), lpParameters: u16(parametre), nShow: 0}
	sei.cbSize = uint32(unsafe.Sizeof(sei))
	r, _, err := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		return fmt.Errorf("yonetici olarak calistirilamadi (UAC reddedilmis olabilir): %v", err)
	}
	if sei.hProcess != 0 {
		syscall.WaitForSingleObject(syscall.Handle(sei.hProcess), 180000)
		syscall.CloseHandle(syscall.Handle(sei.hProcess))
	}
	return nil
}

func utf16Decode(u []uint16) []rune { return []rune(syscall.UTF16ToString(append(u, 0))) }
