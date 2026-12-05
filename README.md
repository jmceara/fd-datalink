# FD Datalink

*[Português](README.pt.md)*

**A decoder of aeronautical datalink with a web interface**, written in Go on top of
[fd-sdr](../fd-sdr). The first target is **VHF ACARS** with an inexpensive SDR receiver; VDL2, HFDL and
satellite (Inmarsat Aero) are planned.

> [!WARNING]
> **This software was created with artificial intelligence tools. It comes with no warranty, and you use
> it entirely at your own risk.** It must not be used for aviation or safety purposes. Receiving, storing
> or sharing radio messages may be restricted where you live: complying with the law is your
> responsibility. Read the full [disclaimer](DISCLAIMER.md).

## Status

**Early development: nothing is decoded yet.** The web interface can already be walked through with fictitious
data (`--demo`): messages, aircraft, map, channels with the spectrum and waterfall, statistics, devices, outputs
and settings, in English, Portuguese and Spanish, light and dark, on a computer or a phone. Without `--demo` the
pages are empty. Nothing you change in them is saved yet.

## Try it

It builds next to the SDR library (`../fd-sdr`). Go, current stable release; 64-bit only (Linux
amd64/arm64, Windows amd64, macOS amd64/arm64).

```bash
go run ./cmd/datalink --demo          # http://127.0.0.1:8091, fictitious data
go run ./cmd/datalink                 # the empty interface
```

## Documentation

| Topic | |
|---|---|
| [Building and testing](docs/en/building.md) | platforms, tests, version number |
| [Contributing](CONTRIBUTING.md) | coding standards |

## Licence

[Apache License 2.0](LICENSE) · [third-party notices](THIRD_PARTY_NOTICES.md) · [disclaimer](DISCLAIMER.md)
