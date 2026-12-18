# Canais de pacotes por satélite (banda L): camada física, codificação e unidades

*[English](../en/satcom.md)*

`satcom/` reúne os blocos dos canais de pacotes Aero transportados por satélites geoestacionários. Por enquanto é uma
biblioteca: nada na interface web nem na cadeia do receptor a usa ainda.

| Pacote | O que faz |
|---|---|
| `satcom/phy` | BPSK (laço de Costas e relógio de Gardner), QPSK com deslocamento (laço de portadora; a fase do símbolo é achada com `SearchOffset`) e MSK (discriminador de frequência com o desvio da portadora removido). Saem bits suaves: 0 zero certo, 255 um certo, 128 sem informação. |
| `satcom/fec` | O embaralhador de 15 estágios, o entrelaçador de 64 linhas, o código convolucional de comprimento de restrição 7 e taxa 1/2 com Viterbi suave, e o CRC-16 de uma unidade. |
| `satcom/plan` | Diz se um canal pode ser recebido com um SDR e o que falta (antena, conversor). |
| `satcom/frame` | A tabela de taxas, o cabeçalho do quadro, as unidades de controle de canal, a busca da palavra única (as duas polaridades, com tolerância), a unidade de sinalização de 12 bytes com seu CRC e a tabela de tipos de mensagem do canal P. |

## O que está verificado

Tudo é testado com sinais sintéticos: desvio de frequência, desvio de fase, ruído, desvio do relógio de símbolo, erros
espalhados no canal, apagamentos e uma rajada inteira por todos os blocos (unidades, código convolucional, embaralhador,
entrelaçador, erros e de volta). **Nenhum sinal real foi decodificado**: as convenções (polinômios, semente, permutação,
ordem dos bits) vêm da leitura de um decodificador de código aberto sob licença MIT e ainda não foram conferidas contra
uma gravação.

## Paridade com o decodificador de referência

| Item | Estado |
|---|---|
| BPSK 600 e 1200 bit/s | feito (sintético) |
| OQPSK 10,5 kbit/s | feito (sintético) |
| MSK | feito (sintético) |
| 2,4, 4,8, 6, 5,25, 8,4 e 21 kbit/s | na tabela de taxas, não decodificados (8,4 usa código perfurado) |
| Embaralhador, entrelaçador, Viterbi, CRC-16, palavra única, unidade de sinalização | feito |
| Unidades de controle de canal (frequência, taxa, feixe pontual) | feito |
| ACARS por satélite, ADS-C, CPDLC a partir das unidades de dados | não feito: falta a remontagem dos dados do usuário; o consumidor previsto é `apps/arinc622` |
| Lógica dos canais R, T e C (modo rajada, acompanhamento de atribuição) | não feito |
| Banda C | só planejamento (`satcom/plan`): precisa de conversor e antena parabólica |
| Voz | fora: nota de licença na base de conhecimento do projeto; depende da decisão do dono |
| Conferência com gravação | não feito: sem antena nem gravação |
