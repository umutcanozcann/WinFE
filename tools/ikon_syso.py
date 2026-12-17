# .ico dosyasindan Go baglayicisinin kabul ettigi .syso (COFF, tek .rsrc bolumu) uretir.
# Kaynaklar: RT_ICON 1..n ve RT_GROUP_ICON 1 (dil 0x409). cvtres ciktisini Go baglayicisi kabul etmiyor.
# Kullanim: python ikon_syso.py <girdi.ico> <cikti.syso>
import struct
import sys


def main():
    ico = open(sys.argv[1], "rb").read()
    _, tur, n = struct.unpack_from("<HHH", ico, 0)
    assert tur == 1 and n > 0
    girdiler = [struct.unpack_from("<BBBBHHII", ico, 6 + 16 * i) for i in range(n)]
    resimler = [ico[g[7]:g[7] + g[6]] for g in girdiler]
    grup = struct.pack("<HHH", 0, 1, n)
    for i, g in enumerate(girdiler):
        grup += struct.pack("<BBBBHHIH", g[0], g[1], g[2], g[3], g[4], g[5], g[6], i + 1)
    veriler = resimler + [grup]  # sira: ikon 1..n, grup

    def dizin(girisler):  # girisler: [(kimlik, ofset, alt_dizin_mi)]
        b = struct.pack("<IIHHHH", 0, 0, 0, 0, 0, len(girisler))
        for kimlik, ofs, alt in girisler:
            b += struct.pack("<II", kimlik, ofs | (0x80000000 if alt else 0))
        return b

    o_kok = 0
    o_t3 = o_kok + 16 + 16
    o_t14 = o_t3 + 16 + 8 * n
    o_dil = o_t14 + 16 + 8  # (n+1) dil dizini, her biri 24 bayt
    o_giris = o_dil + 24 * (n + 1)  # (n+1) veri girisi, her biri 16 bayt
    o_veri = o_giris + 16 * (n + 1)
    ofsetler = []
    p = o_veri
    for v in veriler:
        ofsetler.append(p)
        p += (len(v) + 7) & ~7
    bolum = dizin([(3, o_t3, True), (14, o_t14, True)])
    bolum += dizin([(i + 1, o_dil + 24 * i, True) for i in range(n)])
    bolum += dizin([(1, o_dil + 24 * n, True)])
    for i in range(n + 1):
        bolum += dizin([(0x409, o_giris + 16 * i, False)])
    tasimalar = []
    for i, v in enumerate(veriler):
        tasimalar.append(len(bolum))  # OffsetToData alani: RVA'ya tasinir
        bolum += struct.pack("<IIII", ofsetler[i], len(v), 0, 0)
    assert len(bolum) == o_veri
    for v in veriler:
        bolum += v + b"\0" * (-len(v) & 7)

    p_veri = 20 + 40
    p_tasima = p_veri + len(bolum)
    p_simge = p_tasima + 10 * len(tasimalar)
    cikti = struct.pack("<HHIIIHH", 0x8664, 1, 0, p_simge, 1, 0, 0)
    cikti += struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(bolum), p_veri, p_tasima, 0, len(tasimalar), 0, 0x40000040)
    cikti += bolum
    for t in tasimalar:
        cikti += struct.pack("<IIH", t, 0, 3)  # IMAGE_REL_AMD64_ADDR32NB
    cikti += struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0)
    cikti += struct.pack("<I", 4)
    open(sys.argv[2], "wb").write(cikti)
    print("yazildi:", sys.argv[2], len(cikti), "bayt,", n, "ikon")


if __name__ == "__main__":
    main()
