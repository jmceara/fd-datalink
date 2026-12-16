# Captura das transmissões que falham

[← README](../../README.pt.md) · *[English](../en/failed-iq.md)*

Os casos difíceis de uma estação são as transmissões em que o receptor travou e depois não conseguiu ler: a
verificação do bloco ACARS (ou a paridade de um caractere) falhou, o Reed-Solomon ou a verificação de quadro do VDL
modo 2 falhou, a verificação de quadro do HFDL falhou. Com esta opção ligada, o receptor grava em disco as amostras de
cada uma delas, sem ninguém olhando, e o operador pode entregar uma pequena coleção de falhas reais a quem trabalha no
decodificador.

Vem desligada e não muda nada no que é decodificado.

## Configuração

```json
"diagnostics": {
  "failed_iq": {
    "enabled": true,
    "max_mb": 256,
    "max_age_days": 14,
    "modes": ["acars", "vdl2", "hfdl"]
  }
}
```

| Campo | Padrão | |
|---|---|---|
| `enabled` | `false` | grava as capturas |
| `max_mb` | 256 (0 = padrão, até 100000) | disco que as capturas podem ocupar; as mais antigas saem primeiro |
| `max_age_days` | 14 (0 = padrão, até 365) | capturas mais velhas que isso são apagadas |
| `modes` | os três | `acars`, `vdl2`, `hfdl` |

As capturas vão para a pasta `failed-iq` ao lado do arquivo de configuração, uma pasta por dia UTC. Uma configuração
mantida só em memória não tem pasta, e a opção não faz nada nesse caso.

## Proteção do disco

- O demodulador nunca espera o disco: a captura entra numa fila curta (16) e é descartada, e contada, quando a fila
  está cheia.
- Nenhuma captura é gravada enquanto o disco tiver menos de 200 MiB livres.
- Uma varredura a cada 10 minutos (e na hora, quando um limite diminui) apaga o que passou de `max_age_days` e depois
  as mais antigas até a pasta caber em `max_mb`.

## Arquivos

Cada captura são dois arquivos com o mesmo nome-base, `<hora>_<modo>_<motivo>_<canal>`:

- `.cf32`: as amostras, I e Q intercalados em float32 little-endian, na taxa do próprio canal (ACARS: a taxa do
  canal, em geral 12 kS/s; VDL modo 2: 105 kS/s, a rajada e 2 ms em volta; HFDL: 12 kS/s centrado na portadora, a
  rajada e 0,5 s em volta).
- `.json`: o sidecar do formato `iqfile` do fd-sdr (`center_hz`, `rate`, `format`, `captured_at`, `samples`), para o
  arquivo tocar pelo driver `iqfile` como está, mais `mode`, `channel`, `freq_hz` (a frequência listada), `reason`
  (ACARS `crc` ou `parity`; VDL modo 2 `rs` ou `fcs`; HFDL `fcs`), `level_db`, `snr_db` e `freq_error_hz` quando conhecidos, e `text` (o
  que foi lido, sem verificação, no ACARS).

## API

Nada disto é consultado periodicamente; o operador pede.

| Pedido | |
|---|---|
| `GET /api/failed-iq?mode=&channel=&from=&to=&offset=&limit=` | as capturas, mais novas primeiro: `items` (`path`, `time`, `mode`, `reason`, `channel`, `bytes`), `total`, `offset`, `limit` (padrão 100, no máximo 1000) e `stats` (`enabled`, `files`, `bytes`, `kept_bytes`, `dropped`, `skipped`, `disk_low`). `from` e `to` são horas RFC 3339, `to` excluído. |
| `GET /api/failed-iq/file?path=` | uma captura (`path` da lista) ou o sidecar dela (o mesmo caminho com `.json`); qualquer outro caminho é recusado. |
| `GET /api/failed-iq.zip?mode=&channel=&from=&to=` | as capturas que os filtros escolhem, cada uma com o sidecar, num zip escrito enquanto é enviado. |
| `DELETE /api/failed-iq` com `{"confirm": true}` | apaga todas as capturas; responde `{"removed": n}`. |

Respondem 404 quando o receptor não guarda capturas (configuração só em memória, ou um host que não as oferece).

## Reproduzir as capturas

`engine.ReadFailedSidecar` e `engine.ReplayCapture` passam uma captura de novo por este decodificador, num canal só
dela, e dizem quantas transmissões passaram e falharam na verificação e quantas mensagens saíram. Uma bancada feita com
elas diz, para cada captura de uma pasta ou de um zip, se agora decodifica, se ainda falha ou se nem sincroniza mais:
é assim que uma mudança no decodificador é medida contra os casos que falharam em campo.

## Qualidade por canal

Independente da captura, cada canal conta, na última hora, as transmissões que passaram na verificação, as que
falharam e as que só foram lidas graças a uma correção (bits invertidos no ACARS, bits do cabeçalho ou octetos do
Reed-Solomon no VDL modo 2, chips corrigidos pelo Viterbi no HFDL), com um histograma das decodificadas por SNR (VDL
modo 2, HFDL: dB acima do piso de ruído do canal) ou por nível (ACARS: dB do fundo de escala; o demodulador não
mantém piso de ruído). Custa alguns contadores por transmissão e responde da memória:

`GET /api/channels/{id}/quality`

```json
{"running": true, "window_s": 3600, "decoded": 412, "failed": 37, "corrected": 58, "fail_ratio": 0.0824,
 "kind": "snr", "hist": [{"from_db": 0, "count": 3}, {"from_db": 3, "count": 25}, ...]}
```

`hist` tem 11 faixas: SNR a partir de 0 dB de 3 em 3, nível a partir de -60 dB de 6 em 6; a primeira faixa também
guarda tudo abaixo dela, a última tudo acima.
