# WinFE — Remote Read-Only Disk Viewing over Wi-Fi

WinFE lets a forensic examiner view the physical disks of a target PC over a
Wi-Fi network **without creating an image first**. The target boots into
Windows PE and shares its disks read-only over iSCSI (preferred) and USB/IP
(fallback); the examiner machine discovers the target, pairs with it, and
mounts the disks as ordinary read-only volumes.

> **Read-only by design.** The target opens disks with `GENERIC_READ` only and
> rejects every writing SCSI command (`WRITE 6/10/12/16`, `WRITE SAME`,
> `UNMAP`, `FORMAT`, `MODE SELECT`, `WRITE BUFFER`, `SANITIZE`) with
> `DATA PROTECT` / `WRITE PROTECTED`. ATA pass-through `A1h`/`85h` are not
> processed. `MODE SENSE` reports the write-protect bit. No write path exists
> in the server code.

## How it works

```
+--------------------- target PC (WinPE) ---------------------+
| WinFE-Hedef.exe                                              |
|  - opens \\.\PhysicalDriveN with GENERIC_READ only           |
|  - iSCSI target  :3260 (4 connections)   [preferred]         |
|  - USB/IP bridge :3240                   [fallback]          |
|  - discovery     udp :3241                                   |
|  - management    SSH  :2222 (key-only, paired IP)            |
+-------------------------------------------------------------+
            ^  Wi-Fi (isolated network recommended)
            v
+------------------- examiner PC ------------------------------+
| winfe-usbdisk.exe -inceleme                                 |
|  - discovers targets (UDP 3241), pairing code               |
|  - mounts iSCSI disks read-only, assigns drive letters      |
|  - live counters, multi-disk paging, file/driver windows    |
+-------------------------------------------------------------+
```

## Roles (single binary, two roles)

The same executable acts as either side, decided at startup
(`src/winfe-usbdisk/main.go`):

| Role | How it is selected | What it does |
|------|--------------------|--------------|
| **Target** | exe named `WinFE-Hedef*.exe`, or running inside WinPE (`isWinPE()`) | Shares disks read-only, shows pairing code |
| **Examiner** | `winfe-usbdisk.exe -inceleme` | Discovers targets, mounts disks |
| **File browser** | exe named `explorer.exe` | Read-only file browser window |

### Key flags

| Flag | Purpose |
|------|---------|
| `-hedef` / `-inceleme` | Force target / examiner role |
| `-disk N` | Share physical disk `\\.\PhysicalDriveN` |
| `-image FILE` | Share a raw image file instead of a disk |
| `-birim C:` | Share a (resolved) volume as a synthetic-MBR disk |
| `-iscsi` | Use iSCSI target mode (preferred transport) |
| `-listen ADDR:PORT` | Listen address (default `0.0.0.0:3240`) |
| `-allow IP,...` | Accept connections only from these IPs |
| `-dosyalar` | Open the read-only file browser |
| `-suruculer` | Open the driver window |
| `-oto-surucu=false` | Disable automatic driver download |
| `-usbip PATH` | Path to `usbip.exe` (usbip-win2) for USB/IP fallback |
| `-bekle` | Keep the target window open after WinPE write-protect prompt closes |

Measurement flags (`-disk-hiz`, `-oku-hiz`, `-iscsi-olc`, `-ag-hiz-sun`,
`-ag-hiz-al`) exist for lab bandwidth profiling and are not part of the
forensic workflow.

## Security model and limits

- **Read-only enforcement** is enforced on the server's disk-sharing path
  (`scsi.go`, `iscsi.go`, `disk.go`): the physical disk is opened read-only
  and writing SCSI commands are rejected. The examiner side uses
  `SanPolicy=3` / `NoAutoMount=1` as a defensive measure.
- **The disk data transports (iSCSI and USB/IP) are unencrypted and
  unauthenticated.** All data traffic between target and examiner is
  plaintext. The separate SSH management channel is encrypted and key-only.
  Access control for the data path is the pairing code plus a per-target IP
  allow list (`-allow`). For real evidence, use an isolated network with no
  internet access and start the target with `-oto-surucu=false` so no drivers
  are downloaded.
- **Read-only enforcement covers the server's disk-sharing path only.** Any
  write the examiner's OS attempts against the mounted evidence volume (logs,
  thumbnails, metadata) is an attempted write that the read-only server
  rejects; it is not a guaranteed write to the evidence volume. On a
  live-Windows target the system may additionally write its own event logs and
  paging data. No end-to-end write protection beyond the server's refusal is
  claimed.
- **SSH management** (`:2222`) is key-only: an `authorized_keys` file next to
  the executable, no password auth. Connections from unpaired addresses are
  refused (`sshd.go`).
- **BitLocker.** A locked volume presents ciphertext on raw reads
  (`\\.\PhysicalDriveN`); the program detects locked/unlocked state with a
  read-only WMI query (`canli.go`). On a **live Windows** target, an
  already-unlocked BitLocker volume can optionally be offered as a resolved
  volume (`-birim C:`). This is *not* unlocking — no key is stored or
  transmitted. On a WinPE target there is no unlocked volume to offer, so a
  BitLocker-encrypted disk appears as ciphertext.
