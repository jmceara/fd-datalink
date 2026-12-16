# Capturing the transmissions that fail

[← README](../../README.md) · *[Português](../pt/capturas-com-falha.md)*

The hard cases of a station are the transmissions the receiver locked on and then could not read: the ACARS block
check (or a character parity) failed, VDL mode 2 Reed-Solomon or the frame check failed, the HFDL frame check failed.
With this option on, the receiver writes the samples of each of them to disk, with nobody watching, so the operator
can hand a small collection of real failures to whoever works on the decoder.

It is off by default and changes nothing in what is decoded.

## Configuration

```json
"diagnostics": {
  "failed_iq": {
    "enabled": true,
    "max_mb": 256,
    "max_age_days": 14,
    "modes": ["acars", "vdl2", "hfdl"]
  }
}
```

| Field | Default | |
|---|---|---|
| `enabled` | `false` | write the captures |
| `max_mb` | 256 (0 = default, up to 100000) | disk the captures may take; the oldest are removed first |
| `max_age_days` | 14 (0 = default, up to 365) | captures older than this are removed |
| `modes` | all three | `acars`, `vdl2`, `hfdl` |

The captures go to the folder `failed-iq` next to the configuration file, one folder per UTC day. A configuration
kept only in memory has no folder, and the option does nothing there.

## Protecting the disk

- The demodulator never waits for the disk: a capture goes into a short queue (16) and is dropped, and counted, when
  the queue is full.
- No capture is written while the disk has less than 200 MiB free.
- A sweep every 10 minutes (and at once when a limit is lowered) removes what is older than `max_age_days`, then the
  oldest until the folder fits `max_mb`.

## Files

Each capture is two files with the same base name, `<time>_<mode>_<reason>_<channel>`:

- `.cf32`: the samples, interleaved little-endian float32 I and Q, at the channel's own rate (ACARS: the channel
  rate, usually 12 kS/s; VDL mode 2: 105 kS/s, the burst and 2 ms around it; HFDL: 12 kS/s centred on the carrier,
  the burst and 0.5 s around it).
- `.json`: the sidecar of the fd-sdr `iqfile` format (`center_hz`, `rate`, `format`, `captured_at`, `samples`), so the
  file replays through the `iqfile` driver as it is, plus `mode`, `channel`, `freq_hz` (the listed frequency),
  `reason` (ACARS `crc` or `parity`; VDL mode 2 `rs` or `fcs`; HFDL `fcs`), `level_db`, `snr_db` and `freq_error_hz` when known, and `text`
  (what was read, unverified, for ACARS).

## API

None of these is polled; the operator asks for them.

| Request | |
|---|---|
| `GET /api/failed-iq?mode=&channel=&from=&to=&offset=&limit=` | the captures, newest first: `items` (`path`, `time`, `mode`, `reason`, `channel`, `bytes`), `total`, `offset`, `limit` (default 100, at most 1000) and `stats` (`enabled`, `files`, `bytes`, `kept_bytes`, `dropped`, `skipped`, `disk_low`). `from` and `to` are RFC 3339 times, `to` excluded. |
| `GET /api/failed-iq/file?path=` | one capture (`path` from the list) or its sidecar (the same path with `.json`); any other path is refused. |
| `GET /api/failed-iq.zip?mode=&channel=&from=&to=` | the captures the filters select, each with its sidecar, in one zip written while it is sent. |
| `DELETE /api/failed-iq` with `{"confirm": true}` | removes every capture; answers `{"removed": n}`. |

They answer 404 when the receiver keeps no captures (a configuration kept only in memory, or a host that gives none).

## Replaying the captures

`engine.ReadFailedSidecar` and `engine.ReplayCapture` run one capture through this decoder again, on a channel of its
own, and report how many transmissions passed and failed their check and how many messages came out. A bench built on
them says, for each capture of a folder or a zip, whether it decodes now, still fails, or no longer synchronises:
that is how a change to the decoder is measured against the cases that failed in the field.

## Channel quality

Independently of the capture, every channel counts, over the last hour, the transmissions that passed their check,
those that failed it and those read only thanks to a correction (ACARS bits flipped, VDL mode 2 header bits or
Reed-Solomon octets fixed, HFDL chips the Viterbi decoder corrected), with a histogram of the decoded ones by SNR (VDL
mode 2, HFDL: dB over the channel's noise floor) or by level (ACARS: dB of full scale; its demodulator keeps no noise
floor). It costs a few counters per transmission and answers from memory:

`GET /api/channels/{id}/quality`

```json
{"running": true, "window_s": 3600, "decoded": 412, "failed": 37, "corrected": 58, "fail_ratio": 0.0824,
 "kind": "snr", "hist": [{"from_db": 0, "count": 3}, {"from_db": 3, "count": 25}, ...]}
```

`hist` has 11 bins: SNR from 0 dB in steps of 3, level from -60 dB in steps of 6; the first bin also holds everything
below it, the last everything above.
