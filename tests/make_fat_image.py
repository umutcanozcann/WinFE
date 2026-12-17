"""Deneme imaji uretir: MBR + tek FAT16 bolum, iki dosya (BENIOKU.TXT, TEST.BIN).
Kullanim: python make_fat_image.py <cikti.img>
Cikti: imaj ve dosyalarin SHA-256 degerleri (JSON) stdout'a yazilir.
"""
import hashlib
import json
import struct
import sys

SECTOR = 512
TOTAL = 64 * 1024 * 1024 // SECTOR      # 64 MB
PSTART = 2048
PSECT = TOTAL - PSTART
SPC = 4                                 # kume = 2 KB
RESERVED, NFATS, ROOT_ENTRIES, FATSZ = 1, 2, 512, 128
ROOT_SECT = ROOT_ENTRIES * 32 // SECTOR
DATA_START = RESERVED + NFATS * FATSZ + ROOT_SECT


def prng(n):
    out, h = bytearray(), b"winfe-usbdisk-test"
    while len(out) < n:
        h = hashlib.sha256(h).digest()
        out += h
    return bytes(out[:n])


def main(path):
    files = [("BENIOKU TXT", b"WinFE salt okunur USB/IP disk denemesi.\r\n"),
             ("TEST    BIN", prng(32 * 1024 * 1024))]
    img = bytearray(TOTAL * SECTOR)
    # MBR
    img[440:444] = struct.pack("<I", 0x57464531)
    img[446:462] = struct.pack("<B3sB3sII", 0x00, b"\x00\x21\x00", 0x06, b"\xfe\xff\xff", PSTART, PSECT)
    img[510:512] = b"\x55\xaa"
    # FAT16 onyukleme sektoru
    base = PSTART * SECTOR
    bs = bytearray(SECTOR)
    bs[0:3] = b"\xeb\x3c\x90"
    bs[3:11] = b"MSDOS5.0"
    struct.pack_into("<HBHBHHBHHHII", bs, 11, SECTOR, SPC, RESERVED, NFATS, ROOT_ENTRIES, 0, 0xF8, FATSZ, 63, 255, PSTART, PSECT)
    struct.pack_into("<BBBI11s8s", bs, 36, 0x80, 0, 0x29, 0x12345678, b"WINFETEST  ", b"FAT16   ")
    bs[510:512] = b"\x55\xaa"
    img[base:base + SECTOR] = bs
    fat = bytearray(FATSZ * SECTOR)
    struct.pack_into("<HH", fat, 0, 0xFFF8, 0xFFFF)
    root = bytearray(ROOT_SECT * SECTOR)
    root[0:32] = struct.pack("<11sB20x", b"WINFETEST  ", 0x08)
    cluster, result = 2, {}
    for i, (name, data) in enumerate(files):
        n = max(1, -(-len(data) // (SPC * SECTOR)))
        for c in range(cluster, cluster + n):
            struct.pack_into("<H", fat, c * 2, 0xFFFF if c == cluster + n - 1 else c + 1)
        struct.pack_into("<11sB14xHI", root, (i + 1) * 32, name.encode(), 0x20, cluster, len(data))
        off = base + (DATA_START + (cluster - 2) * SPC) * SECTOR
        img[off:off + len(data)] = data
        result[name.replace(" ", "")] = {"boyut": len(data), "sha256": hashlib.sha256(data).hexdigest()}
        cluster += n
    for k in range(NFATS):
        off = base + (RESERVED + k * FATSZ) * SECTOR
        img[off:off + len(fat)] = fat
    off = base + (RESERVED + NFATS * FATSZ) * SECTOR
    img[off:off + len(root)] = root
    with open(path, "wb") as f:
        f.write(img)
    result["imaj"] = {"boyut": len(img), "sha256": hashlib.sha256(img).hexdigest()}
    print(json.dumps(result, indent=1))


if __name__ == "__main__":
    main(sys.argv[1])
