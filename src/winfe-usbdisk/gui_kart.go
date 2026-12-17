package main

import (
	"net"
	"sync"
	"syscall"
	"unsafe"
)

// Kart duzeni icin kendi cizilen alt pencere ("tuval"). Yalniz inceleme penceresi kullanir; ortak pencere
// sinifina (createWindow) dokunmaz. Cizim cift tamponludur; firca, kalem ve yazi tipleri bir kez olusturulur.

var (
	pBeginPaint     = user32.NewProc("BeginPaint")
	pEndPaint       = user32.NewProc("EndPaint")
	pGetClientRect  = user32.NewProc("GetClientRect")
	pInvalidateRect = user32.NewProc("InvalidateRect")
	pFillRect       = user32.NewProc("FillRect")
	pDrawText       = user32.NewProc("DrawTextW")
	pGetSysColor    = user32.NewProc("GetSysColor")
	pCompatDC       = gdi32.NewProc("CreateCompatibleDC")
	pCompatBitmap   = gdi32.NewProc("CreateCompatibleBitmap")
	pSelectObject   = gdi32.NewProc("SelectObject")
	pDeleteObject   = gdi32.NewProc("DeleteObject")
	pDeleteDC       = gdi32.NewProc("DeleteDC")
	pBitBlt         = gdi32.NewProc("BitBlt")
	pSolidBrush     = gdi32.NewProc("CreateSolidBrush")
	pCreatePen      = gdi32.NewProc("CreatePen")
	pRoundRect      = gdi32.NewProc("RoundRect")
	pSetBkMode      = gdi32.NewProc("SetBkMode")
	pSetTextColor   = gdi32.NewProc("SetTextColor")
	pTextExtent     = gdi32.NewProc("GetTextExtentPoint32W")
)

const (
	wmPaint       = 0x000F
	wmEraseBkgnd  = 0x0014
	wsClipSibling = 0x04000000

	dtSol     = 0x0000
	dtOrta    = 0x0001
	dtSag     = 0x0002
	dtTekSat  = 0x0020 | 0x0004 | 0x0800 // SINGLELINE | VCENTER | NOPREFIX
	dtKisalt  = 0x8000                   // END_ELLIPSIS
	renkYok   = ^uintptr(0)
	tuvalSinf = "WinFETuval"
)

type gdiRect struct{ l, t, r, b int32 }

func renk(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

// Sabit (acik) renkler.
var (
	rKart      = renk(255, 255, 255)
	rKenar     = renk(220, 224, 230)
	rKenarSec  = renk(15, 108, 189)
	rYazi      = renk(32, 32, 32)
	rSoluk     = renk(96, 96, 96)
	rCokSoluk  = renk(150, 150, 150)
	rYesilZ    = renk(223, 246, 221)
	rYesilY    = renk(14, 112, 14)
	rGriZ      = renk(235, 235, 235)
	rGriY      = renk(80, 80, 80)
	rSariZ     = renk(255, 244, 206)
	rSariY     = renk(131, 86, 0)
	rKirmiziZ  = renk(253, 231, 233)
	rKirmiziY  = renk(164, 38, 44)
	rKartSoluk = renk(246, 246, 246)
	rZemin     = renk(243, 245, 248) // pencere zemini
	rSeciliZ   = renk(236, 244, 255) // secili satir
)

// gdiArac: bir kez olusturulup pencere kapanana kadar tutulan GDI nesneleri (sizinti olmamasi icin).
var gdiArac struct {
	once                                sync.Once
	normal, kalin, kucuk, buyuk, baslik uintptr
	mu                                  sync.Mutex
	firca, kalem                        map[uintptr]uintptr
	zemin                               uintptr
}

func gdiHazirla() {
	gdiArac.once.Do(func() {
		gdiArac.normal = newFont(-15, 400)
		gdiArac.kalin = newFont(-16, 600)
		gdiArac.kucuk = newFont(-13, 400)
		gdiArac.baslik = newFont(-14, 600)
		gdiArac.buyuk = newFont(-24, 600)
		gdiArac.firca = map[uintptr]uintptr{}
		gdiArac.kalem = map[uintptr]uintptr{}
		gdiArac.zemin, _, _ = pGetSysColor.Call(15) // COLOR_BTNFACE: ana pencerenin zemini
	})
}

func firca(r uintptr) uintptr {
	gdiArac.mu.Lock()
	defer gdiArac.mu.Unlock()
	if h, ok := gdiArac.firca[r]; ok {
		return h
	}
	h, _, _ := pSolidBrush.Call(r)
	gdiArac.firca[r] = h
	return h
}

func kalem(r uintptr) uintptr {
	gdiArac.mu.Lock()
	defer gdiArac.mu.Unlock()
	if h, ok := gdiArac.kalem[r]; ok {
		return h
	}
	h, _, _ := pCreatePen.Call(0, 1, r)
	gdiArac.kalem[r] = h
	return h
}

// cizici bir boyama sirasinda tampon DC'ye cizer.
type cizici struct {
	dc     uintptr
	w, h   int32
	ox, oy int32 // bolge baslangici (bolge ile cizilen alt alanlar kendi koordinatlarini kullanir)
}

// bolge, (x, y) baslangicli w x h alt alani kendi koordinatlariyla cizdirir.
func (c *cizici) bolge(x, y, w, h int32, f func(c *cizici)) {
	f(&cizici{dc: c.dc, w: w, h: h, ox: c.ox + x, oy: c.oy + y})
}

// yaziCok: kelime kaydirmali, cok satirli yazi (ust sola hizali).
func (c *cizici) yaziCok(s string, font, r uintptr, x, y, w, h int32) {
	if s == "" {
		return
	}
	x, y = x+c.ox, y+c.oy
	eski, _, _ := pSelectObject.Call(c.dc, font)
	pSetTextColor.Call(c.dc, r)
	rc := gdiRect{x, y, x + w, y + h}
	pDrawText.Call(c.dc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), 0x0010|0x0800) // WORDBREAK | NOPREFIX
	pSelectObject.Call(c.dc, eski)
}

