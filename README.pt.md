# FD Datalink

*[English](README.md)*

**Um decodificador de datalink aeronáutico com interface web**, escrito em Go sobre a
[fd-sdr](../fd-sdr). O primeiro alvo é o **ACARS em VHF** com um receptor SDR barato; VDL2, HFDL e
satélite (Inmarsat Aero) estão planejados.

> [!WARNING]
> **Este software foi criado com ferramentas de inteligência artificial. Não há garantia nenhuma, e o uso
> é inteiramente por sua conta e risco.** Não pode ser usado para fins aeronáuticos ou de segurança.
> Receber, armazenar ou compartilhar mensagens de rádio pode ser restrito onde você mora: cumprir a lei é
> responsabilidade sua. Leia o [aviso legal](DISCLAIMER.pt.md) completo.

## Situação

**Desenvolvimento inicial: nada é decodificado ainda.** A interface web já pode ser percorrida com dados
fictícios (`--demo`): mensagens, aeronaves, mapa, canais com espectro e cascata, estatísticas, dispositivos,
saídas e configurações, em inglês, português e espanhol, claro e escuro, no computador ou no celular. Sem
`--demo` as telas ficam vazias. Nada do que se altera nelas é gravado ainda.

## Experimentar

Ele compila ao lado da biblioteca SDR (`../fd-sdr`). Go, versão estável atual; só 64 bits (Linux
amd64/arm64, Windows amd64, macOS amd64/arm64).

```bash
go run ./cmd/datalink --demo          # http://127.0.0.1:8091, dados fictícios
go run ./cmd/datalink                 # a interface vazia
```

## Documentação

| Assunto | |
|---|---|
| [Compilação e testes](docs/pt/compilacao.md) | plataformas, testes, número de versão |
| [Como contribuir](CONTRIBUTING.pt.md) | padrões de código |

## Licença

[Apache License 2.0](LICENSE) · [avisos de terceiros](THIRD_PARTY_NOTICES.md) · [aviso legal](DISCLAIMER.pt.md)
