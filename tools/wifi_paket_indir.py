"""work\\wifi-paket-listesi.json icindeki benzersiz paketleri indirir, ozetini katalogla dogrular, acar.
  cab'lar:   indirilen\\wifi\\<ad>.cab
  acilmis:   yapilandirma\\suruculer\\wifi\\<aile>-<n>\\
Cikti: work\\wifi-paket-indirme.json + 'islenen/toplam' ilerleme satirlari.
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

if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    liste = json.load(open(os.path.join(KOK, "work", "wifi-paket-listesi.json"), encoding="utf-8"))
    paketler = {}
    for e in liste:
        if e.get("url"):
            paketler.setdefault(e["url"], {"e": e, "yonga": [], "hwid": []})
            paketler[e["url"]]["yonga"].append(e["yonga"])
            paketler[e["url"]]["hwid"].append(e["hwid"])
    cabdir = os.path.join(KOK, "indirilen", "wifi")
    hedefkok = os.path.join(KOK, "yapilandirma", "suruculer", "wifi")
    os.makedirs(cabdir, exist_ok=True)
    sonuc, sayac = [], {}
    for i, (url, p) in enumerate(paketler.items(), 1):
        e = p["e"]
        aile = e["aile"].lower()
        sayac[aile] = sayac.get(aile, 0) + 1
        ad = url.rsplit("/", 1)[1]
        cab = os.path.join(cabdir, ad)
        kayit = {"aile": e["aile"], "yonga": p["yonga"], "hwid": p["hwid"], "surum": e["surum"], "baslik": e["baslik"],
                 "url": url, "cab": cab}
        try:
            if not os.path.exists(cab):
                veri = katalog.curl(["--max-time", "600", url], binary=True)
                open(cab, "wb").write(veri)
            veri = open(cab, "rb").read()
            kayit["bayt"] = len(veri)
            kayit["sha256"] = hashlib.sha256(veri).hexdigest()
            kayit["ozet_esit"] = base64.b64encode(hashlib.sha256(veri).digest()).decode() == e["sha256_b64"]
            if not kayit["ozet_esit"]:
                os.remove(cab)
                raise RuntimeError("ozet katalogla uyusmuyor; cab silindi")
            hedef = os.path.join(hedefkok, f"{aile}-{sayac[aile]:02d}")
            os.makedirs(hedef, exist_ok=True)
            r = subprocess.run(["expand.exe", "-F:*", cab, hedef], capture_output=True)
            kayit["klasor"] = hedef
            kayit["dosya"] = sum(len(f) for _, _, f in os.walk(hedef))
            if r.returncode != 0 or kayit["dosya"] == 0:
                raise RuntimeError("expand basarisiz")
        except Exception as ex:  # ag/ozet/acma hatasi
            kayit["hata"] = str(ex)
        sonuc.append(kayit)
        print(f"{i}/{len(paketler)} {e['aile']} {'/'.join(p['yonga'])[:50]}: "
              f"{kayit.get('hata') or ('%.1f MB, ozet esit, %d dosya' % (kayit['bayt'] / 1048576, kayit['dosya']))}", flush=True)
        json.dump(sonuc, open(os.path.join(KOK, "work", "wifi-paket-indirme.json"), "w", encoding="utf-8"),
                  ensure_ascii=False, indent=1)
    hatali = sum(1 for k in sonuc if k.get("hata"))
    print(f"BITTI paket={len(sonuc)} hatali={hatali} toplam_MB={sum(k.get('bayt', 0) for k in sonuc) / 1048576:.1f}")