// kutu yuvarlak koseli dolu dikdortgen cizer (kenar renkYok ise kenarsiz).
func (c *cizici) kutu(x, y, w, h int32, dolgu, kenar uintptr, yuvarlak int32) {
	if kenar == renkYok {
		kenar = dolgu
	}
	x, y = x+c.ox, y+c.oy
	eskiF, _, _ := pSelectObject.Call(c.dc, firca(dolgu))
	eskiK, _, _ := pSelectObject.Call(c.dc, kalem(kenar))
	pRoundRect.Call(c.dc, uintptr(x), uintptr(y), uintptr(x+w), uintptr(y+h), uintptr(yuvarlak), uintptr(yuvarlak))
	pSelectObject.Call(c.dc, eskiK)
	pSelectObject.Call(c.dc, eskiF)
}

func (c *cizici) yazi(s string, font, r uintptr, x, y, w, h int32, bicim uintptr) {
	if s == "" || w <= 0 {
		return
	}
	x, y = x+c.ox, y+c.oy
	eski, _, _ := pSelectObject.Call(c.dc, font)
	pSetTextColor.Call(c.dc, r)
	rc := gdiRect{x, y, x + w, y + h}
	pDrawText.Call(c.dc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), dtTekSat|dtKisalt|bicim)
	pSelectObject.Call(c.dc, eski)
}

func (c *cizici) genislik(s string, font uintptr) int32 {
	u := syscall.StringToUTF16(s)
	var boyut struct{ cx, cy int32 }
	eski, _, _ := pSelectObject.Call(c.dc, font)
	pTextExtent.Call(c.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&boyut)))
	pSelectObject.Call(c.dc, eski)
	return boyut.cx
}

// hapGenislik / hap: durum etiketi ("hap"). hap, sag kenari sagX olacak sekilde cizer ve genisligini dondurur.
func (c *cizici) hapGenislik(s string) int32 { return c.genislik(s, gdiArac.kucuk) + 20 }

func (c *cizici) hap(s string, sagX, y int32, zemin, r uintptr) int32 {
	w := c.hapGenislik(s)
	c.kutu(sagX-w, y, w, 22, zemin, renkYok, 11)
	c.yazi(s, gdiArac.kucuk, r, sagX-w, y, w, 22, dtOrta)
	return w
}

type tuval struct {
	hwnd     uintptr
	ciz      func(c *cizici)
	zemin    uintptr             // tuvalin zemin rengi
	ctlZemin map[uintptr]uintptr // cocuk denetim -> arkasindaki renk (dugme koseleri, salt okunur metin kutusu)
	tik      func(x, y int32)    // sol tiklama (tuval koordinati)
}

