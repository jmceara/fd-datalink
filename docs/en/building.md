# Building and testing

[← README](../../README.md) · *[Português](../pt/compilacao.md)*

Supported targets: `linux/amd64`, `linux/arm64`, `windows/amd64`, `darwin/amd64`, `darwin/arm64`.
The SDR library is expected next to this folder (`../fd-sdr`).

```bash
go run ./internal/dev test           # go test, CGO_ENABLED=0
go run ./internal/dev race           # race detector (needs gcc or clang)
go run ./internal/dev build          # this machine, into bin/
go run ./internal/dev build all      # every platform
```

## Version and build number

The version is `MAJOR.MINOR.PATCH.BUILD`. `version/VERSION` holds the first three numbers and is edited by
hand; `version/build.num` holds the build number. **Both are committed** and embedded in the binary. Every
build and test run made through the runner (or `make`) advances the number once: commit it with your
change; if two branches advanced it, keep the larger number.
