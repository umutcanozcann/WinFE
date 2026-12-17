"""Yaygin kablolu ag kartlari icin Microsoft Update Catalog'dan surucu paketlerini bulur, indirir, ozetini
katalogla dogrular ve yapilandirma\\suruculer\\ethernet\\<aile>-NN altina acar.
Cikti: work\\ethernet-paket.json + 'islenen/toplam' ilerleme satirlari. Ham cab'lar: indirilen\\ethernet.
"""
import base64
import hashlib
import json
import os
import subprocess
import sys

KOK = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import katalog  # noqa: E402

KARTLAR = [
    ("Intel", "I219-V (ADL/RPL)", r"PCI\VEN_8086&DEV_1A1D"), ("Intel", "I219-LM (ADL/RPL)", r"PCI\VEN_8086&DEV_1A1C"),
    ("Intel", "I219-V (TGL)", r"PCI\VEN_8086&DEV_15FC"), ("Intel", "I219-LM (TGL)", r"PCI\VEN_8086&DEV_15FB"),
    ("Intel", "I219-V (CML)", r"PCI\VEN_8086&DEV_0D4F"), ("Intel", "I219-LM (CML)", r"PCI\VEN_8086&DEV_0D4E"),
    ("Intel", "I219-V (CNL/WHL)", r"PCI\VEN_8086&DEV_15BE"), ("Intel", "I219-LM (CNL/WHL)", r"PCI\VEN_8086&DEV_15BD"),
    ("Intel", "I219-V (KBL)", r"PCI\VEN_8086&DEV_15D8"), ("Intel", "I219-LM (KBL)", r"PCI\VEN_8086&DEV_15D7"),
    ("Intel", "I219-V (SKL)", r"PCI\VEN_8086&DEV_1570"), ("Intel", "I219-LM (SKL)", r"PCI\VEN_8086&DEV_156F"),
    ("Intel", "I219-V (MTL)", r"PCI\VEN_8086&DEV_550B"), ("Intel", "I219-LM (MTL)", r"PCI\VEN_8086&DEV_550A"),
    ("Intel", "I218-LM", r"PCI\VEN_8086&DEV_155A"), ("Intel", "I218-V", r"PCI\VEN_8086&DEV_1559"),
    ("Intel", "I217-LM", r"PCI\VEN_8086&DEV_153A"), ("Intel", "82579LM", r"PCI\VEN_8086&DEV_1502"),
    ("Intel", "I226-V", r"PCI\VEN_8086&DEV_125C"), ("Intel", "I226-LM", r"PCI\VEN_8086&DEV_125B"),
    ("Intel", "I225-V", r"PCI\VEN_8086&DEV_15F3"), ("Intel", "I225-LM", r"PCI\VEN_8086&DEV_15F2"),
    ("Intel", "I211", r"PCI\VEN_8086&DEV_1539"), ("Intel", "I210", r"PCI\VEN_8086&DEV_1533"),
    ("Intel", "82574L", r"PCI\VEN_8086&DEV_10D3"),
    ("Realtek", "RTL8168/8111", r"PCI\VEN_10EC&DEV_8168"), ("Realtek", "RTL8125 (2.5G)", r"PCI\VEN_10EC&DEV_8125"),
    ("Realtek", "RTL8126 (5G)", r"PCI\VEN_10EC&DEV_8126"), ("Realtek", "RTL8136/810x", r"PCI\VEN_10EC&DEV_8136"),
    ("Realtek", "RTL8169", r"PCI\VEN_10EC&DEV_8169"), ("Realtek", "RTL8161", r"PCI\VEN_10EC&DEV_8161"),
    ("Realtek USB", "RTL8153", r"USB\VID_0BDA&PID_8153"), ("Realtek USB", "RTL8156 (2.5G)", r"USB\VID_0BDA&PID_8156"),
    ("Realtek USB", "RTL8152", r"USB\VID_0BDA&PID_8152"), ("Realtek USB", "RTL8155", r"USB\VID_0BDA&PID_8155"),
    ("ASIX USB", "AX88179", r"USB\VID_0B95&PID_1790"), ("ASIX USB", "AX88772B", r"USB\VID_0B95&PID_772B"),
    ("ASIX USB", "AX88772", r"USB\VID_0B95&PID_7720"), ("ASIX USB", "AX88179A/772D", r"USB\VID_0B95&PID_1791"),
    ("Killer", "E2200", r"PCI\VEN_1969&DEV_E091"), ("Killer", "E2400", r"PCI\VEN_1969&DEV_E0A1"),
    ("Killer", "E2500", r"PCI\VEN_1969&DEV_E0B1"), ("Atheros", "AR8151", r"PCI\VEN_1969&DEV_1083"),
    ("Atheros", "AR8161", r"PCI\VEN_1969&DEV_1091"), ("Atheros", "AR8171", r"PCI\VEN_1969&DEV_10A1"),
    ("Broadcom", "BCM5762", r"PCI\VEN_14E4&DEV_1687"), ("Broadcom", "BCM57765", r"PCI\VEN_14E4&DEV_16B4"),
    ("Broadcom", "BCM57766", r"PCI\VEN_14E4&DEV_1686"), ("Broadcom", "BCM5720", r"PCI\VEN_14E4&DEV_165F"),
    ("Broadcom", "BCM5761", r"PCI\VEN_14E4&DEV_1681"), ("Broadcom", "BCM57780", r"PCI\VEN_14E4&DEV_1692"),
    ("Aquantia", "AQC107 (10G)", r"PCI\VEN_1D6A&DEV_07B1"), ("Aquantia", "AQC113", r"PCI\VEN_1D6A&DEV_04C0"),
    ("Aquantia", "AQC111", r"PCI\VEN_1D6A&DEV_11B1"),
]

