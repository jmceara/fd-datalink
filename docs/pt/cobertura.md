# Propagação e alcance

[← README](../../README.pt.md) · *[English](../en/coverage.md)*

Duas estatísticas mantidas em memória (nunca lidas do banco para responder a uma requisição), gravadas em
`coverage.json` ao lado do arquivo de configuração cerca de uma vez por hora e quando o programa termina. Guardam-se
os últimos 31 dias UTC.

## Propagação do HFDL

A propagação em HF acompanha o sol: a mesma estação de solo é forte numa hora e muda em outra. Para cada segmento HFDL
cujo teste de quadro passou, o receptor anota a estação de solo (quem enviou um squitter ou um uplink, ou o destinatário
de um downlink), a faixa (os MHz inteiros da frequência: 8977 kHz é a faixa 8) e a hora UTC.

| Requisição | Resposta |
|---|---|
| `GET /api/hfdl/propagation?days=N` | `days` (1 a 31, padrão 7) e `cells`: uma por estação de solo, faixa e hora UTC, somadas nos últimos `days` dias UTC (hoje incluído): `station` (o número na tabela do sistema), `name`, `band_mhz`, `hour`, `messages` (segmentos de dados), `squitters`, `best_snr_db`, `last_day`. |

`404` quando a instância não guarda estatísticas; `400` para `days` fora de 1 a 31.

## Alcance em VHF (diagrama polar)

Para cada mensagem ACARS ou VDL modo 2 ouvida por esta estação que traga uma posição (lida do texto ou dada pelo
enlace), o programa calcula a distância e o rumo a partir da antena e guarda, para cada setor de 10 graus (o setor 0
começa no norte) e cada faixa de altitude, a aeronave mais distante e quantas foram contadas. Faixas de altitude: abaixo
de 10000 ft, 10000 a 20000, 20000 a 30000, 30000 a 40000, 40000 ou mais, e altitude desconhecida. Uma posição a mais de
450 km é descartada (é erro de decodificação, não recepção), assim como a ouvida por um receptor remoto (outra antena).
Nada é contado enquanto a posição da estação é desconhecida.

| Requisição | Resposta |
|---|---|
| `GET /api/coverage/polar?mode=&days=N` | `mode` (`acars`, `vdl2` ou `all`, padrão `all`), `days` (1 a 31, padrão 30), `limit_km` (450), `station` (`[lat, lon]`, ausente quando desconhecida), `alt_from_ft` (o limite inferior das cinco primeiras faixas) e `sectors`: 36 entradas com `from_deg`, `max_km`, `n` e `by_alt` (seis entradas de `max_km` e `n`). |

`404` quando a instância não guarda estatísticas; `400` para `mode` desconhecido ou `days` fora de 1 a 31.
