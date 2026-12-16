# Propagation and reach

[← README](../../README.md) · *[Português](../pt/cobertura.md)*

Two statistics kept in memory (never read from the database to answer a request), written to `coverage.json` next to
the configuration file about once an hour and when the program stops. The last 31 UTC days are kept.

## HFDL propagation

HF propagation follows the sun, so the same ground station is loud at one hour and silent at another. For every HFDL
segment whose frame check passed, the receiver notes the ground station (the sender of a squitter or an uplink, the
addressee of a downlink), the band (the whole MHz of the frequency: 8977 kHz is band 8) and the UTC hour.

| Request | Answer |
|---|---|
| `GET /api/hfdl/propagation?days=N` | `days` (1 to 31, default 7) and `cells`: one per ground station, band and UTC hour, summed over the last `days` UTC days (today included): `station` (the number in the system table), `name`, `band_mhz`, `hour`, `messages` (data segments), `squitters`, `best_snr_db`, `last_day`. |

`404` when the instance keeps no statistics; `400` for a `days` outside 1 to 31.

## VHF reach (polar diagram)

For every ACARS or VDL mode 2 message heard by this station that carries a position (read from the text or given by
the link), the program computes the distance and the bearing from the antenna and keeps, for each 10 degree sector
(sector 0 starts at north) and each altitude band, the farthest aircraft and how many were counted. Altitude bands:
below 10000 ft, 10000 to 20000, 20000 to 30000, 30000 to 40000, 40000 and above, and unknown altitude. A position
farther than 450 km is dropped (it is a decoding error, not a reception), and so is one heard by a remote receiver
(another antenna). Nothing is counted while the station position is unknown.

| Request | Answer |
|---|---|
| `GET /api/coverage/polar?mode=&days=N` | `mode` (`acars`, `vdl2` or `all`, default `all`), `days` (1 to 31, default 30), `limit_km` (450), `station` (`[lat, lon]`, absent when unknown), `alt_from_ft` (the lower edge of the first five bands) and `sectors`: 36 entries with `from_deg`, `max_km`, `n` and `by_alt` (six entries of `max_km` and `n`). |

`404` when the instance keeps no statistics; `400` for an unknown `mode` or `days` outside 1 to 31.