if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    cabdir = os.path.join(KOK, "indirilen", "ethernet")
    hedefkok = os.path.join(KOK, "yapilandirma", "suruculer", "ethernet")
    os.makedirs(cabdir, exist_ok=True)
    cikti = os.path.join(KOK, "work", "ethernet-paket.json")
    paketler, sonuc, sayac = {}, [], {}
    for i, (aile, kart, hwid) in enumerate(KARTLAR, 1):
        k = {"aile": aile, "kart": kart, "hwid": hwid}
        try:
            b = katalog.bul(hwid)
            k.update(surum=b.get("surum"), baslik=b.get("baslik"), bayt=b.get("bayt"), url=b.get("url"), hata=b.get("hata"))
            url = b.get("url")
            if url and b.get("bayt", 0) > 150 * 1024 * 1024:
                k["hata"] = "paket 150 MB'tan buyuk; atlandi"
            elif url and url in paketler:
                k["klasor"] = paketler[url]
            elif url:
                ad = url.rsplit("/", 1)[1]
                cab = os.path.join(cabdir, ad)
                if not os.path.exists(cab):
                    open(cab, "wb").write(katalog.curl(["--max-time", "600", url], binary=True))
                veri = open(cab, "rb").read()
                if base64.b64encode(hashlib.sha256(veri).digest()).decode() != b["sha256_b64"]:
                    os.remove(cab)
                    raise RuntimeError("ozet katalogla uyusmuyor; cab silindi")
                kisa = aile.lower().replace(" ", "-")
                sayac[kisa] = sayac.get(kisa, 0) + 1
                hedef = os.path.join(hedefkok, f"{kisa}-{sayac[kisa]:02d}")
                os.makedirs(hedef, exist_ok=True)
                subprocess.run(["expand.exe", "-F:*", cab, hedef], capture_output=True)
                paketler[url] = hedef
                k.update(klasor=hedef, sha256=hashlib.sha256(veri).hexdigest(), indirilen_bayt=len(veri))
        except Exception as ex:
            k["hata"] = str(ex)
        sonuc.append(k)
        print(f"{i}/{len(KARTLAR)} {aile} {kart}: {k.get('hata') or (str(k.get('surum')) + ' ' + os.path.basename(k.get('klasor', '')))}", flush=True)
        json.dump(sonuc, open(cikti, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    print(f"BITTI kart={len(sonuc)} paket={len(paketler)} hatali={sum(1 for k in sonuc if k.get('hata'))}")
