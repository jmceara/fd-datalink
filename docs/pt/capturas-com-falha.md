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
  canal, em geral 12 kS/s; VDL modo 2: 105 kS/s; HFDL: 12 kS/s centrado na portadora).
- `.json`: o sidecar do formato `iqfile` do fd-sdr (`center_hz`, `rate`, `format`, `captured_at`, `samples`), para o
  arquivo tocar pelo driver `iqfile` como está, mais `mode`, `channel`, `freq_hz` (a frequência listada), `reason`
  (`crc`, `parity`, `header`, `rs`, `fcs`), `level_db`, `snr_db` e `freq_error_hz` quando conhecidos, e `text` (o
  que foi lido, sem verificação, no ACARS).
