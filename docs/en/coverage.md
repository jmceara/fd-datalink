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
