# Compilação e testes

[← README](../../README.pt.md) · *[English](../en/building.md)*

Alvos suportados: `linux/amd64`, `linux/arm64`, `windows/amd64`, `darwin/amd64`, `darwin/arm64`.
A biblioteca SDR é esperada ao lado desta pasta (`../fd-sdr`).

```bash
go run ./internal/dev test           # go test, CGO_ENABLED=0
go run ./internal/dev race           # detector de corridas (precisa de gcc ou clang)
go run ./internal/dev build          # esta máquina, em bin/
go run ./internal/dev build all      # todas as plataformas
```

## Versão e número de build

A versão é `MAJOR.MINOR.PATCH.BUILD`. `version/VERSION` guarda os três primeiros números e é editado à mão;
`version/build.num` guarda o número de build. **Os dois são versionados** e embutidos no binário. Cada
build e cada rodada de testes feita pelo executor (ou `make`) avança o número uma vez: faça commit junto com
a alteração; se dois ramos avançaram, fique com o maior.
