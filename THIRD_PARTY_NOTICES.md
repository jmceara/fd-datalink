# Third-party notices

## Go modules

| Module | Licence |
|---|---|
| `github.com/jmceara/fd-sdr` | Apache-2.0 (sister project) |
| `github.com/gorilla/websocket` | BSD-2-Clause |
| `github.com/fsnotify/fsnotify` | BSD-3-Clause |
| `golang.org/x/crypto` (bcrypt) | BSD-3-Clause |
| `golang.org/x/sys` | BSD-3-Clause |
| `modernc.org/sqlite`, `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory` | BSD-3-Clause |
| `github.com/dustin/go-humanize`, `github.com/mattn/go-isatty`, `github.com/ncruces/go-strftime` | MIT |
| `github.com/google/uuid`, `github.com/remyoudompheng/bigfft` | BSD-3-Clause |
| `github.com/ebitengine/purego` | Apache-2.0 |
| `github.com/lib/pq` | MIT |
| `filippo.io/edwards25519` | BSD-3-Clause |
| `github.com/go-sql-driver/mysql` | MPL-2.0 (see below) |

## Included in the web interface

| Component | Licence | Notice |
|---|---|---|
| Alpine.js 3.15.12 (`web/third_party/alpine.min.js`) | MIT, © 2019-2025 Caleb Porzio and contributors | banner in the file; https://github.com/alpinejs/alpine/blob/main/LICENSE.md |
| Inter font (`web/fonts/Inter-*.woff2`) | SIL Open Font License 1.1 | `web/fonts/Inter-OFL.txt` |
| JetBrains Mono font (`web/fonts/JetBrainsMono-*.woff2`) | SIL Open Font License 1.1 | `web/fonts/JetBrainsMono-OFL.txt` |

## Used at run time, not included and not linked

| Software | Licence | Used for |
|---|---|---|
| librtlsdr | GPL-2.0-or-later | RTL-SDR receivers (loaded library) |
| libairspy, libairspyhf, SoapySDR | BSD-3-Clause, BSD-3-Clause, BSL-1.0 | Airspy, Airspy HF+ and SoapySDR receivers (loaded libraries) |

## Specifications read and code read for reference (nothing is linked)

