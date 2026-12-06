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
`--demo` as telas ficam vazias. O arquivo de configuração e o login já funcionam; a maioria dos formulários das
telas ainda não grava nele (os níveis de exibição, a largura do filtro de um canal e a senha gravam).

## Experimentar

Ele compila ao lado da biblioteca SDR (`../fd-sdr`). Go, versão estável atual; só 64 bits (Linux
amd64/arm64, Windows amd64, macOS amd64/arm64).

```bash
go run ./cmd/datalink --demo          # http://127.0.0.1:8091, dados fictícios
go run ./cmd/datalink                 # a interface vazia, com ./datalink.json
```

| Opção | Padrão | |
|---|---|---|
| `-config` | `datalink.json` | arquivo de configuração, criado na primeira alteração |
| `-listen` | `web.listen` do arquivo (`127.0.0.1:8091`) | endereço em que atende |
| `--demo` | desligado | dados fictícios, sem arquivo, sem login |

## Login e configuração

No primeiro uso a página pede uma senha de administrador (8 caracteres ou mais). Só o hash bcrypt dela é guardado,
no arquivo de configuração, e ele nunca é enviado ao navegador. As sessões ficam na memória: reiniciar desconecta
todos. Cinco senhas erradas de um mesmo endereço o bloqueiam por cinco minutos. O servidor fala HTTP simples e, por
padrão, só atende neste computador; antes de abri-lo a uma rede, escolha a senha, e coloque-o atrás de HTTPS se a
rede não for sua. Senha esquecida se redefine apagando `web.auth.password_hash` do arquivo.

O `datalink.json` guarda a estação, os receptores, canais, saídas, receptores remotos, retenção, alertas e o
servidor web. Chave escrita errada é recusada, edições feitas com o programa rodando são acompanhadas (menos o
endereço de escuta), e o arquivo é gravado de forma atômica, legível só pelo dono onde o sistema tem permissões de
arquivo.

## Documentação

| Assunto | |
|---|---|
| [Compilação e testes](docs/pt/compilacao.md) | plataformas, testes, número de versão |
| [Como contribuir](CONTRIBUTING.pt.md) | padrões de código |

## Licença

[Apache License 2.0](LICENSE) · [avisos de terceiros](THIRD_PARTY_NOTICES.md) · [aviso legal](DISCLAIMER.pt.md)