var (
	tuvalKayit sync.Once
	tuvalMu    sync.Mutex
	tuvaller   = map[uintptr]*tuval{}
)

func tuvalWndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmCommand: // cocuk denetimlerin bildirimleri ana pencereye iletilir
		ust, _, _ := user32.NewProc("GetParent").Call(hwnd)
		r, _, _ := pSendMessage.Call(ust, uintptr(msg), wp, lp)
		return r
	case 0x0201: // WM_LBUTTONDOWN
		tuvalMu.Lock()
		t := tuvaller[hwnd]
		tuvalMu.Unlock()
		if t != nil && t.tik != nil {
			t.tik(int32(int16(lp&0xFFFF)), int32(int16(lp>>16&0xFFFF)))
		}
		return 0
	case 0x0133, 0x0135, 0x0138: // WM_CTLCOLOREDIT / BTN / STATIC: denetimin arkasindaki renk
		tuvalMu.Lock()
		t := tuvaller[hwnd]
		tuvalMu.Unlock()
		if t == nil {
			break
		}
		r, var_ := t.ctlZemin[lp]
		if !var_ {
			if msg == 0x0133 { // yazilabilir metin kutusu: Windows'un kendi beyazi
				break
			}
			r = t.zemin
		}
		gdi32.NewProc("SetBkColor").Call(wp, r)
		pSetTextColor.Call(wp, rYazi)
		return firca(r)
	case wmPaint:
		tuvalMu.Lock()
		t := tuvaller[hwnd]
		tuvalMu.Unlock()
		if t == nil || t.ciz == nil { // CreateWindowEx sirasinda gelen erken iletiler
			break
		}
		var ps [80]byte // PAINTSTRUCT (amd64: 72 bayt)
		dc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps[0])))
		var rc gdiRect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		mem, _, _ := pCompatDC.Call(dc)
		bmp, _, _ := pCompatBitmap.Call(dc, uintptr(rc.r), uintptr(rc.b))
		eskiBmp, _, _ := pSelectObject.Call(mem, bmp)
		pFillRect.Call(mem, uintptr(unsafe.Pointer(&rc)), firca(t.zemin))
		pSetBkMode.Call(mem, 1) // TRANSPARENT
		t.ciz(&cizici{dc: mem, w: rc.r, h: rc.b})
		pBitBlt.Call(dc, 0, 0, uintptr(rc.r), uintptr(rc.b), mem, 0, 0, 0x00CC0020) // SRCCOPY
		pSelectObject.Call(mem, eskiBmp)
		pDeleteObject.Call(bmp)
		pDeleteDC.Call(mem)
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps[0])))
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

// tuval, ana pencereye kendi cizilen bir alan ekler. Uzerine sonradan eklenen dugmeler (kardes pencereler)
// WS_CLIPSIBLINGS sayesinde cizimin altinda kalmaz.
func (w *window) tuval(x, y, cw, ch int32, ciz func(c *cizici)) *tuval {
	gdiHazirla()
	tuvalKayit.Do(func() {
		inst, _, _ := pGetModuleHandle.Call(0)
		cursor, _, _ := pLoadCursor.Call(0, 32512)
		wc := wndClassEx{wndProc: syscall.NewCallback(tuvalWndProc), instance: inst, cursor: cursor, className: u16(tuvalSinf)}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	})
	t := &tuval{ciz: ciz, zemin: gdiArac.zemin, ctlZemin: map[uintptr]uintptr{}}
	t.hwnd = w.add(tuvalSinf, "", wsClipSibling|0x02000000, wsExCtlPar, x, y, cw, ch, 0) // CLIPCHILDREN; CONTROLPARENT: sekme sirasi cocuklara iner
	tuvalMu.Lock()
	tuvaller[t.hwnd] = t
	tuvalMu.Unlock()
	return t
}

