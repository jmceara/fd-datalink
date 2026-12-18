# Canais de pacotes por satélite (banda L): camada física, codificação e unidades

*[English](../en/satcom.md)*

`satcom/` reúne os blocos dos canais de pacotes Aero transportados por satélites geoestacionários. Por enquanto é uma
biblioteca: nada na interface web nem na cadeia do receptor a usa ainda.

| Pacote | O que faz |
|---|---|
| `satcom/phy` | BPSK (laço de Costas e relógio de Gardner), QPSK com deslocamento (laço de portadora; a fase do símbolo é achada com `SearchOffset`) e MSK (discriminador de frequência com o desvio da portadora removido). Saem bits suaves: 0 zero certo, 255 um certo, 128 sem informação. |
| `satcom/fec` | O embaralhador de 15 estágios, o entrelaçador de 64 linhas, o código convolucional de comprimento de restrição 7 e taxa 1/2 com Viterbi suave, e o CRC-16 de uma unidade. |
| `satcom/frame` | A busca da palavra única (as duas polaridades, com tolerância), a unidade de sinalização de 12 bytes com seu CRC e a tabela de tipos de mensagem do canal P. |

## O que está verificado

Tudo é testado com sinais sintéticos: desvio de frequência, desvio de fase, ruído, desvio do relógio de símbolo, erros
espalhados no canal, apagamentos e uma rajada inteira por todos os blocos (unidades, código convolucional, embaralhador,
entrelaçador, erros e de volta). **Nenhum sinal real foi decodificado**: as convenções (polinômios, semente, permutação,
ordem dos bits) vêm da leitura de um decodificador de código aberto sob licença MIT e ainda não foram conferidas contra
uma gravação.

## Ainda não feito

A tabela de taxas de 600 a 10 500 bit/s e o enquadramento em rajada/contínuo por tipo de canal; a camada de mensagens
(ACARS por satélite, ADS-C, CPDLC, identificação de aeronave e satélite); banda C; voz (precisa antes de uma nota de
licença e patente do codec e da aprovação do dono).
