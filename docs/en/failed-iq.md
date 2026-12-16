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
  rate, usually 12 kS/s; VDL mode 2: 105 kS/s; HFDL: 12 kS/s centred on the carrier).
- `.json`: the sidecar of the fd-sdr `iqfile` format (`center_hz`, `rate`, `format`, `captured_at`, `samples`), so the
  file replays through the `iqfile` driver as it is, plus `mode`, `channel`, `freq_hz` (the listed frequency),
  `reason` (`crc`, `parity`, `header`, `rs`, `fcs`), `level_db`, `snr_db` and `freq_error_hz` when known, and `text`
  (what was read, unverified, for ACARS).