// modernTema: Windows'un guncel gorsel temasini (Common Controls 6: yuvarlak koseli dugmeler, ince kenarli
// liste ve metin kutulari) bu surec icin acar. Exe'ye bildirim (manifest) gomulmez; cunku ayni exe WinFE/WinPE'de
// hedef olarak da calisir ve orada bilesen yoksa hic acilmayabilir. Bunun yerine shell32.dll icindeki hazir
// bildirim (kaynak 124) calisma aninda etkinlestirilir. Yalniz inceleme penceresi cagirir; pencereler
// olusturulmadan once cagrilmalidir. Basarisiz olursa eski gorunum kalir.
func modernTema() bool {
	var dizin [260]uint16
	n, _, _ := kernel32.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&dizin[0])), 260)
	if n == 0 {
		return false
	}
	actctx := struct {
		cbSize, dwFlags     uint32
		lpSource            *uint16
		wArch, wLang        uint16
		lpAssemblyDirectory *uint16
		lpResourceName      uintptr
		lpApplicationName   *uint16
		hModule             uintptr
	}{dwFlags: 0x04 | 0x08 | 0x10, lpSource: u16("shell32.dll"), lpAssemblyDirectory: &dizin[0], lpResourceName: 124}
	actctx.cbSize = uint32(unsafe.Sizeof(actctx))
	h, _, _ := kernel32.NewProc("CreateActCtxW").Call(uintptr(unsafe.Pointer(&actctx)))
	if h == ^uintptr(0) { // INVALID_HANDLE_VALUE; SET_PROCESS_DEFAULT ile basarida tutamac 0 donebilir (olculdu)
		return false
	}
	icc := struct{ boyut, siniflar uint32 }{8, 0x00FF} // ICC_WIN95_CLASSES
	syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&icc)))
	return true
}

// alta, tuvali kardes pencerelerin en altina alir. Sonradan olusturulan cocuk pencereler Z sirasinda alta
// eklendigi icin, uzerine dugme konan tuval butun dugmeler olusturulduktan SONRA alta alinmalidir; yoksa
// WS_CLIPSIBLINGS dugmeleri korumaz ve cizim uzerlerini kapatir (06.12.2026'da olculdu).
func (t *tuval) alta() {
	pSetWindowPos.Call(t.hwnd, 1, 0, 0, 0, 0, 0x0013) // HWND_BOTTOM; NOSIZE | NOMOVE | NOACTIVATE
}

// addTo: ust penceresi verilen (ornegin bir tuval) cocuk denetim olusturur.
func (w *window) addTo(ust uintptr, class, text string, style, exStyle uintptr, x, y, cw, ch int32, id int) uintptr {
	h, _, _ := pCreateWindowEx.Call(exStyle, uintptr(unsafe.Pointer(u16(class))), uintptr(unsafe.Pointer(u16(text))),
		wsChild|wsVisible|style, uintptr(x), uintptr(y), uintptr(cw), uintptr(ch), ust, uintptr(id), 0, 0)
	pSendMessage.Call(h, wmSetFont, w.font, 1)
	return h
}

func (t *tuval) yenile() { pInvalidateRect.Call(t.hwnd, 0, 0) }

// goster bir denetimi gosterir ya da gizler; yerlestir tasir ve boyutlar.
func goster(h uintptr, acik bool) {
	v := uintptr(0)
	if acik {
		v = 5
	}
	pShowWindow.Call(h, v)
}

func yerlestir(h uintptr, x, y, w, ht int32) {
	pSetWindowPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), 0x0014) // NOZORDER | NOACTIVATE
}

// arayuzAlinan, hedefIP'ye giden yerel ag arayuzunun alinan bayt sayacini okur (GetIfEntry, 32 bit; arayuzdeki
// BUTUN trafigi sayar). Arayuz bulunamazsa ok=false.
func arayuzAlinan(hedefIP string) (sayac uint32, ok bool) {
	ip := net.ParseIP(hedefIP)
	if ip == nil {
		return 0, false
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		adr, _ := i.Addrs()
		for _, a := range adr {
			if n, tamam := a.(*net.IPNet); tamam && n.IP.To4() != nil && n.Contains(ip) {
				var satir [860]byte // MIB_IFROW: wszName[256] (512 bayt), dwIndex @512, ..., dwInOctets @552
				*(*uint32)(unsafe.Pointer(&satir[512])) = uint32(i.Index)
				if r, _, _ := syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetIfEntry").Call(uintptr(unsafe.Pointer(&satir[0]))); r != 0 {
					return 0, false
				}
				return *(*uint32)(unsafe.Pointer(&satir[552])), true
			}
		}
	}
	return 0, false
}
