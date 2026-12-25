# WinFE Remote Disk

**Examine the disks of another computer from your own PC, read-only, without removing them and without imaging them first.**

[Türkçe](README.tr.md) · [Download](https://github.com/umutcanozcann/WinFE/releases/latest) · [License: Apache-2.0](LICENSE)

![Examiner window with sample data](docs/examiner-window.png)

*The examiner window in demo mode. All names, addresses and serials are sample data. The interface is in Turkish.*

## What it is for

In digital forensics and data recovery, the usual first step is to take a full
image of every disk. That takes hours, and it needs a write blocker, a spare
disk and often a screwdriver. Soldered or awkwardly placed drives make it
harder still.

WinFE Remote Disk covers the step before that, or replaces it when a full image
is not needed. The computer under examination (the **target**) starts a small
program from RAM that offers its physical disks over the network. On your own
PC (the **examiner**) those disks appear as ordinary read-only Windows disks.
You can browse them in Explorer, open them in your forensic tools, copy files
out, or take an image over the network.

Typical uses:

- **Triage:** look at several machines quickly and decide which ones need a full image.
- **Machines you cannot open easily:** thin laptops, soldered storage, all-in-ones.
- **Selective copying:** take only the folders that matter.
- **Remote imaging:** point your imaging tool at the attached disk.

## How it works

```
 target computer                                examiner PC
 +------------------------------+   network    +--------------------------------+
 | boots WinPE from RAM         |  (isolated)  | winfe-usbdisk.exe -inceleme    |
 | opens disks GENERIC_READ     |<------------>| finds targets, asks for a code |
 | iSCSI   TCP 3260  (fast)     |              | attaches disks read-only       |
 | USB/IP  TCP 3240  (fallback) |              | shows drive letter and speed   |
 | pairing and discovery UDP 3241|             | optional PXE server            |
 +------------------------------+              +--------------------------------+
```

1. **Start the target** from a USB stick, or over a cable with the built-in PXE
   server. If a machine can't be booted that way, the same program can run
   inside its own Windows.
2. **Pair.** The target shows a six-digit code. Without it, disk connections are refused.
3. **Attach.** Each disk has its own card with connect and disconnect buttons.
   After it is attached, the card shows its drive letter.
4. **Work** with the tools you already use, then detach.

## Features

**Target**
- Offers every physical disk over iSCSI and USB/IP at the same time.
- Has no write path: disks are opened for reading only, and every writing SCSI
  command is refused with a write-protect error.
- Runs in WinPE, or on a live Windows system where an already unlocked BitLocker
  volume can also be offered in decrypted form.
- Includes a small read-only file browser, a Wi-Fi window and driver helpers.

**Examiner**
- Finds targets by itself; keeps the last known state on screen if one stops answering.
- Fast path over Windows' own iSCSI initiator, so no extra driver is needed.
- Fallback path over USB/IP, using a separately installed usbip-win2.
- Shows drive letters, network throughput and gaps in the target's replies.
- Detaches disks left behind by a dropped connection.

**Network boot (PXE)**
- Boots 64-bit targets without a USB stick, both UEFI and BIOS/CSM.
- Uses Microsoft's own signed boot files from *your* boot media, so Secure Boot can stay on.
- Runs only on a separate network adapter and refuses the one that has internet access.
- Hands out no gateway and no DNS, so the target can't reach the internet through it.

## Read-only: what is and isn't guaranteed

- The server opens `\\.\PhysicalDriveN` with `GENERIC_READ` and rejects
  `WRITE 6/10/12/16`, `WRITE SAME`, `UNMAP`, `FORMAT`, `MODE SELECT`,
  `WRITE BUFFER` and `SANITIZE`. ATA pass-through is not processed, and
  `MODE SENSE` reports the disk as write-protected.
- **This is not a hardware write blocker.** It covers the disk-sharing path only.
  The boot environment you build decides what else happens on the target.
- **On a live Windows target**, Windows itself keeps writing to its disks. What
  you read there does not represent a single point in time. The program also adds
  a temporary firewall rule on that machine and removes it on exit.
- If network boot fails halfway, the firmware may start the internal disk. Stay
  at the machine while it boots.
- The tool does not verify images or produce hashes; use your imaging tool for that.

## Security

- **iSCSI and USB/IP traffic is not encrypted.** Use an isolated network.
- Access needs the pairing code; other addresses are refused, and repeated wrong
  codes lock the address out.
- Remote commands use SSH on TCP 2222, with keys only and only from a paired
  address. Without an `authorized_keys` file next to the program, nobody can log in.
- In WinPE the target can fetch missing drivers from the Microsoft Update
  Catalog when it has internet access. Turn this off with `-oto-surucu=false`.

## Install

Download `WinFE-UzakDisk-Kurulum.exe` from
[Releases](https://github.com/umutcanozcann/WinFE/releases/latest) and run it on
the examiner PC (Windows 10/11, 64-bit, administrator rights). It installs one
program, two shortcuts and one firewall rule, and can be removed from Settings.

The files are not code-signed, so Windows SmartScreen may show a warning.
Compare the download with `SHA256SUMS.txt`.

### What you must supply yourself

**No boot image is included.** Microsoft's boot components can't be
redistributed, and neither can vendor drivers.

- A 64-bit WinPE or WinRE based boot image, made under Microsoft's terms. Copy
  `winfe-usbdisk.exe` into it and start it with `-hedef -bekle`.
- Drivers for your targets, if the image lacks them.
- [usbip-win2](https://github.com/vadimgrn/usbip-win2), only for the USB/IP path.

To use a target inside its own Windows, copy the program to a USB stick as
`WinFE-Hedef.exe` and run it.

## Network boot setup

Put your own media next to the examiner program:

```
winfe-usbdisk.exe
medya\   EFI\Boot\bootx64.efi, EFI\Microsoft\Boot\BCD, Boot\BCD, Boot\boot.sdi, sources\boot.wim
pxe\     pxeboot.n12, bootmgr.exe   (BIOS/CSM targets only)
```

- `tools\Pxe-Dosyalari-Cikar.ps1` copies the two BIOS files out of your own `boot.wim`.
- `tools\Pxe-BCD-Hizli.ps1 -Pencere 64` writes copies of the BCD with a larger
  TFTP window, which makes loading much faster. Your original BCD is not changed.
- These scripts look for `dist\medya` and write to `dist\pxe` under the repository folder.

Plug the target into a **separate** Ethernet adapter, choose that adapter, press
"PXE başlat" and select network boot on the target. If the adapter has no fixed
address, the program gives it 192.168.123.1/24. **That change is permanent.**
Keep the window open: the target gets its address from it.

32-bit and ARM machines are not supported.

## Measured results

Lab measurements on single setups, not promises:

| Test | Result |
|---|---|
| Uncached reads over iSCSI, gigabit cable | about 110 MB/s |
| Loading a 1 GB boot image over PXE, default BCD | about 2 MB/s |
| Same, TFTP window 16 | 23.5 MB/s (44 s) |
| Same, TFTP window 64 | 49.7 MB/s (21 s) |
| Overnight iSCSI test | 24 reads of 512 MB in 6 h 10 min, 108.8–110.8 MB/s, no drops, including three idle hours. The run was planned to last longer but ended when the examiner PC restarted; the cause of the restart is not known |

**Tested:** PXE on one physical UEFI machine; UEFI with Secure Boot on and
BIOS boot in Hyper-V; attaching over iSCSI and USB/IP on physical targets.

The installer was tested on one Windows 11 PC: install, start and uninstall.

**Not tested yet:** BIOS network boot on physical hardware, several physical targets at once, and most Wi-Fi and Ethernet chipsets.

## Command line

| Option | Purpose |
|---|---|
| `-inceleme` / `-hedef` | Examiner window / target window |
| `-inceleme -inceleme-deneme` | Demo with sample data; the buttons do nothing |
| `-pxe ADDRESS` | PXE server without the window |
| `-pxe-kok FOLDER` | Boot media folder for `-pxe` |
| `-disk N`, `-image FILE`, `-birim C:` | Share one disk, a raw image or a volume |
| `-listen ADDR:PORT`, `-allow IP,...` | Listen address and allowed clients for those |
| `-iscsi` | Use iSCSI instead of USB/IP for those |
| `-usbip PATH` | Location of `usbip.exe` |
| `-yerel-diskler` | List this PC's disks with their letters |

## Build from source

Go 1.24 or newer; Python 3 is only needed to embed the icon.

```powershell
powershell -ExecutionPolicy Bypass -File build.ps1
cd src\winfe-usbdisk; go test ./...
```

```
src/winfe-usbdisk/   target, examiner and PXE server (one program)
src/winfe-kurulum/   installer
tools/               media, PXE, icon and driver-list helpers
tests/               lab scripts; they use placeholder addresses and need adjusting
```

Code comments are in Turkish. The virtual USB disk uses the pid.codes *test*
identifier 1209:0001, which is meant for testing. If you build a product on this
code, get your own identifier.

## License

Source code: [Apache License 2.0](LICENSE), Copyright 2026 HopeTech. The
HopeTech name and logo are not covered. Linked third-party code is listed in
[THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).

This is an independent project. It is not affiliated with or endorsed by
Microsoft or winfe.net. Use it only on computers you are authorised to examine.
