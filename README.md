# FD Datalink

*[Português](README.pt.md)*

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="branding/svg/logo-on-dark.svg">
    <img src="branding/svg/logo-on-light.svg" alt="fd-datalink" width="420">
  </picture>
</p>

**A decoder of aeronautical datalink with a web interface**, written in Go. It decodes **VHF ACARS**, **VDL mode 2**
(including the ATN layers) and **HFDL** with inexpensive SDR receivers, keeps the messages in a database, shows them
on a map and sends them wherever you want. It is a single binary with no cgo, and runs on anything from a desktop to a
64-bit Raspberry Pi.

FD Datalink is an **independent implementation, written from scratch in Go**. It is not a copy or a fork of
[acarsdec](https://github.com/TLeconte/acarsdec), [dumpvdl2](https://github.com/szpajder/dumpvdl2) or
[dumphfdl](https://github.com/szpajder/dumphfdl), which inspired it and against which it is measured
(see [Acknowledgements](#acknowledgements)).

> [!WARNING]
> **This software was created with artificial intelligence tools. It comes with no warranty, and you use
> it entirely at your own risk.** It must not be used for aviation or safety purposes. Receiving, storing
> or sharing radio messages may be restricted where you live: complying with the law is your
> responsibility. Read the full [disclaimer](DISCLAIMER.md).

![Messages: the list and the decoded message](docs/images/messages.png)
*The Messages tab. Messages, aircraft and signals in the screenshots are fictitious (`--demo`).*

| ![Map](docs/images/map.png) | ![Channels](docs/images/channels.png) |
|---|---|
| Aircraft and ground stations on the map | Channels with spectrum and waterfall |

[See all screenshots](docs/en/screenshots.md)

## What it does

**Receive**

- **ACARS** on VHF (about 131 MHz), **VDL mode 2** (about 136.9 MHz) and **HFDL** (3 to 22 MHz), many channels at
  once from one receiver, with a shared filter bank so the cost grows slowly with the channel count.
- **RTL-SDR** (including HF by direct sampling), **Airspy HF+**, any **SoapySDR** receiver, `rtl_tcp`, **SpyServer**,
  **KiwiSDR** (HFDL) and **OpenWebRX / OpenWebRX+**, or a recording. A dongle is used only when you choose it.
- HFDL **band hopping** with a planner that learns which band delivers at each UTC hour.
- Smart gain, frequency calibration on a known carrier with drift tracking, and IQ correction.

**Decode**

- The ACARS physical layer with checked CRC and parities and soft correction of weak bits; VDL2 down to the
  application (AVLC, XID, ISO 8208, CLNP, transport, session, presentation, ACSE, Context Management, CPDLC, ADS-C v2);
  HFDL link and network layers with the ground station table.
- The application layer: labels, categories, country of the registration, positions, METAR/TAF/ATIS, FANS-1/A CPDLC
  and ADS-C (ARINC 622), AFN, MIAM, media advisories and OHMA. Each flight gets a timeline of its OOOI times, ETA, fuel
  and maintenance reports, and messages are grouped into conversations.

**Keep and show**

- SQLite by default, MariaDB or PostgreSQL by configuration; kept in RAM and written in batches to spare an SD card.
- Counters that never expire, with a period filter and a reset that asks you to type RESET.
- Interface in English, Portuguese and Spanish, ten colour themes, five layouts and two densities, on a computer or a
  phone; a map that can work with no internet (your own PMTiles file).

**Send**

- UDP, TCP, MQTT, **airframes.io**, daily or hourly files, or a program, in the acarsdec JSON dialect, full JSON, text
  or BaseStation, each output with its own filter and queue.

**Practical**

- Administrator password, HTTP and WebSocket API, one binary with the interface embedded; it can also run embedded in
  another Go application.

**Not yet available:** satellite (Inmarsat Aero).

## Quick start

**Ready-made programs** for Windows x64, Linux x64 and Linux ARM64 are on the
[releases page](https://github.com/jmceara/fd-datalink/releases) (see
[Running a ready-made binary](#running-a-ready-made-binary)). Only 64-bit systems are supported.

To build from source, clone both repositories **side by side** (Go 1.25 or newer, 64-bit):

```bash
git clone https://github.com/jmceara/fd-sdr.git
git clone https://github.com/jmceara/fd-datalink.git
cd fd-datalink
go run ./cmd/datalink --demo          # http://127.0.0.1:8091, fictitious data
```

Or, on Linux and macOS, let the script check what is missing, ask before installing, build and start:

```bash
./deploy/run.sh
```

On Windows (PowerShell): `.\deploy\run.ps1`. Open `http://127.0.0.1:8091` and create the administrator password.

## Running a ready-made binary

Download the package for your system from the [releases page](https://github.com/jmceara/fd-datalink/releases),
unpack it and read the `README.md` inside. Check the download against `SHA256SUMS`.

**Windows.** Put the folder where you like and start the program from it: it stores `datalink.json` and its database in
the folder it is started from. For an RTL-SDR dongle run `.\fd-datalink-windows-amd64.exe setup`, which says what is
missing (the RTL-SDR library, the WinUSB driver with [Zadig](https://zadig.akeo.ie/)); for an Airspy HF+ add `-hfplus`.
The program is **not signed yet**, so SmartScreen may warn about it: *More info > Run anyway*, only for a file from a
source you trust.

**Linux and Raspberry Pi OS (64-bit).** Use `linux-amd64` on a PC and `linux-arm64` on a Raspberry Pi:

```bash
tar xzf fd-datalink-*-linux-arm64.tar.gz && cd fd-datalink-*-linux-arm64
sudo ./fd-datalink-linux-arm64 setup        # librtlsdr, USB rule, DVB-T driver block
./fd-datalink-linux-arm64
```

`deploy/fd-datalink.service` is a systemd unit for running it at boot. The server speaks plain HTTP and listens only on
this computer by default; before opening it to a network, choose the password and put it behind HTTPS.

## Status

First public release. Verified: the automated tests (including a race-detector pass), the decoders on real recordings
of VHF ACARS, VDL2 and HFDL taken with RTL-SDR and Airspy HF+ receivers, against acarsdec and dumphfdl (numbers below),
and the program on a desktop PC and on a Raspberry Pi 4. **Not verified:** the ATN applications of VDL2 (CPDLC and ADS-C)
on a large amount of real traffic (they are tested on vectors built from the specifications and cross-checked with
dumpvdl2), the Windows package on a freshly installed computer, and macOS on hardware.

## How it works

The ACARS physical layer decodes: from the baseband of a channel (or from AM audio) it
delivers blocks whose check sequence and character parities are verified, correcting weak bits when the result is
unambiguous. The application layer reads what a message says: label descriptions and categories in three
languages, the country of a registration, position reports, METAR/TAF/ATIS found in the text and decoded (the raw
text is always kept), FANS-1/A CPDLC and ADS-C (ARINC 622, with its CRC checked; ADS-C reports and contract
requests), AFN logons, MIAM (single transfer and file transfer frames), media advisories and OHMA; on the real recordings every ARINC 622 message passed its CRC and every CPDLC message decoded. Each flight gets a timeline of its OOOI times (out, off, on, in), estimated arrival, fuel on board and maintenance reports, and messages are grouped into conversations (a CPDLC dialogue from request to answer, the ADS-C contracts of an aircraft with a facility, a message and its acknowledgement); both are served by the API. The receiver runs end to end: dongles (or a recording, or a [remote receiver](#remote-receivers)) feed the decoder, messages are
stored (SQLite by default; MariaDB or PostgreSQL by configuration), kept in RAM and written out in batches so a
small SD card is spared, searched and paged through the API, pushed live over a WebSocket, and sent out as
UDP or TCP (acarsdec JSON, full JSON, text or BaseStation), to airframes.io, over MQTT, to daily or hourly files or
to a program ([Outputs](#outputs)). The web interface can be
walked through with fictitious data (`--demo`): messages, aircraft, map,
channels with the spectrum and waterfall, statistics, devices, outputs and settings, in English, Portuguese and
Spanish, in ten colour themes, five layouts (Standard, Sidebar menu, Accordion, Wizard flow, Central hub) and two
densities, on a computer or a phone. Without `--demo` the Messages, Aircraft, Map, Channels (live spectrum and waterfall), Statistics, Devices (with remote receivers), Outputs and Settings (station, alerts, database, SD-card protection, map) pages already read the live API (pages of 20, 50 or 100 from the
server, a "new messages" notice when you are not on the first page, decoded weather next to the raw text; the map
draws the tiles of OpenStreetMap, of your own tile server or an offline background, always fetched through this server); the forms of Devices, Outputs and Settings save to the configuration file, and a
refused value is shown next to its field.

Settings is one panel per area (station, retention, SD card, map, alerts, HFDL, waterfall, appearance and language,
database, aircraft data, data and danger zone), with a search box; the areas are picked from a menu on the left, tabs,
an accordion, a grid of cards or numbered steps, following the chosen layout. Appearance and language (theme, layout,
density, language) are kept in the browser. Its fields are a draft until the bar at the bottom says
otherwise: **Apply** puts them in force without writing the file (`PUT /api/config?persist=0`; a restart goes back to
the saved file), **Save** applies and writes everything in force, **Cancel** undoes everything since the last save
(`POST /api/config/revert`). `GET /api/config/state` answers `{"unsaved":true}` while an applied change is not saved.
The database and password cards keep their own buttons.

Inside a host application (the page in a frame with `?embed=1`) the page wears the host's look: its colours,
whatever theme it uses, its layout (with Sidebar menu the pages become a menu beside the content) and its density,
followed live. Every setting the host provides is hidden rather than shown disabled: appearance and language, the
station (identifier, position and frequency region, when the host gives `app.Options.Station`), the map background (the
host's map), SD-card writing and the database (when the host keeps the storage) and sign-in. "The host's map" uses the
host's tile address or, when the host's map has no tiles, an image the host draws (`fdHostBasemap` in the parent page).
The page scrolls as one document in every layout: no panel has a scroll bar of its own.

The map can also work with no internet: choose "Offline file (PMTiles)" in Settings (`map.source` = `pmtiles`,
`map.file` = the archive, relative to the configuration file). The archive must hold raster tiles (png, jpeg or
webp); vector archives are refused. No map data comes with the program: check the licence of the data you use.

The Messages page takes the whole width of the window. Quick filters cover the common fields (search, mode,
direction, type, label, channel, CRC, time, with position, hide squitters) and the advanced filter builds compound
conditions: groups of conditions joined by AND or OR, groups joined by AND or OR, over registration, flight, label,
text, type, mode, direction, channel, CRC state, position, signal, blocks, ICAO address, country and remote receiver.
The server applies them (`GET /api/messages?filter=` with the conditions as JSON, next to the simple `filter_*`
parameters), so paging stays right. Filters can be saved by name, in this browser only: nothing is sent to the
receiver and a saved filter never becomes an alert. A click on the registration, label or channel of a message adds
it to the filters.

On the Map, aircraft are drawn as coloured top-down silhouettes rotated by the course flown, with the callsign under
them and a ring in the colour of the position source; the drawings are embedded in the program. Pointing at an
aircraft shows its card (altitude, signal, country, registration and type, position source, last message); a click
keeps it open, which is how it works on a touch screen, and a click on the same aircraft or anywhere outside closes
it. The legend floats over the map and can be hidden.

In advanced mode the Channels page shows how well a channel is received: the eye diagram of its last block, the
carrier frequency error in Hz and ppm, and the blocks whose check did not close, each downloadable as IQ (cf32,
12 kHz). The demodulator records this only while the page asks for it (`GET /api/channels/{id}/eye`, `/lost` and
`/lost/{n}`); decoding is the same with it on or off.

For a collection kept with nobody watching, `diagnostics.failed_iq` writes the samples of every transmission that
failed its check (ACARS, VDL mode 2 and HFDL) to disk, within a size and age limit, downloadable one by one or as a zip (`GET /api/failed-iq`, `/api/failed-iq.zip`): see
[Capturing the transmissions that fail](docs/en/failed-iq.md). Every channel also counts, over the last hour, what it
decoded, what failed and what needed a correction, with the decoded ones by SNR or level
(`GET /api/channels/{id}/quality`, from memory, always on).

The Statistics page keeps counters that never expire: messages (from and to aircraft, positions, alerts), distinct
aircraft, flights and ground stations, messages per mode (VHF ACARS, VDL2, HFDL), decoding quality (correct CRC,
saved by correction, lost, duplicates dropped), labels and airline codes. They live in tables of their own in the
same database, by hour and, after 62 days, by local day; they hold counts only (distinct things are counted with a
HyperLogLog sketch, so no registration is kept), do not follow the message retention and survive "Delete the records".
A period filter (today, a day, a month, a year, a range of hours or any two moments, with a calendar coloured by
messages per day) picks what is shown (`GET /api/counters?from=&to=`). Each family (totals, per mode, quality, labels,
operators) is reset on its own, or all at once, only after typing RESET (`POST /api/counters/reset`), from Statistics or
from Settings > Data and danger zone.

### Measured against acarsdec

Both decoders ran on the same real IQ recordings (two sets, 19 hours, 1,728 messages that acarsdec 4.7 decoded),
one 12 kHz channel at a time:

| | Set A (10 h, one receiver) | Set B (9 h, two receivers) |
|---|---|---|
| Messages decoded identically | **955 of 960** | **764 of 768** |
| Not on that channel: copy of a strong neighbour | 4 | 1 |
| Wrong in acarsdec (the block closes here with no bit changed) | 0 | 3 |
| Missed | 1 | 0 |
| Valid messages acarsdec did not output | +8 | +15 |

The one miss is a transmitter 6.4 kHz away from its channel. A block is only delivered when its check sequence
closes and every character parity is right, so noise never becomes a message. On synthetic signals a 12 kHz channel
decodes 100 % of the blocks from 10 dB of carrier-to-noise ratio and about 95 % at 8 dB, with clock errors from
-100 to +400 ppm.

CPU, one channel at 12 kHz on a desktop PC: **0.74 s per hour of signal on a silent channel** and 2.0 s per hour on
a busy one (65 % occupied); on a Raspberry Pi 4, 0.9 s and 6 s. acarsdec spends about 7.4 s per channel-hour on the
same PC (48-52 s per hour of IQ for 7 channels, including its channelizer), so this decoder uses roughly 10 % of that
on an idle channel and 27 % on a busy one, before counting the shared channelizer. Nothing allocates per sample.

The whole chain (7 channels cut from 1.92 MS/s by one shared filter bank, then decoded) costs about the same as
acarsdec on a Raspberry Pi 4: **6.1 % of one core** processing recordings at a fixed 1.5 GHz (acarsdec 6.0 %) and
11.4 % live from a dongle at the default clock (acarsdec 11.9 %). Replaying at real-time pace at the fixed clock it
costs more, 8.2 % against 6.3 %. It uses 7 to 10 MB of memory (acarsdec 4.5 MB). On a desktop PC (i7-7700K) it is
2.5 % of one core.

## HF receivers

An **RTL-SDR Blog V3** receives HF through direct sampling. `direct_sampling` of a device (local dongle or rtl_tcp) is
automatic when empty (the Q input below 24 MHz; a V4 uses its own converter and is left alone), or `off`, `i`, `q`.
There is no tuner gain on that input, and above 14.4 MHz the ADC overlaps two images. An **Airspy HF+** uses its own
driver (`airspyhf`); it has no overall gain (`gain` stays `auto`) and its front end is `hfplus`: `agc_off`,
`agc_threshold_high`, `attenuation_db` (0 to 48 in steps of 6, with the AGC off) and `lna`. Any other HF receiver
with a **SoapySDR** module (driver `soapy`) takes `soapy`: `antenna` (the input, as the module names it), `gains` (dB
per named stage, replacing the overall gain) and `settings` (module key/value pairs written at every open), the names
being those `SoapySDRUtil --probe` lists.

All of it is edited in the **Devices** tab, which offers only what the receiver can do. Once the receiver is open, the
sample rate is planned among the rates it reports.

**HFDL.** Its physical layer (`hfdl/phy`) finds and decodes the bursts of all eight modes (300 to 1800
bit/s, single and double slot) on every channel of a wideband stream at once, with an adaptive equaliser for the
echoes and fading of HF. On 25 minutes of real recordings of three bands (RTL-SDR and Airspy HF+), every frame
dumphfdl decoded came out identical, and 67 frames passed their check sequence against its 58; synthetic bursts of all
eight modes decode identically in both. The link and network layers are in place too: squitters, every LPDU and
HFNPDU type (log-on and log-off, performance and frequency data with positions, system table, delayed echo, ACARS
with all its applications), the aircraft address cache and the ground station table, learnt from the air and kept in
a file (`hfdl/systable` also reads the libconfig-style table other decoders use; station names are not broadcast, so
they come only from such a file). On the same recordings every unit dumphfdl decoded comes out with the same fields.

A channel of mode `hfdl` (2 to 30 MHz) is received like any other and its messages go through the same applications,
store and outputs. HFDL frequencies are spread from 3 to 22 MHz and one receiver hears one band at a time, so a
receiver whose HFDL channels do not fit in one window **hops**: it stays `hfdl.schedule.dwell_min` minutes (10) on a
band, and a band planner chooses the next one from what each band delivered at that UTC hour on earlier days (it
tries every hour of every band first, and keeps visiting the least recent band now and then). With several HF
receivers each takes a different band. What it learns is kept in `hfdl-bands.json` beside the configuration.
Other keys of the `hfdl` section: `system_table` (the ground station table, default `hfdl-systable.json`, rewritten
when a newer one is heard), `table_channels` (every frequency of that table becomes a channel) and `cache_ttl_min`
(how long an aircraft's address is remembered, 60). An HFDL channel with no receiver chosen goes to every HF
receiver that has no VHF channel. On an Airspy HF+ hopping across 104 frequencies, each band switch lost a single
block of samples (about 24 ms) and the device was never reopened.

Measured against dumphfdl on the same recordings of an Airspy HF+ (five bands, 25 minutes), the whole program
(receiver, decoder, outputs) gave every ACARS message and every link message dumphfdl gave, plus one ACARS message
from a ground station 47 Hz off its frequency, and on every frequency at least as many good frames (37 against 32 on
three bands). On a Raspberry Pi 4 two such bands (25 channels at 768 kS/s) took 0.36 of a core for each band received.
A recording replayed now is stamped with the time it is replayed, so its positions are older than 5 minutes and are
left out, as they would be with any live position that old.

Settings has an HFDL card: the ground station table in force, a button to load a table file (the JSON written here
or a `systable.conf`), the hopping options and a table of what each frequency gave by UTC hour. The Channels page
takes HFDL frequencies in MHz or kHz and warns when no HF receiver is on.

## Preparing the computer

`fd-datalink setup -check` reports what a local RTL-SDR needs; `sudo fd-datalink setup` installs it on
Debian-like Linux (librtlsdr, the USB rule, the DVB-T driver block).
**First start.** When there is no `datalink.json` yet, the program says it is the first start and, on a terminal, shows
what it found about the dongle drivers (on Linux, when something is wrong, it offers to run the setup: Enter means yes).
Without a terminal (a service) it only logs one line and never asks. Later starts log one line when something stops a
dongle from working. `-no-setup-check` turns all of this off.

**No dongle found?** `fd-datalink doctor` (or `-check`) explains why, and reads only: it checks that the program is
64-bit, that the library is there, has the right architecture and loads, that the dongle has the right USB driver
(Windows: **WinUSB** on interface 0, installed with [Zadig](https://zadig.akeo.ie/); Linux: no DVB-T television driver
holding it, and an access rule) and what the drivers then list, with the steps to fix each problem. `-v` shows every
place searched, `-json` writes a file. The report shows dongle serial numbers: check them before pasting it in public.
For an **Airspy HF+** add `-hfplus`: it also checks `libairspyhf` (Debian package `libairspyhf1`) and its USB rule;
on Windows it says where to put `airspyhf.dll`.

## Troubleshooting: diagnostic commands

None of these starts the receiver or changes anything unless it says so.

| Command | What it does |
|---|---|
| `fd-datalink doctor` (or `-check`) | Explains why no dongle is found and only reads (details above). Exit code 1 when something stops a wanted dongle. |
| `fd-datalink doctor -v` | Also lists every place searched for a library, and the environment. |
| `fd-datalink doctor -json` | The same report as JSON, for a bug report (it shows dongle serial numbers: check before pasting it in public). |
| `fd-datalink doctor -lib <file or folder>` | Check a library that is not in the usual places. |
| `fd-datalink doctor -hfplus` | Also check an Airspy HF+. |
| `fd-datalink setup -check` | Reports what a local dongle needs and changes nothing. |
| `fd-datalink -no-setup-check` | Start without the check of the dongle drivers (the first start shows it, later starts log one line). |
| `fd-datalink -h` | Every command and option. |

The tool [`sdrprobe`](https://github.com/jmceara/fd-sdr) does the same from the driver library: `sdrprobe -list` lists the
receivers and `sdrprobe -doctor` explains why none is found.

## Serving the dongle to other programs

`serve` in `datalink.json` publishes the IQ of one device the receiver already uses to SDR++, GQRX or another receiver, as
a read-only rtl_tcp and/or SpyServer server (`rtl_tcp`, `spyserver` = listen addresses, `device` = the dongle to publish, required, `allow` = who may
connect, `max_clients`). It is off unless an address is set, read at start, and nobody may connect until `allow` lists the
addresses or ranges. Clients cannot retune the dongle. Details: [fd-sdr serve](https://github.com/jmceara/fd-sdr/blob/main/docs/en/serve.md).

## Login and configuration

On first use the page asks for an administrator password (8 characters or more). Only its bcrypt hash is kept, in
the configuration file, and it is never sent to the browser. Until someone signs in, the server sends nothing of the
interface: a visitor without a session gets only a small sign-in page (or the choose-a-password page on first use);
the scripts, styles, texts and data of the application are answered with 401, so nothing is there to read by a
program either. Sessions live in memory: a restart signs everyone out.
Five wrong passwords from one address block it for five minutes. The server speaks plain HTTP and listens only on
this computer by default; before opening it to a network, choose the password, and put it behind HTTPS if the
network is not yours. A forgotten password is reset by deleting `web.auth.password_hash` from the file.

`datalink.json` holds the station, receivers, channels, outputs, remote receivers, retention, alerts and the web
server. A misspelt key is refused, edits made while the program runs are followed (except the listening address),
and the file is written atomically, readable only by its owner where the system has file modes.

Settings has "Delete all records": every message, alert, aircraft and ground station is erased after a
confirmation; the configuration stays.

No dongle is used until you add it and switch it on (Devices): detecting one never takes it from another
program, and none is ever picked for you (`serve.device` also has to name one).

Every local RTL-SDR card has a **Rename…** button: it gives the dongle its own serial (and, if you want, its manufacturer
and product texts) by writing its memory (EEPROM) with the external `rtl_eeprom`. The receiver first checks that the dongle
is free (not held by a receiver here or in the host application, no known program such as dump1090 running, and it opens)
and says who holds it when it is not; then the risks are shown (it writes the dongle itself, it can leave a wrong identity,
the new serial shows only after you unplug and plug it in again, other software set up with the old serial stops finding it,
no undo except writing the old values; a copy of the whole memory is saved first, beside the configuration file) and you
type the new serial to confirm. The button is off, with instructions for your system, while `rtl_eeprom` is not installed.
API: `GET devices/identity/status`, `POST devices/identity/{check,apply,verify}`.

Devices lists the receivers found on the computer as cards, each with its state (in use here, held by the voice
receiver of the host application, shared, held by another program, unplugged, free) and the one thing it offers:
"Use for Datalink", "Release" or "Share with the voice receiver…". Nothing is typed: a configured dongle is switched
to another one of the same type from a list, and "Refresh" looks for one just plugged in. Only a receiver reached by
an address (rtl_tcp, SpyServer, SDR++ server, an IQ recording) asks for one, after its type is chosen. Sharing the
voice receiver's dongle opens a dialog that first recommends a free dongle by name, with its own "Use it instead"
button. A dongle that opens but delivers no samples for 10 seconds is reported as an error
and opened again; if it stays mute, unplug it and plug it back.

Each receiver's card edits its gain (automatic or a fixed dB), frequency correction, sample rate and antenna power
(bias-tee), and three switches that are on by default: **smart gain** (the program steps the tuner gain from what the
samples show), **follow frequency drift** (the correction moves with the transmissions decoded, at most 2 ppm a day)
and **IQ correction**. "Calibrate on a known carrier" measures the correction on a station of known frequency inside
the band being received. The Channels page chooses which receiver carries each channel; with more than one receiver
on, a channel with none chosen is not received.

## Outputs

Each output (page Outputs, key `outputs`) receives the messages that pass its filter, through a queue of its own that
drops the oldest when the destination is slow, so one stalled output never holds back the others. Types: `udp` and
`tcp` (`host:port`; TCP reconnects by itself), `airframes` (airframes.io), `mqtt`, `file` and `program`.

`format` chooses what is written. `acarsdec` (the default, and the only one airframes.io takes) is the JSON the usual
ACARS tools read, ACARS messages only. `json` writes every message, HFDL and VDL2 link messages too, with its
position, its pretty-printed text and the aircraft data. `text` writes a few lines per message for reading, with any
XML document or JSON value inside the text laid out. `basestation` writes an SBS `MSG,3` line for every position that
comes with an aircraft address; `freq_as_squawk` puts the frequency in kHz in the squawk field. It is meant for your
own programs: never send positions decoded from datalink to a public ADS-B network.

Options of `json` and `text`: `include_frames` also writes every decoded frame (HFDL squitters and MPDUs, VDL2
frames) with its raw octets in hex, and `include_corrupted` keeps the frames whose check failed. `utc` writes times
in UTC instead of local time and `milliseconds` adds them. A `file` output starts a new file every day or, with
`rotate: "hourly"`, every hour (`datalink-2026-01-31-14.txt`), and deletes those older than `keep_days`.

The type, operator and owner of an aircraft come from the host application when hosted; standalone, `aircraft_db`
names a `BaseStation.sqb` file whose `Aircraft` table is read (read only) and followed when the file is replaced.
They appear on the Messages page and in the `json` and `text` outputs.

## Remote receivers

Messages can also come from receivers on the network, with no dongle here (Devices, "Remote receivers"):

- **OpenWebRX / OpenWebRX+**: paste the link, `https://site:8073/#freq=131725000,secondary_mod=acars` fills the
  frequency and the mode. Either the site's AM audio goes through this decoder (ACARS), or you take what the site
  already decodes (also VDL2 and HFDL). Measured by replaying ten hours of real recordings as site audio: 955 of
  960 reference messages with plain audio (the same as from IQ), 954 with compressed audio.
- **SpyServer** and **rtl_tcp**: IQ over the network, decoded here. Only one narrow channel is asked for.
- **KiwiSDR** (HFDL only): `host:port` (usually 8073) or its `http://` or `https://` address; the receiver sends
  12 kHz of IQ around the HFDL carrier, decoded here. The client is the one of the fd-sdr library.

A public receiver belongs to someone else and is shared. The program says who it is, never changes a receiver's
band without your confirmation, stops when the site says it is full or the session is over, retries a dropped
link with growing waits and then gives up, and opens one session per site unless you ask for another. Messages
heard this way carry a REMOTE mark and the site's name. A list of public SpyServer receivers can be suggested; it
is off by default and, when on, is read from airspy.com's directory.

No receiver at all? The same card has a list of **examples** (public OpenWebRX receivers for ACARS, VDL2 and HFDL,
plus the live SpyServer list): choosing one fills the form, then press Add. They belong to volunteers and can be
full or offline.

## VDL mode 2

Each channel has a **mode**, ACARS or VDL2 (`"mode": "acars"` or `"vdl2"` in the channel, or the selector in the
channel table). Without one, the odd 25 kHz channels 136.725, 136.775, 136.825, 136.875, 136.925 and 136.975 MHz are
VDL mode 2 and everything else is ACARS; 136.700, 136.750, 136.800, 136.850 and 136.900 MHz carry ACARS in some
regions and VDL mode 2 in others, so set the mode there. VDL mode 2 needs a receiver that covers 136.9 MHz: ACARS
channels near 131 MHz do not fit in the same 2.4 MHz window, so two dongles on the same antenna (one per band) work
best.

What is read, layer by layer:

| Layer | Read |
|---|---|
| D8PSK 10 500 symbols/s, header, Reed-Solomon, interleaver, scrambler | everything |
| AVLC (HDLC, CRC-16), link addresses, I/S/U frames | everything |
| XID: link establishment, handoff, ground station information, parameters | every parameter, named; the ground station location and the aircraft location go on the map |
| ACARS over AVLC | same as ACARS on its own channels (labels, positions, ARINC 622, MIAM) |
| ISO 8208 packets (X.25) | header, call setup (addresses, facilities, SNDCF), data with M-bit reassembly |
| CLNP, ES-IS, IDRP | headers, addresses, CLNP segment reassembly; the compressed header of the mobile SNDCF (local reference, LREF), which real ATN traffic uses, with its segments |
| Transport (class 4) | every TPDU, concatenation, DT reassembly |
| Session (X.225) and presentation (X.226) | the short-form connect, accept and refuse units, and fully encoded data |
| Association control (X.227 ACSE) | AARQ, AARE, RLRQ, RLRE, ABRT, with the application named by its qualifier |
| Context Management (CM) | logon, update, contact, forward and end units, every field |
| CPDLC (ATN, protected mode and plain) | every uplink and downlink element of message set versions 1 and 2, named, with its values; the position report goes on the map. Elements new in version 2 are shown by name only |
| ADS-C version 2 (ATN Baseline 2) | demand, event and periodic contracts and their reports, acknowledgements, rejections and cancellations, with the projected and extended projected profiles; the reported position goes on the map |

The ATN applications are read with the unaligned Packed Encoding Rules (ITU-T X.691) from type descriptions generated
from the published ASN.1 modules of ICAO Doc 9705 and, for ADS-C and CPDLC version 2, from compiled type tables
(`internal/asn1gen`; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)). In ADS-C reports, speeds, vectors and
weather values are shown as the numbers sent, without units. The application a transport connection
carries is learnt from its association request; a unit of a connection seen only later is tried against each
application and kept only when it reads to its last bit. Each CM, CPDLC or ADS-C unit becomes a message (application
in `app`, aircraft address in `icao`, flight when the unit names it, position in `position`); so does an XID that
gives the aircraft's location. These messages are not ACARS: they stay in the receiver (pages, database, map) and are
not sent to the acarsdec-dialect outputs.

A message from a VDL mode 2 aircraft carries its ICAO address (`icao` in the API, the outputs and the database). The
advanced mode shows the latest frames of a VDL2 channel with every layer read; the statistics count its frames by
content (ACARS, XID, ATN, link control).

## Sharing a dongle in a host application

Inside a host application that also runs the airband receiver, a device of driver `shared` decodes ACARS from the
dongle the voice receiver already holds, when the channels fit in the window it is tuned to (centre and gain follow
the voice receiver). It is **not recommended**: a dongle of its own is always better, and the interface shows a
yellow notice while a share is in use. The standalone program cannot share a dongle (the option does not exist).
Taking turns (when the channels do not fit) gives the datalink 3 seconds of every 10: a message has to fit whole in
them, so expect about **1 message in 4**. Channels that need more than one frequency band (ACARS and VDL2) get one
band per slice: with two bands each is heard about 15% of the time. The interface always says how much.

## Taking turns on the program's own dongle

ACARS (around 131 MHz) and VDL2 (around 136.9 MHz) do not fit in the 2.4 MHz of one RTL-SDR. A dongle per band
receives everything. With only one, turn on *Take turns between frequency bands* on its card (Devices, or
`"allow_time_share": true`): it spends 5 seconds on each band in turn, standalone or in a host application. With two
bands each is heard about **half of the time**, with three a third, and a message cut by a change of band is lost; the
interface says so in red while it lasts. Without it the dongle stays on the band with the most channels.

## Documentation

| Topic | |
|---|---|
| [Building and testing](docs/en/building.md) | platforms, tests, version number |
| [Screenshots](docs/en/screenshots.md) | the interface, tab by tab |
| [Capturing the transmissions that fail](docs/en/failed-iq.md) | samples of the failed frames on disk, for the decoder's corpus |
| [Satellite packet channels](docs/en/satcom.md) | the `satcom` building blocks: demodulators, coding, units |
| [Contributing](CONTRIBUTING.md) | coding standards |

## Acknowledgements

FD Datalink stands on the work of others, and the project would be much poorer without them.

- **Tomasz Lemiech ([szpajder](https://github.com/szpajder))**, author of [libacars](https://github.com/szpajder/libacars),
  [dumpvdl2](https://github.com/szpajder/dumpvdl2) and [dumphfdl](https://github.com/szpajder/dumphfdl). Thank you:
  - libacars (MIT) is what we read to learn the layouts of ARINC 622 (ADS-C, CPDLC), MIAM, media advisories and OHMA,
    and the text of the CPDLC message elements; the code here is a new implementation, with provenance comments and the
    licence notice in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
  - When we asked, he generously allowed the `src/asn1` type tables of dumpvdl2 (generated with asn1c) to be
    reimplemented under a permissive licence. Without that permission ADS-C version 2 and CPDLC version 2 over VDL2 would
    not be here. We used only that folder.
  - dumpvdl2 and dumphfdl were run, as separate programs, on the same recordings and on synthetic signals, and were the
    reference against which our VDL2 and HFDL decoders were checked, frame by frame.
- **Thierry Leconte**, author of [acarsdec](https://github.com/TLeconte/acarsdec): the ACARS decoder that set the
  standard we measure against (see the comparison above) and defined the JSON dialect that most ACARS tools read. It
  was run as a separate program, never read.
- **[Airframes](https://airframes.io)**: `acars-decoder` (MIT), whose public description of message labels informed the
  flight events, and the airframes.io feed that the `airframes` output speaks to.
- **[OpenWebRX / OpenWebRX+](https://www.openwebrx.de)**, **[KiwiSDR](http://kiwisdr.com)** and **Airspy's SpyServer**,
  whose public protocols let this program use receivers that belong to volunteers; and **rtl_tcp**.
- **[Wireshark](https://www.wireshark.org)**: the ASN.1 module texts of ICAO Doc 9705 (CM, CPDLC, ULCS) used to generate
  the ATN type descriptions came from its source tree. They are not included in this repository (details in
  [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)).
- **[asn1c](https://github.com/vlm/asn1c)** by Lev Walkin (BSD-2-Clause), which compiled the tables mentioned above.
- The **RTL-SDR**, **Airspy** and **SoapySDR** projects, whose libraries this program loads at run time; the
  [fd-sdr](https://github.com/jmceara/fd-sdr) library, which is ours.
- **Alpine.js**, **Inter** and **JetBrains Mono**, bundled in the interface, and the Go modules listed in
  [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

The standards behind it all (ICAO, ARINC, RTCA/EUROCAE, ITU-T and ETSI) are listed there too. None of the GPL programs
named above is linked, ported or copied: where they are mentioned, they were used as external programs.

## Licence

[Apache License 2.0](LICENSE) · [third-party notices](THIRD_PARTY_NOTICES.md) · [disclaimer](DISCLAIMER.md)

Copyright 2026 Jonis Maurin Ceará. Third-party components keep their own licences.

## Support the project

If this program is useful to you, you can support its development with a donation on [Ko-fi](https://ko-fi.com/jmceara).
