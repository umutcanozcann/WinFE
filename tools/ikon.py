# WinFE Uzak Disk ikonu (surum 2, 06.12.2026): capraz gecisli mavi-camgobegi zemin, beyaz disk govdesi, ustunde
# Wi-Fi yaylari, sag altta "salt okunur" kilit rozeti (kucuk boyutlarda rozet cizilmez, yaylar kalinlasir).
# Kullanim: python ikon.py <cikti.ico> [onizleme.png]
import sys
from PIL import Image, ImageDraw, ImageFilter

S = 1024  # cizim boyutu; kucuk boyutlar buradan indirgenir


def gecis(c1, c2):
    """Sol ustten sag alta dogrusal renk gecisi."""
    g = Image.linear_gradient("L").resize((S * 2, S * 2)).rotate(45, resample=Image.BICUBIC)
    g = g.crop((S // 2, S // 2, S // 2 + S, S // 2 + S))
    return Image.composite(Image.new("RGBA", (S, S), c2), Image.new("RGBA", (S, S), c1), g)


def ciz(kucuk=False):
    maske = Image.new("L", (S, S), 0)
    ImageDraw.Draw(maske).rounded_rectangle((24, 24, S - 24, S - 24), radius=220, fill=255)
    zemin = gecis((37, 64, 170, 255), (8, 178, 212, 255))
    # ustte yumusak parlaklik
    isik = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    ImageDraw.Draw(isik).ellipse((-200, -520, S + 200, 430), fill=(255, 255, 255, 46))
    zemin = Image.alpha_composite(zemin, isik)
    im = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    im.paste(zemin, (0, 0), maske)

    # disk govdesinin golgesi
    golge = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    ImageDraw.Draw(golge).rounded_rectangle((150, 600, S - 150, 880), radius=76, fill=(6, 24, 70, 120))
    golge = golge.filter(ImageFilter.GaussianBlur(22))
    im = Image.alpha_composite(im, Image.composite(golge, Image.new("RGBA", (S, S), (0, 0, 0, 0)), maske))
    d = ImageDraw.Draw(im)

    # Wi-Fi yaylari
    cx, cy = S // 2, 548
    w = 92 if kucuk else 64
    yaylar = ((392, 150), (282, 205), (172, 255)) if not kucuk else ((372, 190), (232, 255))
    for r, alfa in yaylar:
        kat = Image.new("RGBA", (S, S), (0, 0, 0, 0))
        ImageDraw.Draw(kat).arc((cx - r, cy - r, cx + r, cy + r), start=222, end=318, fill=(255, 255, 255, alfa), width=w)
        im = Image.alpha_composite(im, kat)
    d = ImageDraw.Draw(im)
    n = 62 if kucuk else 50
    d.ellipse((cx - n, cy - 64 - n, cx + n, cy - 64 + n), fill=(255, 255, 255, 255))

    # disk govdesi
    d.rounded_rectangle((140, 572, S - 140, 852), radius=76, fill=(255, 255, 255, 255))
    d.rounded_rectangle((140, 742, S - 140, 852), radius=76, fill=(214, 226, 240, 255))
    d.rectangle((140, 724, S - 140, 790), fill=(214, 226, 240, 255))
    d.rectangle((140, 718, S - 140, 730), fill=(170, 188, 210, 255))
    # yesil isik + yuva
    d.ellipse((214, 758, 290, 834), fill=(22, 190, 104, 255))
    d.rounded_rectangle((350, 781, 640 if not kucuk else S - 220, 811), radius=15, fill=(120, 140, 166, 255))

    if not kucuk:  # "salt okunur" kilit rozeti
        bx, by, br = 792, 792, 150
        d.ellipse((bx - br - 14, by - br - 14, bx + br + 14, by + br + 14), fill=(255, 255, 255, 255))
        d.ellipse((bx - br, by - br, bx + br, by + br), fill=(245, 158, 11, 255))
        d.arc((bx - 54, by - 96, bx + 54, by + 12), start=180, end=360, fill=(255, 255, 255, 255), width=24)
        d.rounded_rectangle((bx - 76, by - 44, bx + 76, by + 74), radius=22, fill=(255, 255, 255, 255))
        d.ellipse((bx - 16, by - 4, bx + 16, by + 28), fill=(245, 158, 11, 255))
    return im


def ico_yaz(yol, kareler):
    """ICO dosyasi: 256 px PNG, daha kucukler sikistirilmamis 32 bit BMP (DIB + AND maskesi).
    PIL butun boyutlari PNG yazar; Windows kabugu kucuk boyutlarda PNG girdisini her yerde cizmez."""
    import io
    import struct

    veriler = []
    for k in kareler:
        n = k.width
        if n >= 256:
            t = io.BytesIO()
            k.save(t, format="PNG")
            veriler.append(t.getvalue())
            continue
        bgra = k.convert("RGBA").tobytes("raw", "BGRA")
        satirlar = [bgra[i * n * 4:(i + 1) * n * 4] for i in range(n)]
        xor = b"".join(reversed(satirlar))  # alttan uste
        maske_satir = ((n + 31) // 32) * 4
        maske = b"\x00" * (maske_satir * n)  # saydamlik alfa kanalindan
        bas = struct.pack("<IiiHHIIiiII", 40, n, n * 2, 1, 32, 0, len(xor) + len(maske), 0, 0, 0, 0)
        veriler.append(bas + xor + maske)
    with open(yol, "wb") as f:
        f.write(struct.pack("<HHH", 0, 1, len(kareler)))
        konum = 6 + 16 * len(kareler)
        for k, v in zip(kareler, veriler):
            n = k.width if k.width < 256 else 0
            f.write(struct.pack("<BBBBHHII", n, n, 0, 0, 1, 32, len(v), konum))
            konum += len(v)
        for v in veriler:
            f.write(v)


def main():
    cikti = sys.argv[1]
    kareler = []
    for n in (256, 128, 64, 48, 32, 24, 16):
        kareler.append(ciz(kucuk=n <= 32).resize((n, n), Image.LANCZOS))
    ico_yaz(cikti, kareler)
    if len(sys.argv) > 2:
        on = Image.new("RGBA", (sum(k.width + 16 for k in kareler) + 20, 276 * 2), (240, 240, 240, 255))
        ImageDraw.Draw(on).rectangle((0, 276, on.width, 552), fill=(32, 32, 32, 255))
        for satir in (10, 286):
            x = 10
            for k in kareler:
                on.alpha_composite(k, (x, satir))
                x += k.width + 16
        on.save(sys.argv[2])


if __name__ == "__main__":
    main()
