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
pages are empty. The configuration file and the login already work; most forms of the pages do not save to it yet
(the display levels, the filter width of a channel and the password do).

## Try it

It builds next to the SDR library (`../fd-sdr`). Go, current stable release; 64-bit only (Linux
amd64/arm64, Windows amd64, macOS amd64/arm64).

```bash
go run ./cmd/datalink --demo          # http://127.0.0.1:8091, fictitious data
go run ./cmd/datalink                 # the empty interface, with ./datalink.json
```

| Flag | Default | |
|---|---|---|
| `-config` | `datalink.json` | configuration file, created on the first change |
| `-listen` | `web.listen` of the file (`127.0.0.1:8091`) | address to serve on |
| `--demo` | off | fictitious data, no file, no login |

## Login and configuration

On first use the page asks for an administrator password (8 characters or more). Only its bcrypt hash is kept, in
the configuration file, and it is never sent to the browser. Sessions live in memory: a restart signs everyone out.
Five wrong passwords from one address block it for five minutes. The server speaks plain HTTP and listens only on
this computer by default; before opening it to a network, choose the password, and put it behind HTTPS if the
network is not yours. A forgotten password is reset by deleting `web.auth.password_hash` from the file.

`datalink.json` holds the station, receivers, channels, outputs, remote receivers, retention, alerts and the web
server. A misspelt key is refused, edits made while the program runs are followed (except the listening address),
and the file is written atomically, readable only by its owner where the system has file modes.

## Documentation

| Topic | |
|---|---|
| [Building and testing](docs/en/building.md) | platforms, tests, version number |
| [Contributing](CONTRIBUTING.md) | coding standards |

## Licence

[Apache License 2.0](LICENSE) · [third-party notices](THIRD_PARTY_NOTICES.md) · [disclaimer](DISCLAIMER.md)
