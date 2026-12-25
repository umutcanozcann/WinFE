"""Surucu klasorundeki INF'lerden aygit kimligi -> INF yolu dizini uretir (dizin.json).
  python surucu_dizini.py <surucu klasoru>
Yalniz NTamd64 modelleri olan INF'ler alinir. Ayni kimlik birden cok INF'te gecerse DriverVer'i yeni olan kazanir.
"""
import json
import os
import re
import sys

KIMLIK = re.compile(r"\b((?:PCI|USB|ACPI|SD|SDIO|HID|UEFI)\\[A-Z0-9_&\\.\-]+)", re.I)


def oku(yol):
    b = open(yol, "rb").read()
    if b[:2] in (b"\xff\xfe", b"\xfe\xff"):
        return b.decode("utf-16", "replace")
    if b[:3] == b"\xef\xbb\xbf":
        return b[3:].decode("utf-8", "replace")
    return b.decode("latin-1")


def surum(metin):
    m = re.search(r"^\s*DriverVer\s*=\s*(\d+)/(\d+)/(\d+)\s*,\s*([\d.]+)", metin, re.M | re.I)
    if not m:
        return (0,)
    return (int(m.group(3)), int(m.group(1)), int(m.group(2))) + tuple(int(x) for x in m.group(4).split("."))


def main(kok):
    dizin, kaynak = {}, {}
    inf_sayisi = 0
    for d, _, dosyalar in os.walk(kok):
        for ad in dosyalar:
            if not ad.lower().endswith(".inf"):
                continue
            yol = os.path.join(d, ad)
            metin = oku(yol)
            if "NTAMD64" not in metin.upper():
                continue
            inf_sayisi += 1
            s = surum(metin)
            goreli = os.path.relpath(yol, kok)
            for satir in metin.splitlines():
                satir = satir.split(";", 1)[0]
                if "=" not in satir or "," not in satir:
                    continue
                for k in KIMLIK.findall(satir.split("=", 1)[1]):
                    k = k.upper().rstrip("\\")
                    if k not in dizin or s > kaynak[k]:
                        dizin[k], kaynak[k] = goreli, s
    json.dump(dizin, open(os.path.join(kok, "dizin.json"), "w", encoding="utf-8"), indent=0, sort_keys=True)
    print(f"INF={inf_sayisi} kimlik={len(dizin)} -> {os.path.join(kok, 'dizin.json')}")


if __name__ == "__main__":
    main(sys.argv[1])