| Source | Licence | What was taken |
|---|---|---|
| libacars (https://github.com/szpajder/libacars), Copyright (c) 2018-2026 Tomasz Lemiech | MIT | Read, with provenance comments in the files: the CPDLC message-element texts and the FANS-1/A argument types (`apps/arinc622/cpdlc_elements.go`, `cpdlc.go`), the ADS-C group layouts of reports and contract requests (`apps/arinc622/adsc.go`, `adsc_uplink.go`), the ARINC 622 envelope and its CRC (`envelope.go`), the media advisory format (`apps/media.go`), the MIAM CORE header and file transfer frame layouts (`apps/miam`) and the OHMA recognition rule and fields (`apps/ohma.go`). The Go code is a new implementation; the element texts are a data table derived from the libacars one. |
| RTCA DO-258A / EUROCAE ED-100A, ARINC 618, 620, 622, 841, WMO-No. 306, ICAO Annex 3 and Annex 7 | public descriptions | Formats of labels, position groups, weather code forms and nationality marks (`apps`, `apps/wx`). |
| ICAO Doc 9705 (Manual of Technical Provisions for the ATN), Sub-Volumes II and IV: the ASN.1 modules of CM, CPDLC, PM-CPDLC and the ULCS | specification | The type definitions, field names and message-element texts in `vdl2/atn/*_types.go`, generated from the module texts by `internal/asn1gen`. |
| ITU-T X.691 (PER), X.225/X.226/X.227 with their efficiency amendments, X.224, X.233, ISO 8208, ETSI EN 301 841-2, ETSI EN 303 214 | specifications | The unaligned PER reader and writer (`vdl2/atn/per`), the short-form session and presentation units, ACSE, and the lower layers. |
| JAERO (https://github.com/jontio/JAERO), Copyright (c) Jonti Olds | MIT | Read as a reference of conventions for the satcom packet channels (`satcom/fec`, `satcom/frame`): the scrambler seed and taps, the 64-row interleaver permutation, the convolutional code polynomials, the unique word, the 12-byte signalling unit with its CRC-16 and the message-type table. The Go code is a new implementation, covered by round-trip tests. |
| acars-decoder (https://github.com/airframesio/acars-decoder), Airframes | MIT | Read: the public description of some message labels (flight events, `apps/flight.go`); the code is a new implementation. |
| ASN.1 module texts of ICAO Doc 9705 (CM, CPDLC, ULCS) as shipped in the source tree of Wireshark (https://www.wireshark.org, `epan/dissectors/asn1/atn-*`) | the texts are the ICAO standard's; Wireshark is GPL-2.0-or-later | Read to generate the type descriptions of `vdl2/atn/*_types.go` with `internal/asn1gen`. The texts and no Wireshark code are used, and they are not included in this repository. |

The MIT licence of libacars requires its copyright and permission notice in copies of substantial portions; the
element-text table is such a portion, and this notice is that statement:

> Copyright (c) 2018-2023 Tomasz Lemiech. Permission is hereby granted, free of charge, to any person obtaining a copy
> of this software and associated documentation files, to deal in the Software without restriction, including without
> limitation the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the
> Software, and to permit persons to whom the Software is furnished to do so, subject to the following conditions: the
> above copyright notice and this permission notice shall be included in all copies or substantial portions of the
> Software. THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND.

## Type tables of ADS-C version 2 and CPDLC version 2

`vdl2/atn/adsc_types.go` and `vdl2/atn/cpdlc2_types.go` are generated by `internal/asn1gen` from the type tables in
the `src/asn1` folder of [dumpvdl2](https://github.com/szpajder/dumpvdl2) (commit `686e87f`), written by its author
Tomasz Lemiech with the asn1c compiler. The author allowed that folder, and only that folder, to be reimplemented
under a permissive licence; no other part of dumpvdl2 was used for them. The tables are the output of asn1c, under
its BSD-2-Clause licence:

> Copyright (c) 2003-2017 Lev Walkin <vlm@lionet.info> and contributors. All rights reserved.
>
> Redistribution and use in source and binary forms, with or without modification, are permitted provided that the
> following conditions are met: 1. Redistributions of source code must retain the above copyright notice, this list
> of conditions and the following disclaimer. 2. Redistributions in binary form must reproduce the above copyright
> notice, this list of conditions and the following disclaimer in the documentation and/or other materials provided
> with the distribution.
>
> THIS SOFTWARE IS PROVIDED BY THE AUTHOR AND CONTRIBUTORS ``AS IS'' AND ANY EXPRESS OR IMPLIED WARRANTIES,
> INCLUDING, BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
> DISCLAIMED. IN NO EVENT SHALL THE AUTHOR OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL,
> EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES;
> LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN
> CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
> SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

## Programs used only as separate programs

acarsdec (Thierry Leconte, GPL-2.0), dumpvdl2 and dumphfdl (Tomasz Lemiech, GPL-3.0) were run as external programs
on the same recordings and synthetic signals, to check the output of this program. No code of theirs was copied; the only part of
dumpvdl2 that was reimplemented is the `src/asn1` folder, as stated above. Nothing of them is linked or distributed
here.

## Weak copyleft: MPL-2.0

`github.com/go-sql-driver/mysql` (the MariaDB driver) is under the Mozilla Public License 2.0, a file-level
licence. It is used unmodified and linked as an ordinary Go module; the licence reaches only that library's own
files, never this project's code. Its source is at https://github.com/go-sql-driver/mysql and is fetched by the
Go module system at the version pinned in `go.mod`. If a modified copy of any of its files were ever
distributed, those files would have to be published under the MPL-2.0 as well.
