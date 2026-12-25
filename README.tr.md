# WinFE Uzak Disk

**Başka bir bilgisayarın disklerini, sökmeden ve önce imajını almadan, kendi bilgisayarınızdan salt okunur inceleyin.**

[English](README.md) · [İndir](https://github.com/umutcanozcann/WinFE/releases/latest) · [Lisans: Apache-2.0](LICENSE)

![Örnek verili inceleme penceresi](docs/examiner-window.png)

*İnceleme penceresi, deneme kipinde. Bütün adlar, adresler ve seri numaraları örnektir.*

## Ne işe yarar

Adli bilişimde ve veri kurtarmada ilk adım genellikle her diskin tam imajını
almaktır. Bu saatler sürer; yazma engelleyici, yedek disk ve çoğu zaman tornavida
ister. Karta lehimli ya da ulaşması zor diskler işi daha da güçleştirir.

WinFE Uzak Disk bundan önceki adımı karşılar; tam imaj gerekmiyorsa onun yerini
alır. İncelenecek bilgisayar (**hedef**), bellekten çalışan küçük bir programla
fiziksel disklerini ağdan sunar. Bu diskler sizin bilgisayarınızda (**inceleme**)
sıradan, salt okunur Windows diskleri olarak görünür. Gezgin'de gezebilir, adli
yazılımlarınızda açabilir, dosya kopyalayabilir ya da ağ üzerinden imaj alabilirsiniz.

Başlıca kullanımlar:

- **Ön eleme:** birkaç makineye hızla bakıp hangisinin tam imajının gerektiğine karar vermek.
- **Açması zor makineler:** ince dizüstüler, lehimli depolama, tümleşik bilgisayarlar.
- **Seçerek kopyalama:** yalnız gereken klasörleri almak.
- **Uzaktan imaj:** imaj alma programınızı bağlanan diske yöneltmek.

## Nasıl çalışır

1. **Hedefi başlatın:** USB bellekten ya da yerleşik PXE sunucusuyla kablo üzerinden.
   Böyle açılamayan makinede aynı program kendi Windows'unun içinde de çalışır.
2. **Eşleştirin:** hedef altı haneli bir kod gösterir. Kod girilmeden disk bağlantısı reddedilir.
3. **Bağlayın:** her diskin kendi kartı ve düğmeleri vardır; bağlanınca sürücü harfi kartta görünür.
4. **Çalışın:** her zamanki araçlarınızı kullanın, bitince ayırın.

## Özellikler

**Hedef**
- Bütün fiziksel diskleri iSCSI ve USB/IP üzerinden aynı anda sunar.
- Yazma yolu yoktur: diskler yalnız okumak için açılır, yazan her SCSI komutu yazma koruması hatasıyla reddedilir.
- WinPE'de ya da açık bir Windows'ta çalışır; açık Windows'ta kilidi zaten açık BitLocker birimini çözülmüş olarak da sunabilir.
- Salt okunur dosya gezgini, Wi-Fi penceresi ve sürücü yardımcıları içerir.

**İnceleme**
- Hedefleri kendiliğinden bulur; yanıt vermeyen hedefin son bilinen durumunu ekranda tutar.
- Hızlı yol Windows'un kendi iSCSI başlatıcısını kullanır; ek sürücü gerekmez.
- Yedek yol USB/IP'dir ve ayrıca kurulan usbip-win2'yi kullanır.
- Sürücü harfini, ağ hızını ve hedefin yanıtsız kaldığı anları gösterir.
- Kopan bağlantıdan geride kalan diskleri ayırır.

**Ağdan açılış (PXE)**
- 64 bit hedefleri USB bellek olmadan açar; UEFI ve BIOS/CSM.
- *Sizin* hazırladığınız ortamdaki Microsoft imzalı dosyaları kullanır; Secure Boot açık kalabilir.
- Yalnız ayrı bir ağ adaptöründe çalışır, internete çıkan adaptörü reddeder.
- Ağ geçidi ve DNS vermez; hedef bu ağdan internete çıkamaz.

## Salt okunurluk: neyi kapsar, neyi kapsamaz

- Sunucu diskleri `GENERIC_READ` ile açar ve yazma, silme, biçimlendirme komutlarını reddeder.
- **Donanımsal yazma engelleyici değildir.** Yalnız disk paylaşım yolunu kapsar; hedefte başka ne olacağını
  hazırladığınız açılış ortamı belirler.
- **Açık Windows'ta** işletim sistemi kendi diskine yazmayı sürdürür; okunan veri tek bir ana ait değildir.
  Program orada geçici bir güvenlik duvarı kuralı ekler ve çıkışta siler.
- Ağdan açılış yarıda kalırsa makine dahili diskinden açılabilir; açılış sırasında başında olun.
- İmaj doğrulamaz, özet değeri üretmez; bunun için imaj alma programınızı kullanın.

## Güvenlik

- **iSCSI ve USB/IP trafiği şifresizdir.** Yalıtılmış bir ağ kullanın.
- Erişim eşleştirme kodu ister; başka adresler reddedilir, üst üste yanlış kod giren adres kilitlenir.
- Uzaktan komut SSH iledir (TCP 2222): yalnız anahtarla ve yalnız eşleşmiş adresten. Programın yanında
  `authorized_keys` dosyası yoksa kimse giremez.
- WinPE'deki hedef, internet varsa eksik sürücüleri Microsoft Update Catalog'dan indirebilir. `-oto-surucu=false` ile kapatılır.

## Kurulum

[Sürümler](https://github.com/umutcanozcann/WinFE/releases/latest) sayfasından `WinFE-UzakDisk-Kurulum.exe`
dosyasını indirip inceleme bilgisayarında çalıştırın (Windows 10/11, 64 bit, yönetici hakkı). Bir program, iki
kısayol ve bir güvenlik duvarı kuralı kurar; Ayarlar'dan kaldırılır.

Dosyalar kod imzalı değildir; Windows SmartScreen uyarı verebilir. İndirdiğiniz dosyayı `SHA256SUMS.txt` ile karşılaştırın.

**Açılış imajı pakette yoktur.** Microsoft'un açılış bileşenleri ve üretici sürücüleri yeniden dağıtılamaz.
Sizin sağlamanız gerekenler:

- Microsoft'un koşullarına uygun, 64 bit WinPE ya da WinRE tabanlı bir açılış imajı. `winfe-usbdisk.exe` içine
  kopyalanır ve `-hedef -bekle` ile başlatılır.
- İmajda yoksa hedeflerinizin sürücüleri.
- Yalnız USB/IP yolu için [usbip-win2](https://github.com/vadimgrn/usbip-win2).

Hedefi kendi Windows'unda kullanmak için programı USB belleğe `WinFE-Hedef.exe` adıyla kopyalayıp çalıştırın.

## Ağdan açılışın hazırlanması

```
winfe-usbdisk.exe
medya\   EFI\Boot\bootx64.efi, EFI\Microsoft\Boot\BCD, Boot\BCD, Boot\boot.sdi, sources\boot.wim
pxe\     pxeboot.n12, bootmgr.exe   (yalnız BIOS/CSM hedefler)
```

- `tools\Pxe-Dosyalari-Cikar.ps1`, iki BIOS dosyasını kendi `boot.wim` dosyanızdan çıkarır.
- `tools\Pxe-BCD-Hizli.ps1 -Pencere 64`, BCD'nin hızlandırılmış kopyalarını yazar; özgün BCD değişmez.
- Betikler depo klasöründeki `dist\medya`'yı okur, `dist\pxe`'ye yazar.

Hedefi **ayrı** bir Ethernet adaptörüne bağlayın, adaptörü seçip "PXE başlat"a basın ve hedefte ağdan açılışı
seçin. Adaptörün sabit adresi yoksa program 192.168.123.1/24 verir; **bu değişiklik kalıcıdır.** Pencereyi açık
tutun: hedef adresini ondan alır. 32 bit ve ARM makineler desteklenmez.

## Ölçülen sonuçlar

Tek düzenekte yapılmış ölçümlerdir, taahhüt değildir:

| Sınama | Sonuç |
|---|---|
| iSCSI ile önbelleksiz okuma, gigabit kablo | yaklaşık 110 MB/sn |
| 1 GB açılış imajı PXE ile, özgün BCD | yaklaşık 2 MB/sn |
| Aynısı, TFTP penceresi 16 | 23,5 MB/sn (44 sn) |
| Aynısı, TFTP penceresi 64 | 49,7 MB/sn (21 sn) |
| Gece boyu iSCSI sınaması | 6 sa 10 dk içinde 512 MB'lık 24 okuma, 108,8–110,8 MB/sn, kopma yok; arada üç kez birer saat boş bekleme. Daha uzun planlanmıştı, inceleme bilgisayarı yeniden başlayınca kesildi; yeniden başlamanın nedeni bilinmiyor |

**Denendi:** bir fiziksel UEFI makinede PXE; Hyper-V'de Secure Boot açık UEFI ve BIOS açılışı; fiziksel
hedeflerde iSCSI ve USB/IP ile bağlama.

Kurulum programı bir Windows 11 bilgisayarda denendi: kurma, açma ve kaldırma.

**Henüz denenmedi:** fiziksel makinede BIOS ile ağdan açılış, aynı anda birden çok
fiziksel hedef, Wi-Fi ve Ethernet yongalarının çoğu.

## Derleme

Go 1.24 ya da yenisi gerekir; Python 3 yalnız ikonu gömmek içindir.

```powershell
powershell -ExecutionPolicy Bypass -File build.ps1
cd src\winfe-usbdisk; go test ./...
```

Komut satırı seçeneklerinin listesi [İngilizce sayfadadır](README.md#command-line).

## Lisans

Kaynak kod [Apache License 2.0](LICENSE) ile yayımlanır, Copyright 2026 HopeTech. HopeTech adı ve logosu kapsam
dışıdır. Bağlı üçüncü taraf kod [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) dosyasındadır.

Bağımsız bir projedir; Microsoft ya da winfe.net ile bağlantısı yoktur. Yalnız incelemeye yetkili olduğunuz
bilgisayarlarda kullanın.
