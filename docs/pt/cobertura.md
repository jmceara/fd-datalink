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
