"""WinFE kayit defteri ayarlarini cevrimdisi kovan dosyalarina yazar (offreg.dll).
Kovan sisteme YUKLENMEZ; "reg load" calismayan bilgisayarda da kullanilir.
Kullanim: python kovan_duzenle.py <kovan klasoru>   (icinde SYSTEM, SOFTWARE, DEFAULT)
Her kovan <ad>.yeni olarak kaydedilir, yeniden acilip degerler dogrulanir, sonra asil adin yerine konur.
"""
import ctypes
import os
import sys
from ctypes import wintypes

off = ctypes.WinDLL(os.path.join(os.environ["SystemRoot"], "System32", "offreg.dll"))
H = ctypes.c_void_p
REG_SZ, REG_EXPAND_SZ, REG_DWORD = 1, 2, 4

CLSID = r"Classes\CLSID\{AE054212-3535-4430-83ED-D501AA6680E6}"
# MakeWinFEx64-x86.bat (10.1, 16/02/2020) ile ayni anahtarlar
AYARLAR = {
    "SYSTEM": [
        (r"ControlSet001\Services\partmgr\Parameters", "SanPolicy", REG_DWORD, 3),
        (r"ControlSet001\Services\MountMgr", "NoAutoMount", REG_DWORD, 1),
        (r"ControlSet001\Services\FileSystem", "DisableDeleteNotification", REG_DWORD, 1),
        (r"ControlSet001\Services\volmgrx", "Start", REG_DWORD, 4),
        (r"ControlSet001\Services\spaceport", "Start", REG_DWORD, 4),
    ],
    "SOFTWARE": [
        (CLSID, "", REG_SZ, "Shell Name Space ListView"),
        (CLSID + r"\InProcServer32", "", REG_EXPAND_SZ, r"X:\Windows\system32\explorerframe.dll"),
        (CLSID + r"\InProcServer32", "ThreadingModel", REG_SZ, "Apartment"),
        (r"Microsoft\WBEM\Tracing\WMI", "SessionEnabled", REG_DWORD, 0),
    ],
    "DEFAULT": [
        (r"Control Panel\Desktop", "Wallpaper", REG_SZ, r"%systemroot%\system32\wallpaper.jpg"),
    ],
}


def kontrol(kod, ne):
    if kod != 0:
        raise OSError(f"{ne}: hata {kod} ({ctypes.FormatError(kod).strip()})")


def kodla(tip, deger):
    if tip == REG_DWORD:
        return int(deger).to_bytes(4, "little")
    return (deger + "\0").encode("utf-16-le")


def oku(hive, anahtar, ad):
    k = H()
    kod = off.OROpenKey(hive, anahtar, ctypes.byref(k))
    if kod != 0:
        return None, None
    tip, boyut = wintypes.DWORD(), wintypes.DWORD(4096)
    buf = ctypes.create_string_buffer(4096)
    kod = off.ORGetValue(k, None, ad, ctypes.byref(tip), buf, ctypes.byref(boyut))
    off.ORCloseKey(k)
    return (tip.value, buf.raw[:boyut.value]) if kod == 0 else (None, None)


def goster(tip, ham):
    if tip is None:
        return "(yok)"
    return str(int.from_bytes(ham, "little")) if tip == REG_DWORD else ham.decode("utf-16-le").rstrip("\0")


def main(klasor):
    for kovan, ayarlar in AYARLAR.items():
        yol = os.path.join(klasor, kovan)
        yeni = yol + ".yeni"
        if os.path.exists(yeni):
            os.remove(yeni)
        hive = H()
        kontrol(off.OROpenHive(yol, ctypes.byref(hive)), f"OROpenHive {kovan}")
        for anahtar, ad, tip, deger in ayarlar:
            once = goster(*oku(hive, anahtar, ad))
            k = H()
            kontrol(off.ORCreateKey(hive, anahtar, None, 0, None, ctypes.byref(k), None), f"ORCreateKey {anahtar}")
            veri = kodla(tip, deger)
            kontrol(off.ORSetValue(k, ad, tip, veri, len(veri)), f"ORSetValue {anahtar}\\{ad}")
            off.ORCloseKey(k)
            print(f"{kovan}\\{anahtar} [{ad or '(varsayilan)'}]: {once} -> {deger}")
        kontrol(off.ORSaveHive(hive, yeni, 10, 0), f"ORSaveHive {kovan}")
        off.ORCloseHive(hive)
        # dogrulama: kaydedilen dosya yeniden acilir
        hive = H()
        kontrol(off.OROpenHive(yeni, ctypes.byref(hive)), f"OROpenHive (dogrulama) {kovan}")
        for anahtar, ad, tip, deger in ayarlar:
            t, ham = oku(hive, anahtar, ad)
            if t != tip or ham != kodla(tip, deger):
                raise SystemExit(f"DOGRULAMA BASARISIZ: {kovan}\\{anahtar} [{ad}] = {goster(t, ham)}")
        off.ORCloseHive(hive)
        os.replace(yeni, yol)
        print(f"{kovan}: {len(ayarlar)} deger yazildi ve dogrulandi")


for f, a in (("OROpenHive", [wintypes.LPCWSTR, ctypes.POINTER(H)]),
             ("OROpenKey", [H, wintypes.LPCWSTR, ctypes.POINTER(H)]),
             ("ORCreateKey", [H, wintypes.LPCWSTR, wintypes.LPWSTR, wintypes.DWORD, ctypes.c_void_p, ctypes.POINTER(H), ctypes.c_void_p]),
             ("ORSetValue", [H, wintypes.LPCWSTR, wintypes.DWORD, ctypes.c_char_p, wintypes.DWORD]),
             ("ORGetValue", [H, wintypes.LPCWSTR, wintypes.LPCWSTR, ctypes.POINTER(wintypes.DWORD), ctypes.c_void_p, ctypes.POINTER(wintypes.DWORD)]),
             ("ORSaveHive", [H, wintypes.LPCWSTR, wintypes.DWORD, wintypes.DWORD]),
             ("ORCloseKey", [H]), ("ORCloseHive", [H])):
    getattr(off, f).argtypes = a
    getattr(off, f).restype = wintypes.DWORD

if __name__ == "__main__":
    main(sys.argv[1])
