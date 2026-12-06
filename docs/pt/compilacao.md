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

## Reproduzir gravações reais

`acars/phy/corpus_test.go` decodifica janelas de gravações reais de IQ (arquivos CU8 com o `.json` do gravador) e
compara com a saída de um decodificador de referência (`.ref.jsonl`, uma mensagem JSON por linha). As gravações são
grandes e não ficam no repositório; o teste é ignorado a menos que `FD_DATALINK_CORPUS` aponte uma pasta com os
arquivos `.cu8`/`.json` e uma pasta `ref/` com as referências.

```bash
FD_DATALINK_CORPUS=/dados/iq FD_DATALINK_CORPUS_FILES=rec1.cu8,rec2.cu8 go test -count=1 ./acars/phy -run Corpus -v
```

`FD_DATALINK_CORPUS_RATE` (taxa do canal, padrão 12000), `FD_DATALINK_CORPUS_MAX` (mensagens por arquivo) e
`FD_DATALINK_CORPUS_ALWAYS` (desliga o portão do decodificador) são opcionais. A última linha informa quantas
mensagens da referência saíram idênticas, quantas faltaram e quantos blocos com CRC válido a referência não listou.
