"""Yaygin Wi-Fi yongalari icin Microsoft Update Catalog'daki paketleri listeler (indirmez).
Cikti: work\\wifi-paket-listesi.json  + ekrana 'islenen/toplam' ilerleme satirlari.
"""
import json
import os
import sys

sys.path.insert(0, os.path.dirname(__file__))
import katalog  # noqa: E402

# (aile, yonga, aygit kimligi)
YONGALAR = [
    ("Intel", "BE201 (Wi-Fi 7)", r"PCI\VEN_8086&DEV_A840"),
    ("Intel", "BE200 (Wi-Fi 7)", r"PCI\VEN_8086&DEV_272B"),
    ("Intel", "AX211 (ADL/RPL)", r"PCI\VEN_8086&DEV_51F0"),
    ("Intel", "AX211 (MTL)", r"PCI\VEN_8086&DEV_7E40"),
    ("Intel", "AX210", r"PCI\VEN_8086&DEV_2725"),
    ("Intel", "AX201 (TGL)", r"PCI\VEN_8086&DEV_A0F0"),
    ("Intel", "AX201 (CML)", r"PCI\VEN_8086&DEV_06F0"),
    ("Intel", "AX200", r"PCI\VEN_8086&DEV_2723"),
    ("Intel", "9560 (CNL)", r"PCI\VEN_8086&DEV_9DF0"),
    ("Intel", "9560 (CFL-H)", r"PCI\VEN_8086&DEV_A370"),
    ("Intel", "9260", r"PCI\VEN_8086&DEV_2526"),
    ("Intel", "8265", r"PCI\VEN_8086&DEV_24FD"),
    ("Intel", "8260", r"PCI\VEN_8086&DEV_24F3"),
    ("Intel", "3168", r"PCI\VEN_8086&DEV_24FB"),
    ("Intel", "3165", r"PCI\VEN_8086&DEV_3165"),
    ("Intel", "7265", r"PCI\VEN_8086&DEV_095A"),
    ("Intel", "7260", r"PCI\VEN_8086&DEV_08B1"),
    ("Realtek", "RTL8852BE", r"PCI\VEN_10EC&DEV_B852"),
    ("Realtek", "RTL8852AE", r"PCI\VEN_10EC&DEV_8852"),
    ("Realtek", "RTL8852CE", r"PCI\VEN_10EC&DEV_C852"),
    ("Realtek", "RTL8851BE", r"PCI\VEN_10EC&DEV_B851"),
    ("Realtek", "RTL8822CE", r"PCI\VEN_10EC&DEV_C822"),
    ("Realtek", "RTL8822BE", r"PCI\VEN_10EC&DEV_B822"),
    ("Realtek", "RTL8821CE", r"PCI\VEN_10EC&DEV_C821"),
    ("Realtek", "RTL8821AE", r"PCI\VEN_10EC&DEV_8821"),
    ("Realtek", "RTL8723DE", r"PCI\VEN_10EC&DEV_D723"),
    ("Realtek", "RTL8723BE", r"PCI\VEN_10EC&DEV_B723"),
    ("Realtek", "RTL8188EE", r"PCI\VEN_10EC&DEV_8179"),
    ("MediaTek", "MT7925", r"PCI\VEN_14C3&DEV_7925"),
    ("MediaTek", "MT7922 (RZ616)", r"PCI\VEN_14C3&DEV_0616"),
    ("MediaTek", "MT7921 (RZ608)", r"PCI\VEN_14C3&DEV_0608"),
    ("MediaTek", "MT7921", r"PCI\VEN_14C3&DEV_7961"),
    ("MediaTek", "MT7663", r"PCI\VEN_14C3&DEV_7663"),
    ("Qualcomm", "WCN7850 (FastConnect 7800)", r"PCI\VEN_17CB&DEV_1107"),
    ("Qualcomm", "WCN6855 (FastConnect 6900)", r"PCI\VEN_17CB&DEV_1103"),
    ("Qualcomm", "QCA6390", r"PCI\VEN_17CB&DEV_1101"),
    ("Qualcomm", "QCA6174", r"PCI\VEN_168C&DEV_003E"),
    ("Qualcomm", "QCA9377", r"PCI\VEN_168C&DEV_0042"),
    ("Qualcomm", "QCA9565", r"PCI\VEN_168C&DEV_0036"),
    ("Qualcomm", "AR9462", r"PCI\VEN_168C&DEV_0034"),
    ("Qualcomm", "AR9485", r"PCI\VEN_168C&DEV_0032"),
    ("Broadcom", "BCM4360", r"PCI\VEN_14E4&DEV_43A0"),
    ("Broadcom", "BCM4352", r"PCI\VEN_14E4&DEV_43B1"),
    ("Broadcom", "BCM43142", r"PCI\VEN_14E4&DEV_4365"),
    ("Broadcom", "BCM4350", r"PCI\VEN_14E4&DEV_43A3"),
]

if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    cikti = os.path.join(os.path.dirname(os.path.dirname(__file__)), "work", "wifi-paket-listesi.json")
    sonuc = []
    for i, (aile, yonga, hwid) in enumerate(YONGALAR, 1):
        try:
            b = katalog.bul(hwid)
        except Exception as e:  # ag hatasi vb.
            b = {"hwid": hwid, "hata": str(e)}
        b.update(aile=aile, yonga=yonga)
        sonuc.append(b)
        print(f"{i}/{len(YONGALAR)} {aile} {yonga}: {b.get('surum', b.get('hata'))} {b.get('boyut', '')}", flush=True)
        json.dump(sonuc, open(cikti, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    print("BITTI", cikti)