- The examiner mounts disks read-only; no write path exists in the server.

## Prerequisites (not included in this repository)

- **Windows ADK + WinPE** (`boot.wim` / `winre.wim`): you must build your own
  boot media. Microsoft's EULA does not permit redistribution.
- **Vendor drivers** (Wi-Fi, Ethernet, touch, Serial IO): copied into the
  flash image by your own packaging step. None are shipped here.
- **usbip-win2**: external prerequisite for the USB/IP fallback path. Install
  it separately and point `-usbip` at `usbip.exe`. See its own repository for
  license terms.
- **Go 1.24+** toolchain.
- **Python 3 + Pillow**: only for `tools/ikon*.py` icon generation.
- A 7-Zip-compatible archiver for the flash package (your choice; none
  redistributed).

## Building

```bat
cd src\winfe-usbdisk
go test ./...
go build -o winfe-usbdisk.exe
copy winfe-usbdisk.exe ..\winfe-kurulum\yuk\
cd ..\winfe-kurulum
go build -o WinFE-UzakDisk-Kurulum.exe
```

Notes:
- `src/winfe-kurulum` embeds `yuk/winfe-usbdisk.exe` via `//go:embed`. Build
  the examiner/target binary first and copy it there; the binary and the
  generated `rsrc_windows_amd64.syso` resources are intentionally **not**
  committed. Regenerate icon resources with `tools/ikon_syso.py`.
- The installer (`winfe-kurulum`) produces `WinFE-UzakDisk-Kurulum.exe`,
  which installs the examiner-side files on the analysis PC.

## Usage

1. Create boot media (ADK WinPE + your drivers + `WinFE-Hedef.exe`).
2. Boot the target. The target window appears; connect it to the isolated
   Wi-Fi. A pairing code is shown.
3. On the examiner: `winfe-usbdisk.exe -inceleme`; enter the pairing code.
   Targets appear as cards.
4. **"Hızlı bağla (iSCSI)"** mounts the selected disk read-only; drive letters
   appear on the card; live counters show throughput.
5. **"USB ile bağla"** is the fallback path (requires `usbip.exe`).
6. Management: SSH `:2222` with your authorized key;
   `tools/Hedef-Komut.ps1` runs a command on a paired target.

## Testing

- **Unit tests** (`cd src\winfe-usbdisk && go test ./...`): iSCSI state
  machine, BOT/ATA pass-through rejection, MODE SENSE write-protect, Wi-Fi
  parsing. These are synthetic and do not touch real disks or the network.
- **`tests/*.ps1`**: administrative scenario scripts (iSCSI attach/detach,
  NTFS unit, VHD flash write, stall measurement). **They ship with
  documentation-range placeholder IPs (`192.0.2.x`) and placeholder serials** —
  replace with your lab values. They require elevated PowerShell and touch
  real disks / the iSCSI service; run only in a lab.
- The repository ships **no** screenshots, logs, disk images, keys,
  certificates, or field records.

## Project status (honest)

**Verified on a real target** (earlier GUI generation): read-only enforcement,
boot-from-scratch, iSCSI/USB/IP transfers, SSH key-only, window buttons.

**Not yet verified:** the current single-canvas GUI against a real target
(connect/disconnect from the new window, iSCSI drive-letter mapping, multiple
real targets, long sessions); the "install from target Windows" path; other
Wi-Fi/Ethernet chipsets; the installer executable. No performance claims are
made beyond lab measurements.

## Repository layout

```
src/winfe-usbdisk/   examiner + target Go source (single binary, two roles)
src/winfe-kurulum/   installer for the examiner PC
tests/               PowerShell scenario scripts (placeholder IPs)
tools/               packaging, flash, icon, driver-catalog helpers
THIRD-PARTY-NOTICES.md
.gitignore
```

## Building from source

Requires Go 1.24 or newer. The only external dependency is
`golang.org/x/crypto` (fetched automatically, or pre-seed the module cache
for offline builds).

On Windows, run the helper script from the repository root:

```powershell
powershell -ExecutionPolicy Bypass -File build.ps1
```

The script performs these steps with `-trimpath`:

1. Build the target/examiner application (`src/winfe-usbdisk`).
2. Create the installer's `yuk` directory if absent.
3. Copy the freshly built `winfe-usbdisk.exe` into `src/winfe-kurulum/yuk/`.
4. Build the installer (`src/winfe-kurulum`), which embeds that executable
   via `//go:embed`.

A fresh checkout does **not** contain the prebuilt executable; step 1–3 above
produce it before the installer is compiled.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).

Copyright 2026 HopeTech

The Apache-2.0 license covers the source code in this repository. The HopeTech
name, logo, and brand are **not** licensed under Apache-2.0 and remain all
rights reserved. Third-party components and prerequisites are listed in
[THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
