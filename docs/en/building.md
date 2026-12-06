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

## Replaying real recordings

`acars/phy/corpus_test.go` decodes windows of real IQ recordings (CU8 files with the recorder's `.json` sidecar) and
compares them with the output of a reference decoder (`.ref.jsonl`, one JSON message per line). The recordings are
large and are not in the repository; the test is skipped unless `FD_DATALINK_CORPUS` names a folder with the
`.cu8`/`.json` files and a `ref/` folder with the references.

```bash
FD_DATALINK_CORPUS=/data/iq FD_DATALINK_CORPUS_FILES=rec1.cu8,rec2.cu8 go test -count=1 ./acars/phy -run Corpus -v
```

`FD_DATALINK_CORPUS_RATE` (channel rate, default 12000), `FD_DATALINK_CORPUS_MAX` (messages per file) and
`FD_DATALINK_CORPUS_ALWAYS` (decoder gate off) are optional. The last line reports how many reference messages were
decoded identically, how many were missed and how many CRC-verified blocks the reference did not list.
