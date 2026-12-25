# Third-Party Notices

This repository contains original code developed by HopeTech. The
externally licensed components that are **statically linked** into the shipped
binaries are listed below.

## golang.org/x/crypto v0.47.0

Statically linked into `winfe-usbdisk` (SSH server implementation,
`golang.org/x/crypto/ssh`). Source: https://github.com/golang/crypto

License (BSD 3-Clause):

```

Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

## Go runtime and standard library
This project is built with the Go toolchain. The Go runtime and Go standard library that it links against are distributed under their BSD-style license (copyright the Go Authors), reproduced below. WinFE's own source code in this repository is licensed under the Apache License 2.0 (see LICENSE), not under the Go license.

```
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

## Components intentionally NOT distributed

The following are **prerequisites or external tools**. They are not part of
this repository and are not redistributed here:

- **Microsoft Windows ADK / WinPE / WinRE** (`boot.wim`, `winre.wim`): not
  redistributed here; obtain separately under applicable Microsoft terms and
  build your own boot media.
- **Vendor driver packages** (Wi-Fi, Ethernet, Intel Serial IO, touch): copied
  into the flash image by your own packaging step. None are shipped here.
- **Microsoft boot files for PXE** (`bootx64.efi`, `bootmgr.exe`, `pxeboot.n12`,
  BCD, `boot.sdi`): not shipped. The PXE server only serves files from boot
  media you built yourself; `tools/Pxe-Dosyalari-Cikar.ps1` copies the BIOS boot
  files out of your own `boot.wim`. Your Microsoft licence terms apply.
- **IntelWinFE, Explorer++, 7-Zip (`7zr.exe`)**: external tools; not shipped.
- **usbip-win2**: external prerequisite for the USB/IP fallback path; install it
  separately and point `-usbip` at `usbip.exe`. See its own repository for
  license terms.

## Privacy note

No screenshots, field logs, disk images, SSH keys, certificates, pairing codes,
or environment-specific identifiers are included. Test scripts ship with
documentation-range placeholder IPs (192.0.2.x) and placeholder serials.

## Trademarks

Microsoft and Windows are trademarks of Microsoft Corporation. This project is
independent: it is not affiliated with or endorsed by Microsoft, winfe.net or
any vendor named above. Names are used only to describe compatibility.
