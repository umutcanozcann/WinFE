"""Microsoft Update Catalog'da aygit kimligine gore surucu arar; istenirse indirir ve dogrular.

  python katalog.py ara  "PCI\\VEN_8086&DEV_51F0"            -> ilk sayfadaki sonuclar (JSON)
  python katalog.py bul  "PCI\\VEN_8086&DEV_51F0"            -> secilen paket + indirme adresi + sha256 (JSON)
  python katalog.py indir "PCI\\VEN_8086&DEV_51F0" <klasor>  -> indirir, ozetini dogrular, acar, INF'te kimligi arar

Katalogun resmi API'si yoktur; sayfa yapisi degisirse bu betik bozulur. HTTP icin curl.exe kullanilir
(bu PC'de GlassWire curl.exe'ye izin veriyor). Sorguda yalniz aygit kimligi gonderilir.
"""
import base64
import hashlib
import html
import json
import os
import re
import subprocess
import sys
import urllib.parse

BASE = "https://www.catalog.update.microsoft.com/"
UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64)"


def curl(args, binary=False):
    r = subprocess.run(["curl.exe", "-sS", "-L", "--max-time", "60", "-A", UA] + args, capture_output=True)
    if r.returncode != 0:
        raise RuntimeError("curl: " + r.stderr.decode("utf-8", "replace").strip())
    return r.stdout if binary else r.stdout.decode("utf-8", "replace")


def strip(s):
    return re.sub(r"\s+", " ", html.unescape(re.sub(r"<[^>]+>", " ", s))).strip()


def boyut_bayt(s):
    m = re.match(r"([\d.,]+)\s*(KB|MB|GB)", s)
    if not m:
        return 0
    return int(float(m.group(1).replace(",", "")) * {"KB": 1024, "MB": 1024 ** 2, "GB": 1024 ** 3}[m.group(2)])


def ara(hwid):
    page = curl([BASE + "Search.aspx?q=" + urllib.parse.quote(hwid)])
    rows = []
    for m in re.finditer(r'<tr id="([0-9a-f-]{36})_R\d+"[^>]*>(.*?)</tr>', page, re.S):
        cells = [strip(c) for c in re.findall(r"<td[^>]*>(.*?)</td>", m.group(2), re.S)]
        if len(cells) < 7:
            continue
        ay, gun, yil = (cells[4].split("/") + ["0", "0"])[:3]
        rows.append({"id": m.group(1), "baslik": cells[1], "urun": cells[2], "sinif": cells[3],
                     "tarih": "%04d-%02d-%02d" % (int(yil), int(ay), int(gun)), "surum": cells[5],
                     "boyut": cells[6].split("  ")[0].strip(), "bayt": boyut_bayt(cells[6])})
    return rows


def sec(rows):
    """Windows 10/11 istemci surumleri icin en yeni tarihli satir; ARM/Server/IoT disarida."""
    uygun = [r for r in rows if re.search(r"Windows 1[01]", r["urun"]) and
             not re.search(r"ARM|Server|IoT|Holographic|Team", r["urun"] + r["baslik"])]
    uygun.sort(key=lambda r: (r["tarih"], "24H2" in r["urun"], "22H2" in r["urun"]), reverse=True)
    return uygun[0] if uygun else None


def indirme_bilgisi(update_id):
    body = "updateIDs=" + urllib.parse.quote(json.dumps(
        [{"size": 0, "languages": "", "uidInfo": update_id, "updateID": update_id}]))
    page = curl(["-X", "POST", "-H", "Content-Type: application/x-www-form-urlencoded", "--data", body,
                 BASE + "DownloadDialog.aspx"])
    urls = re.findall(r"https?://[^'\"]+\.cab", page)
    sha = re.findall(r"sha256\s*=\s*'([^']+)'", page)
    return (urls[0] if urls else None), (sha[0] if sha else None)


def bul(hwid):
    rows = ara(hwid)
    r = sec(rows)
    if not r:
        return {"hwid": hwid, "sonuc": len(rows), "hata": "uygun paket yok"}
    url, sha = indirme_bilgisi(r["id"])
    return {"hwid": hwid, "sonuc": len(rows), **r, "url": url, "sha256_b64": sha}


def indir(hwid, klasor):
    b = bul(hwid)
    if not b.get("url"):
        return b
    ad = b["url"].rsplit("/", 1)[1]
    os.makedirs(klasor, exist_ok=True)
    cab = os.path.join(klasor, ad)
    if not os.path.exists(cab):
        with open(cab, "wb") as f:
            f.write(curl([b["url"]], binary=True))
    ozet = base64.b64encode(hashlib.sha256(open(cab, "rb").read()).digest()).decode()
    b["cab"] = cab
    b["ozet_esit"] = (ozet == b["sha256_b64"])
    if not b["ozet_esit"]:
        os.remove(cab)
        b["hata"] = "ozet katalogla uyusmuyor; dosya silindi"
        return b
    hedef = os.path.join(klasor, ad[:-4])
    os.makedirs(hedef, exist_ok=True)
    subprocess.run(["expand.exe", "-F:*", cab, hedef], capture_output=True)
    kisa = hwid.split("\\", 1)[-1].upper()
    b["inf"] = []
    for kok, _, dosyalar in os.walk(hedef):
        for d in dosyalar:
            if d.lower().endswith(".inf"):
                t = open(os.path.join(kok, d), "rb").read()
                t = t.decode("utf-16", "replace") if t[:2] in (b"\xff\xfe", b"\xfe\xff") else t.decode("latin-1")
                b["inf"].append({"ad": d, "kimlik_var": kisa in t.upper(), "amd64": "NTAMD64" in t.upper()})
    b["klasor"] = hedef
    return b


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    komut, hwid = sys.argv[1], sys.argv[2]
    if komut == "ara":
        print(json.dumps(ara(hwid), ensure_ascii=False, indent=1))
    elif komut == "bul":
        print(json.dumps(bul(hwid), ensure_ascii=False, indent=1))
    elif komut == "indir":
        print(json.dumps(indir(hwid, sys.argv[3]), ensure_ascii=False, indent=1))
