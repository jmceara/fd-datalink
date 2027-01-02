# FD Datalink

*[English](README.md)*

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="branding/svg/logo-on-dark.svg">
    <img src="branding/svg/logo-on-light.svg" alt="fd-datalink" width="420">
  </picture>
</p>

**Um decodificador de datalink aeronáutico com interface web**, escrito em Go. Ele decodifica **ACARS em VHF**,
**VDL modo 2** (inclusive as camadas ATN) e **HFDL** com receptores SDR baratos, guarda as mensagens em um banco de
dados, mostra num mapa e envia para onde você quiser. É um binário único, sem cgo, e roda de um computador de mesa a um
Raspberry Pi de 64 bits.

O FD Datalink é uma **implementação independente, escrita do zero em Go**. Não é cópia nem fork do
[acarsdec](https://github.com/TLeconte/acarsdec), do [dumpvdl2](https://github.com/szpajder/dumpvdl2) nem do
[dumphfdl](https://github.com/szpajder/dumphfdl), que o inspiraram e contra os quais ele é medido
(veja os [Agradecimentos](#agradecimentos)).

> [!WARNING]
> **Este software foi criado com ferramentas de inteligência artificial. Não há garantia nenhuma, e o uso
> é inteiramente por sua conta e risco.** Não pode ser usado para fins aeronáuticos ou de segurança.
> Receber, armazenar ou compartilhar mensagens de rádio pode ser restrito onde você mora: cumprir a lei é
> responsabilidade sua. Leia o [aviso legal](DISCLAIMER.pt.md) completo.

![Mensagens: a lista e a mensagem decodificada](docs/images/messages.png)
*A aba Mensagens. Mensagens, aeronaves e sinais das capturas de tela são fictícios (`--demo`).*

| ![Mapa](docs/images/map.png) | ![Canais](docs/images/channels.png) |
|---|---|
| Aeronaves e estações de solo no mapa | Canais com espectro e cascata |

[Ver todas as capturas de tela](docs/pt/screenshots.md)

## O que ele faz

**Receber**

- **ACARS** em VHF (cerca de 131 MHz), **VDL modo 2** (cerca de 136,9 MHz) e **HFDL** (3 a 22 MHz), vários canais ao
  mesmo tempo com um receptor, com um banco de filtros compartilhado: o custo cresce devagar com o número de canais.
- **RTL-SDR** (inclusive HF por amostragem direta), **Airspy HF+**, qualquer receptor **SoapySDR**, `rtl_tcp`,
  **SpyServer**, **KiwiSDR** (HFDL) e **OpenWebRX / OpenWebRX+**, ou uma gravação. Um dongle só é usado quando você
  escolhe.
- **Salto de banda** no HFDL, com um planejador que aprende que banda entrega em cada hora UTC.
- Ganho inteligente, calibração de frequência numa portadora conhecida com acompanhamento da deriva e correção de IQ.

**Decodificar**

- A camada física do ACARS com CRC e paridades conferidos e correção suave de bits fracos; o VDL2 até a aplicação
  (AVLC, XID, ISO 8208, CLNP, transporte, sessão, apresentação, ACSE, Context Management, CPDLC, ADS-C v2); as camadas
  de enlace e rede do HFDL com a tabela de estações de solo.
- A camada de aplicação: labels, categorias, país da matrícula, posições, METAR/TAF/ATIS, CPDLC e ADS-C FANS-1/A
  (ARINC 622), AFN, MIAM, avisos de mídia e OHMA. Cada voo ganha uma linha do tempo com os horários OOOI, ETA,
  combustível e relatórios de manutenção, e as mensagens são agrupadas em conversas.

**Guardar e mostrar**

- SQLite por padrão, MariaDB ou PostgreSQL por configuração; mantido na RAM e gravado em lotes para poupar um cartão SD.
- Contadores que nunca expiram, com filtro de período e zeragem que pede para digitar RESET.
- Interface em português, inglês e espanhol, dez temas de cor, cinco layouts e duas densidades, em computador ou
  celular; um mapa que funciona sem internet (seu próprio arquivo PMTiles).

**Enviar**

- UDP, TCP, MQTT, **airframes.io**, arquivos diários ou por hora, ou um programa, no dialeto JSON do acarsdec, JSON
  completo, texto ou BaseStation, cada saída com seu filtro e sua fila.

**Prático**

- Senha de administrador, API HTTP e WebSocket, um binário com a interface embutida; também pode rodar embutido em
  outra aplicação Go.

**Ainda não disponível:** satélite (Inmarsat Aero).

## Início rápido

Os **programas prontos** para Windows x64, Linux x64 e Linux ARM64 estão na
[página de releases](https://github.com/jmceara/fd-datalink/releases) (veja
[Executando um binário pronto](#executando-um-binário-pronto)). Só há suporte a sistemas de 64 bits.

Para compilar a partir do código, clone os dois repositórios **lado a lado** (Go 1.25 ou mais novo, 64 bits):

```bash
git clone https://github.com/jmceara/fd-sdr.git
git clone https://github.com/jmceara/fd-datalink.git
cd fd-datalink
go run ./cmd/datalink --demo          # http://127.0.0.1:8091, dados fictícios
```

Ou, no Linux e no macOS, deixe o script ver o que falta, perguntar antes de instalar, compilar e iniciar:

```bash
./deploy/run.sh
```

No Windows (PowerShell): `.\deploy\run.ps1`. Abra `http://127.0.0.1:8091` e crie a senha de administrador.

## Executando um binário pronto

Baixe o pacote do seu sistema na [página de releases](https://github.com/jmceara/fd-datalink/releases), descompacte e
leia o `README.md` de dentro. Confira o download com o `SHA256SUMS`.

**Windows.** Ponha a pasta onde quiser e inicie o programa dela: ele guarda `datalink.json` e o banco de dados na pasta
em que é iniciado. Para um dongle RTL-SDR rode `.\fd-datalink-windows-amd64.exe setup`, que diz o que falta (a
biblioteca do RTL-SDR, o driver WinUSB com o [Zadig](https://zadig.akeo.ie/)); para um Airspy HF+ acrescente `-hfplus`.
O programa **ainda não é assinado**, então o SmartScreen pode avisar: *Mais informações > Executar assim mesmo*,
somente para um arquivo de fonte em que você confia.

**Linux e Raspberry Pi OS (64 bits).** Use `linux-amd64` num PC e `linux-arm64` num Raspberry Pi:

```bash
tar xzf fd-datalink-*-linux-arm64.tar.gz && cd fd-datalink-*-linux-arm64
sudo ./fd-datalink-linux-arm64 setup        # librtlsdr, regra USB, bloqueio do driver DVB-T
./fd-datalink-linux-arm64
```

`deploy/fd-datalink.service` é uma unidade do systemd para iniciar no boot. O servidor fala HTTP puro e atende só neste
computador por padrão; antes de abri-lo para uma rede, escolha a senha e ponha-o atrás de HTTPS.

## Situação

Primeiro release público. Verificado: os testes automáticos (inclusive uma passada com o detector de corrida), os
decodificadores em gravações reais de ACARS VHF, VDL2 e HFDL feitas com receptores RTL-SDR e Airspy HF+, contra o
acarsdec e o dumphfdl (números abaixo), e o programa num PC e num Raspberry Pi 4. **Não verificado:** as aplicações
ATN do VDL2 (CPDLC e ADS-C) em grande quantidade de tráfego real (são testadas em vetores construídos a partir das
especificações e conferidas com o dumpvdl2), o pacote do Windows num computador recém-instalado e o macOS em hardware.

## Como funciona

A camada física do ACARS decodifica: a partir do baseband de um canal (ou de
áudio AM) entrega blocos com a sequência de verificação e a paridade dos caracteres conferidas, corrigindo bits
fracos quando o resultado é inequívoco. A camada de aplicação lê o que a mensagem diz: descrição e categoria dos labels em três idiomas, o país da
matrícula, relatórios de posição, METAR/TAF/ATIS encontrados no texto e decodificados (o texto cru é sempre
mantido), CPDLC e ADS-C FANS-1/A (ARINC 622, com o CRC conferido; relatórios e pedidos de contrato do ADS-C),
logon AFN, MIAM (transferência única e quadros de transferência de arquivo), avisos de mídia e OHMA; nas gravações
reais todas as mensagens ARINC 622 passaram no CRC e todas as de CPDLC foram decodificadas. Cada voo ganha uma linha do tempo com os horários OOOI (saída, decolagem, pouso, chegada), a hora estimada de chegada, o combustível a bordo e os relatórios de manutenção, e as mensagens são agrupadas em conversas (um diálogo CPDLC do pedido à resposta, os contratos ADS-C de uma aeronave com um órgão, uma mensagem e a sua confirmação); a API entrega as duas coisas. O receptor funciona de ponta a ponta: dongles (ou uma gravação, ou um [receptor remoto](#receptores-remotos)) alimentam o
decodificador, as mensagens são guardadas (SQLite por padrão; MariaDB ou PostgreSQL por configuração), ficam na RAM
e vão ao disco em lotes para poupar o cartão SD, são pesquisadas e paginadas pela API, empurradas ao vivo por
WebSocket e enviadas por UDP ou TCP (JSON do acarsdec, JSON completo, texto ou BaseStation), para o airframes.io, por
MQTT, para arquivos diários ou por hora ou para um programa ([Saídas](#saídas)). A interface web pode ser percorrida com dados fictícios (`--demo`):
mensagens, aeronaves, mapa, canais com espectro e cascata, estatísticas, dispositivos, saídas e configurações, em
inglês, português e espanhol, em dez temas de cores, cinco layouts (Padrão, Menu lateral, Acordeão, Assistente,
Central) e duas densidades, no computador ou no celular. Sem `--demo` as telas Mensagens, Aeronaves, Mapa, Canais (espectro e cascata ao vivo), Estatísticas, Dispositivos (com receptores remotos), Saídas e Configurações (estação, alertas, banco de dados, proteção do cartão SD, mapa) já leem a API ao vivo (páginas de 20, 50 ou 100 vindas do servidor, aviso de
"mensagens novas" quando você não está na primeira página, meteorologia decodificada junto do texto cru; o mapa
desenha os ladrilhos do OpenStreetMap, de um servidor seu ou um fundo offline, sempre buscados por este servidor); os
formulários de Dispositivos, Saídas e Configurações gravam no arquivo de configuração, e um valor recusado aparece
junto do seu campo.

As Configurações são um painel por área (estação, retenção, cartão SD, mapa, alertas, HFDL, cascata, aparência e
idioma, banco de dados, dados das aeronaves, dados e zona de perigo), com uma busca; as áreas são escolhidas num menu à
esquerda, em abas, num acordeão, numa grade de cartões ou em passos numerados, conforme o layout escolhido. Aparência e
idioma (tema, layout, densidade, idioma) ficam guardados no navegador. Os campos são um rascunho até a
barra de baixo dizer o contrário: **Aplicar** põe em uso sem gravar o arquivo (`PUT /api/config?persist=0`; ao
reiniciar volta ao arquivo salvo), **Salvar** aplica e grava tudo o que está em uso, **Cancelar** desfaz tudo desde o
último salvar (`POST /api/config/revert`). `GET /api/config/state` responde `{"unsaved":true}` enquanto há uma
alteração aplicada e não salva. Os cartões de banco de dados e de senha mantêm os botões próprios.

Dentro de um aplicativo hospedeiro (a página num frame com `?embed=1`) a página veste a aparência do hospedeiro: as
cores dele, seja qual for o tema, o layout (com Menu lateral as páginas viram um menu ao lado do conteúdo) e a
densidade, seguidos ao vivo. Toda configuração que o hospedeiro fornece fica oculta, e não desabilitada: aparência e
idioma, a estação (identificador, posição e região de frequências, quando o hospedeiro passa `app.Options.Station`), o
fundo do mapa (o mapa do hospedeiro), a gravação no cartão SD e o banco de dados (quando o hospedeiro guarda os dados) e
o acesso. "Mapa do hospedeiro" usa o endereço de blocos dele ou, quando o mapa dele não tem blocos, uma imagem que o
hospedeiro desenha (`fdHostBasemap` na página mãe). A página rola como um documento só em todos os layouts: nenhum
painel tem barra de rolagem própria.

O mapa também funciona sem internet: escolha "Arquivo offline (PMTiles)" nas Configurações (`map.source` =
`pmtiles`, `map.file` = o arquivo, relativo ao arquivo de configuração). O arquivo precisa ter ladrilhos de imagem
(png, jpeg ou webp); arquivos vetoriais são recusados. Nenhum dado de mapa acompanha o programa: confira a licença
dos dados que usar.

A tela Mensagens ocupa toda a largura da janela. Filtros rápidos cobrem os campos comuns (busca, modo, sentido,
tipo, label, canal, CRC, horário, com posição, ocultar squitters) e o filtro avançado monta condições compostas:
grupos de condições unidas por E ou OU, grupos unidos por E ou OU, sobre matrícula, voo, label, texto, tipo, modo,
sentido, canal, estado do CRC, posição, sinal, blocos, endereço ICAO, país e receptor remoto. Quem aplica é o
servidor (`GET /api/messages?filter=` com as condições em JSON, ao lado dos parâmetros simples `filter_*`), então a
paginação continua certa. Filtros podem ser salvos com um nome, só neste navegador: nada é enviado ao receptor e um
filtro salvo nunca vira alerta. Um clique na matrícula, no label ou no canal de uma mensagem a acrescenta aos
filtros.

No Mapa, as aeronaves são silhuetas coloridas vistas de cima, giradas pelo rumo percorrido, com o indicativo embaixo
e um anel na cor da origem da posição; os desenhos vêm embutidos no programa. Apontar para uma aeronave mostra o
cartão dela (altitude, sinal, país, matrícula e tipo, origem da posição, última mensagem); um clique o mantém aberto,
que é como funciona numa tela de toque, e um clique na mesma aeronave ou em qualquer lugar fora o fecha. A legenda
flutua sobre o mapa e pode ser ocultada.

No modo avançado a tela Canais mostra como um canal está sendo recebido: o diagrama de olho do último bloco, o
erro de frequência da portadora em Hz e ppm, e os blocos que não fecharam a verificação, cada um baixável como IQ
(cf32, 12 kHz). O demodulador só registra isso enquanto a página pede (`GET /api/channels/{id}/eye`, `/lost` e
`/lost/{n}`); a decodificação é a mesma com ou sem.

Para uma coleção juntada sem ninguém olhando, `diagnostics.failed_iq` grava em disco as amostras de cada transmissão
que falhou na verificação (ACARS, VDL modo 2 e HFDL), dentro de um limite de tamanho e de idade, baixáveis uma a uma ou em zip (`GET /api/failed-iq`, `/api/failed-iq.zip`): veja
[Captura das transmissões que falham](docs/pt/capturas-com-falha.md). Cada canal também conta, na última hora, o que
decodificou, o que falhou e o que precisou de correção, com as decodificadas por SNR ou nível
(`GET /api/channels/{id}/quality`, da memória, sempre ligado).

A tela Estatísticas guarda contadores que nunca expiram: mensagens (da aeronave e para a aeronave, posições,
alertas), aeronaves, voos e estações de solo distintos, mensagens por modo (VHF ACARS, VDL2, HFDL), qualidade da
decodificação (CRC correto, salvas pela correção, perdidas, duplicadas descartadas), labels e códigos de companhia
aérea. Ficam em tabelas próprias no mesmo banco, por hora e, depois de 62 dias, por dia local; guardam só contagens
(o que é distinto é contado com um esboço HyperLogLog, então nenhuma matrícula fica guardada), não seguem a retenção
das mensagens e sobrevivem a "Apagar os registros". Um filtro de período (hoje, um dia, um mês, um ano, uma faixa de
horas ou dois momentos quaisquer, com um calendário colorido pelas mensagens por dia) escolhe o que aparece
(`GET /api/counters?from=&to=`). Cada família (totais, por modo, qualidade, labels, operadores) é zerada sozinha, ou
todas de uma vez, só depois de digitar RESET (`POST /api/counters/reset`), pelas Estatísticas ou por Configurações >
Dados e zona de perigo.

### Medido contra o acarsdec

Os dois decodificadores rodaram nas mesmas gravações reais de IQ (dois conjuntos, 19 horas, 1.728 mensagens que o
acarsdec 4.7 decodificou), um canal de 12 kHz por vez:

| | Conjunto A (10 h, um receptor) | Conjunto B (9 h, dois receptores) |
|---|---|---|
| Mensagens decodificadas idênticas | **955 de 960** | **764 de 768** |
| Não são daquele canal: cópia de um vizinho forte | 4 | 1 |
| Erradas no acarsdec (aqui o bloco fecha sem mudar nenhum bit) | 0 | 3 |
| Perdidas | 1 | 0 |
| Mensagens válidas que o acarsdec não emitiu | +8 | +15 |

A única perda é um transmissor 6,4 kHz fora do canal. Um bloco só é entregue quando a sequência de verificação fecha
e a paridade de todos os caracteres está certa, então ruído nunca vira mensagem. Em sinais sintéticos, um canal de
12 kHz decodifica 100 % dos blocos a partir de 10 dB de relação portadora-ruído e cerca de 95 % em 8 dB, com erros de
relógio de -100 a +400 ppm.

CPU, um canal a 12 kHz num PC de mesa: **0,74 s por hora de sinal num canal silencioso** e 2,0 s por hora num canal
ocupado (65 %); num Raspberry Pi 4, 0,9 s e 6 s. O acarsdec gasta cerca de 7,4 s por canal-hora no mesmo PC (48-52 s
por hora de IQ para 7 canais, com o canalizador), então este decodificador usa cerca de 10 % disso num canal ocioso e
27 % num ocupado, sem contar o canalizador compartilhado. Nada é alocado por amostra.

A cadeia inteira (7 canais tirados de 1,92 MS/s por um banco de filtros compartilhado, e decodificados) custa mais ou
menos o mesmo que o acarsdec num Raspberry Pi 4: **6,1 % de um núcleo** processando gravações com relógio fixo em
1,5 GHz (acarsdec 6,0 %) e 11,4 % ao vivo de um dongle no relógio padrão (acarsdec 11,9 %). Reproduzindo em ritmo real
com o relógio fixo custa mais: 8,2 % contra 6,3 %. Usa de 7 a 10 MB de memória (acarsdec 4,5 MB). Num PC de mesa
(i7-7700K) são 2,5 % de um núcleo.

## Receptores de HF

Um **RTL-SDR Blog V3** recebe HF por *direct sampling*. O `direct_sampling` de um dispositivo (dongle local ou rtl_tcp)
é automático quando vazio (entrada Q abaixo de 24 MHz; o V4 usa o próprio conversor e não é trocado), ou `off`, `i`,
`q`. Nessa entrada não há ganho do sintonizador e, acima de 14,4 MHz, o ADC sobrepõe duas imagens. O **Airspy HF+**
usa o driver próprio (`airspyhf`); ele não tem ganho geral (`gain` fica `auto`) e os ajustes de entrada ficam em
`hfplus`: `agc_off`, `agc_threshold_high`, `attenuation_db` (0 a 48 em passos de 6, com o AGC desligado) e `lna`.
Qualquer outro receptor de HF com módulo **SoapySDR** (driver `soapy`) aceita `soapy`: `antenna` (a entrada, com o
nome que o módulo usa), `gains` (dB por estágio nomeado, no lugar do ganho geral) e `settings` (pares chave/valor do
módulo gravados a cada abertura), com os nomes que o `SoapySDRUtil --probe` lista.

Tudo isso se edita na aba **Dispositivos**, que oferece só o que o receptor faz. Com o receptor aberto, a taxa de
amostragem é planejada entre as que ele informa.

**HFDL.** A camada física (`hfdl/phy`) encontra e decodifica as rajadas dos oito modos (300 a 1800
bit/s, slot simples e duplo) em todos os canais de um fluxo largo ao mesmo tempo, com um equalizador adaptativo para
os ecos e o desvanecimento do HF. Em 25 minutos de gravações reais de três faixas (RTL-SDR e Airspy HF+), todo quadro
que o dumphfdl decodificou saiu idêntico, e 67 quadros passaram na sequência de verificação contra 58 dele; rajadas
sintéticas dos oito modos decodificam iguais nos dois. As camadas de enlace e de rede também estão prontas: squitters,
todos os tipos de LPDU e HFNPDU (logon e logoff, performance data e frequency data com posições, tabela de estações,
eco atrasado, ACARS com todas as suas aplicações), o cache de endereços das aeronaves e a tabela de estações de solo,
aprendida pelo ar e guardada em arquivo (`hfdl/systable` também lê a tabela em texto estilo libconfig que outros
decodificadores usam; os nomes das estações não são transmitidos, então só vêm de um arquivo assim). Nas mesmas
gravações, toda unidade que o dumphfdl decodificou sai com os mesmos campos.

Um canal de modo `hfdl` (2 a 30 MHz) é recebido como qualquer outro e as mensagens passam pelas mesmas aplicações,
armazenamento e saídas. As frequências do HFDL se espalham de 3 a 22 MHz e um receptor ouve uma faixa por vez; por
isso um receptor cujos canais HFDL não cabem em uma janela **salta**: fica `hfdl.schedule.dwell_min` minutos (10) em
uma faixa, e um planejador de faixas escolhe a próxima pelo que cada faixa entregou naquela hora UTC nos dias
anteriores (antes ele experimenta todas as horas de todas as faixas, e de vez em quando volta à faixa visitada há
mais tempo). Com vários receptores de HF, cada um fica em uma faixa diferente. O que ele aprende fica em
`hfdl-bands.json`, ao lado da configuração. Outras chaves da seção `hfdl`: `system_table` (a tabela de estações de
solo, padrão `hfdl-systable.json`, regravada quando uma mais nova é ouvida), `table_channels` (toda frequência dessa
tabela vira um canal) e `cache_ttl_min` (quanto tempo o endereço de uma aeronave é lembrado, 60). Um canal HFDL sem
receptor escolhido vai para todo receptor de HF que não tenha canal de VHF. Em um Airspy HF+ saltando entre 104
frequências, cada troca de faixa perdeu um único bloco de amostras (cerca de 24 ms) e o dispositivo nunca foi reaberto.

Medido contra o dumphfdl nas mesmas gravações de um Airspy HF+ (cinco faixas, 25 minutos), o programa inteiro
(receptor, decodificador, saídas) deu toda mensagem ACARS e toda mensagem de enlace que o dumphfdl deu, mais uma
mensagem ACARS de uma estação de solo 47 Hz fora da sua frequência, e em toda frequência pelo menos tantos quadros
bons quanto ele (37 contra 32 em três faixas). Num Raspberry Pi 4, duas dessas faixas (25 canais a 768 kS/s) gastaram
0,36 de um núcleo por faixa recebida. Uma gravação reproduzida agora recebe a hora da reprodução, então as posições
dela ficam com mais de 5 minutos e são deixadas de fora, como seria com qualquer posição ao vivo tão velha.

As Configurações têm um cartão HFDL: a tabela de estações de solo em vigor, um botão para carregar um arquivo de
tabela (o JSON gravado aqui ou um `systable.conf`), as opções de salto e uma tabela do que cada frequência deu por hora
UTC. A aba Canais aceita frequências HFDL em MHz ou kHz e avisa quando nenhum receptor de HF está ligado.

## Preparando o computador

`fd-datalink setup -check` mostra o que um RTL-SDR local precisa; `sudo fd-datalink setup` instala no Linux
tipo Debian (librtlsdr, regra USB, bloqueio do driver de TV DVB-T).
**Primeira execução.** Quando ainda não existe `datalink.json`, o programa avisa que é a primeira vez e, em um terminal,
mostra o que achou sobre os drivers do dongle (no Linux, se algo estiver errado, oferece rodar o setup: Enter significa sim).
Sem terminal (um serviço) só registra uma linha no log e nunca pergunta. Nas execuções seguintes registra uma linha quando
algo impede o dongle de funcionar. `-no-setup-check` desliga tudo isso.

**Nenhum dongle encontrado?** `fd-datalink doctor` (ou `-check`) explica por quê e só lê: confere se o programa é de 64 bits,
se a biblioteca está lá, é da arquitetura certa e carrega, se o dongle tem o driver USB certo (Windows: **WinUSB** na
interface 0, instalado com o [Zadig](https://zadig.akeo.ie/); Linux: sem o driver de TV DVB-T segurando e com regra de acesso)
e o que os drivers listam, com os passos para corrigir cada problema. `-v` mostra todos os lugares procurados, `-json` gera
um arquivo. O relatório mostra números de série: confira antes de colar em público.
Para um **Airspy HF+**, acrescente `-hfplus`: verifica também a `libairspyhf` (pacote Debian `libairspyhf1`) e a sua
regra USB; no Windows, diz onde colocar a `airspyhf.dll`.

## Diagnóstico: comandos para achar problemas

Nenhum destes inicia o receptor nem altera algo, salvo onde está dito.

| Comando | O que faz |
|---|---|
| `fd-datalink doctor` (ou `-check`) | Explica por que nenhum dongle aparece e só lê (detalhes acima). Código de saída 1 quando algo impede um dongle desejado. |
| `fd-datalink doctor -v` | Mostra também todos os lugares procurados para a biblioteca e o ambiente. |
| `fd-datalink doctor -json` | O mesmo relatório em JSON, para um relato de problema (traz números de série: confira antes de colar em público). |
| `fd-datalink doctor -lib <arquivo ou pasta>` | Confere uma biblioteca que não está nos lugares usuais. |
| `fd-datalink doctor -hfplus` | Confere também um Airspy HF+. |
| `fd-datalink setup -check` | Mostra o que um dongle local precisa e não altera nada. |
| `fd-datalink -no-setup-check` | Inicia sem a verificação dos drivers do dongle (a primeira execução a mostra, as seguintes registram uma linha). |
| `fd-datalink -h` | Todos os comandos e opções. |

A ferramenta [`sdrprobe`](https://github.com/jmceara/fd-sdr) faz o mesmo a partir da biblioteca de drivers: `sdrprobe -list`
lista os receptores e `sdrprobe -doctor` explica por que nenhum aparece.

## Servir o dongle a outros programas

`serve` no `datalink.json` publica o IQ de um dispositivo que o receptor já usa para o SDR++, GQRX ou outro receptor, como
servidor rtl_tcp e/ou SpyServer somente leitura (`rtl_tcp`, `spyserver` = endereços de escuta, `device` = o dongle a publicar, obrigatório, `allow` = quem
pode conectar, `max_clients`). Fica desligado enquanto nenhum endereço é dado, é lido ao iniciar, e ninguém conecta até
que `allow` liste os endereços ou faixas. Os clientes não mudam a sintonia do dongle. Detalhes: [serve do fd-sdr](https://github.com/jmceara/fd-sdr/blob/main/docs/pt/serve.md).

## Login e configuração

No primeiro uso a página pede uma senha de administrador (8 caracteres ou mais). Só o hash bcrypt dela é guardado,
no arquivo de configuração, e ele nunca é enviado ao navegador. Enquanto ninguém entrou, o servidor não envia nada da interface: quem não tem
sessão recebe só uma página pequena de login (ou a de escolher a senha, no primeiro uso); scripts, estilos, textos e
dados do aplicativo respondem 401, então também não há o que um programa ler. As sessões ficam na memória: reiniciar desconecta
todos. Cinco senhas erradas de um mesmo endereço o bloqueiam por cinco minutos. O servidor fala HTTP simples e, por
padrão, só atende neste computador; antes de abri-lo a uma rede, escolha a senha, e coloque-o atrás de HTTPS se a
rede não for sua. Senha esquecida se redefine apagando `web.auth.password_hash` do arquivo.

O `datalink.json` guarda a estação, os receptores, canais, saídas, receptores remotos, retenção, alertas e o
servidor web. Chave escrita errada é recusada, edições feitas com o programa rodando são acompanhadas (menos o
endereço de escuta), e o arquivo é gravado de forma atômica, legível só pelo dono onde o sistema tem permissões de
arquivo.

Configurações tem "Apagar todos os registros": mensagens, alertas, aeronaves e estações de solo são apagados após
uma confirmação; a configuração fica.

O cartão de cada receptor edita o ganho (automático ou um valor fixo em dB), a correção de frequência, a taxa de
amostragem e a alimentação da antena (bias-tee), além de três chaves ligadas por padrão: **ganho inteligente** (o
programa move o ganho do sintonizador conforme as amostras), **seguir a deriva de frequência** (a correção acompanha
as transmissões decodificadas, no máximo 2 ppm por dia) e **correção de IQ**. "Calibrar em uma portadora conhecida"
mede a correção numa estação de frequência conhecida dentro da faixa recebida. A tela Canais escolhe qual receptor
leva cada canal; com mais de um receptor ligado, um canal sem receptor escolhido não é recebido.

Nenhum dongle é usado antes de você adicioná-lo e ligá-lo (Dispositivos): detectar um nunca o tira de outro
programa, e nenhum é escolhido por você (`serve.device` também precisa nomear um).

Todo cartão de RTL-SDR local tem o botão **Renomear…**: ele dá ao dongle um serial próprio (e, se quiser, os textos de
fabricante e produto) gravando a memória (EEPROM) dele com o `rtl_eeprom` externo. O receptor primeiro confere que o dongle
está livre (não é usado por um receptor aqui nem na aplicação hospedeira, não há programa conhecido como o dump1090 rodando e ele
abre) e diz quem o segura quando não está; depois os riscos são mostrados (grava no próprio dongle, pode deixá-lo com identidade
errada, o serial novo só aparece depois de desconectar e conectar de novo, outros programas configurados com o serial antigo
deixam de achá-lo, não há desfazer a não ser gravar os valores antigos; uma cópia da memória inteira é salva antes, ao lado do
arquivo de configuração) e você digita o serial novo para confirmar. O botão fica desligado, com instruções para o seu sistema,
enquanto o `rtl_eeprom` não está instalado. API: `GET devices/identity/status`, `POST devices/identity/{check,apply,verify}`.

Dispositivos lista os receptores encontrados no computador como cartões, cada um com o seu estado (em uso aqui,
com o receptor de voz da aplicação hospedeira, compartilhado, com outro programa, desconectado, livre) e a única
ação que oferece: "Usar no Datalink", "Liberar" ou "Compartilhar com o receptor de voz…". Nada é digitado: um dongle
configurado é trocado por outro do mesmo tipo numa lista, e "Atualizar" acha o que acabou de ser conectado. Só um
receptor alcançado por endereço (rtl_tcp, SpyServer, servidor SDR++, uma gravação IQ) pede um, depois de escolhido o
tipo. Compartilhar o dongle do receptor de voz abre um diálogo que primeiro recomenda um dongle livre pelo nome, com
o seu próprio botão "Usar este". Um dongle que abre mas não entrega amostras por 10 segundos
aparece com erro e é aberto de novo; se continuar mudo, desconecte e conecte outra vez.

## Saídas

Cada saída (aba Saídas, chave `outputs`) recebe as mensagens que passam pelo seu filtro, por uma fila própria que
descarta as mais antigas quando o destino está lento, então uma saída travada nunca segura as outras. Tipos: `udp` e
`tcp` (`host:porta`; o TCP se reconecta sozinho), `airframes` (airframes.io), `mqtt`, `file` e `program`.

`format` escolhe o que é escrito. `acarsdec` (o padrão, e o único que o airframes.io aceita) é o JSON que as
ferramentas ACARS de costume leem, só mensagens ACARS. `json` escreve toda mensagem, inclusive as de enlace do HFDL e
do VDL2, com a posição, o texto formatado e os dados da aeronave. `text` escreve algumas linhas por mensagem para
leitura, com qualquer documento XML ou valor JSON dentro do texto formatado. `basestation` escreve uma linha SBS
`MSG,3` para cada posição que vem com endereço de aeronave; `freq_as_squawk` põe a frequência em kHz no campo squawk.
É para os seus programas: nunca envie posições decodificadas do datalink a uma rede ADS-B pública.

Opções de `json` e `text`: `include_frames` também escreve todo quadro decodificado (squitters e MPDUs do HFDL,
quadros VDL2) com os octetos crus em hexadecimal, e `include_corrupted` mantém os quadros cuja verificação falhou.
`utc` escreve os horários em UTC em vez da hora local e `milliseconds` acrescenta os milissegundos. Uma saída `file`
começa um arquivo novo a cada dia ou, com `rotate: "hourly"`, a cada hora (`datalink-2026-01-31-14.txt`), e apaga os
mais velhos que `keep_days`.

O tipo, o operador e o dono de uma aeronave vêm da aplicação hospedeira quando hospedado; sozinho, `aircraft_db`
indica um arquivo `BaseStation.sqb` cuja tabela `Aircraft` é lida (só leitura) e acompanhada quando o arquivo é
trocado. Eles aparecem na aba Mensagens e nas saídas `json` e `text`.

## Receptores remotos

As mensagens também podem vir de receptores na rede, sem dongle aqui (Dispositivos, "Receptores remotos"):

- **OpenWebRX / OpenWebRX+**: cole o link; `https://site:8073/#freq=131725000,secondary_mod=acars` preenche a
  frequência e o modo. Ou o áudio AM do site passa por este decodificador (ACARS), ou você aproveita o que o site
  já decodifica (também VDL2 e HFDL). Medido reproduzindo dez horas de gravações reais como áudio de site: 955 de
  960 mensagens de referência com áudio sem compressão (o mesmo que a partir do IQ), 954 com áudio comprimido.
- **SpyServer** e **rtl_tcp**: IQ pela rede, decodificado aqui. Só um canal estreito é pedido.
- **KiwiSDR** (só HFDL): `host:porta` (em geral 8073) ou o endereço `http://` ou `https://`; o receptor envia
  12 kHz de IQ em torno da portadora do HFDL, decodificados aqui. O cliente é o da biblioteca fd-sdr.

Um receptor público é de outra pessoa e é compartilhado. O programa se identifica, nunca muda a faixa de um
receptor sem a sua confirmação, para quando o site diz que está cheio ou que a sessão acabou, tenta de novo uma
ligação caída com esperas crescentes e depois desiste, e abre uma sessão por site a menos que você peça outra. As
mensagens ouvidas assim levam o selo REMOTO e o nome do site. Uma lista de receptores SpyServer públicos pode ser
sugerida; vem desligada e, quando ligada, é lida do diretório do airspy.com.

Sem receptor nenhum? O mesmo cartão tem uma lista de **exemplos** (receptores OpenWebRX públicos para ACARS, VDL2 e
HFDL, mais a lista SpyServer ao vivo): escolher um preenche o formulário, depois é só Adicionar. Eles são de
voluntários e podem estar lotados ou fora do ar.

## VDL modo 2

Cada canal tem um **modo**, ACARS ou VDL2 (`"mode": "acars"` ou `"vdl2"` no canal, ou o seletor na tabela de canais).
Sem ele, os canais ímpares de 25 kHz 136,725, 136,775, 136,825, 136,875, 136,925 e 136,975 MHz são VDL modo 2 e o
resto é ACARS; 136,700, 136,750, 136,800, 136,850 e 136,900 MHz levam ACARS em algumas regiões e VDL modo 2 em outras,
então indique o modo nesses. O VDL modo 2 precisa de um receptor que cubra 136,9 MHz: os canais ACARS perto de 131 MHz
não cabem na mesma janela de 2,4 MHz, por isso dois dongles na mesma antena (um por faixa) é o melhor arranjo.

O que é lido, camada por camada:

| Camada | Lido |
|---|---|
| D8PSK 10 500 símbolos/s, cabeçalho, Reed-Solomon, intercalador, scrambler | tudo |
| AVLC (HDLC, CRC-16), endereços de enlace, quadros I/S/U | tudo |
| XID: estabelecimento de enlace, handoff, informação da estação de solo, parâmetros | todos os parâmetros, com nome; a posição da estação de solo e a da aeronave vão para o mapa |
| ACARS sobre AVLC | o mesmo que o ACARS nos seus canais (labels, posições, ARINC 622, MIAM) |
| Pacotes ISO 8208 (X.25) | cabeçalho, estabelecimento de chamada (endereços, facilidades, SNDCF), dados com remontagem pelo bit M |
| CLNP, ES-IS, IDRP | cabeçalhos, endereços, remontagem dos segmentos CLNP; o cabeçalho comprimido do SNDCF móvel (referência local, LREF), que o tráfego ATN real usa, com seus segmentos |
| Transporte (classe 4) | todas as TPDUs, concatenação, remontagem das DT |
| Sessão (X.225) e apresentação (X.226) | as unidades curtas de conexão, aceite e recusa, e os dados totalmente codificados |
| Controle de associação (X.227 ACSE) | AARQ, AARE, RLRQ, RLRE, ABRT, com a aplicação nomeada pelo qualificador |
| Context Management (CM) | logon, atualização, contato, encaminhamento e encerramento, todos os campos |
| CPDLC (ATN, modo protegido e simples) | todos os elementos de subida e descida dos conjuntos de mensagens versões 1 e 2, com nome e valores; o relatório de posição vai para o mapa. Elementos novos da versão 2 aparecem só pelo nome |
| ADS-C versão 2 (ATN Baseline 2) | contratos sob demanda, por evento e periódicos e seus relatórios, confirmações, recusas e cancelamentos, com os perfis projetado e projetado estendido; a posição informada vai para o mapa |

As aplicações ATN são lidas com as Packed Encoding Rules não alinhadas (ITU-T X.691) a partir de descrições de tipo
geradas dos módulos ASN.1 publicados no ICAO Doc 9705 e, para ADS-C e CPDLC versão 2, de tabelas de tipos compiladas
(`internal/asn1gen`; ver [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)). Nos relatórios ADS-C, velocidades, vetores
e valores meteorológicos aparecem como os números enviados, sem unidade. A aplicação que uma conexão de transporte
leva é aprendida no pedido de associação; a unidade de uma conexão vista só depois é tentada contra cada aplicação e
mantida apenas quando é lida até o último bit. Cada unidade CM, CPDLC ou ADS-C vira uma mensagem (aplicação em `app`,
endereço da aeronave em `icao`, voo quando a unidade o nomeia, posição em `position`); o mesmo vale para um XID que
dá a posição da aeronave. Essas mensagens não são ACARS: ficam no receptor (páginas, banco, mapa) e não vão para as
saídas no dialeto do acarsdec.

A mensagem de uma aeronave em VDL modo 2 leva o endereço ICAO dela (`icao` na API, nas saídas e no banco). O modo
avançado mostra os últimos quadros de um canal VDL2 com cada camada lida; as estatísticas contam os quadros por
conteúdo (ACARS, XID, ATN, controle de enlace).

## Dividir um dongle em uma aplicação hospedeira

Dentro de uma aplicação hospedeira que também roda o receptor airband, um dispositivo do driver `shared` decodifica ACARS
a partir do dongle que o receptor de voz já usa, quando os canais cabem na janela em que ele está sintonizado (centro e
ganho seguem o receptor de voz). **Não é recomendado**: um dongle próprio é sempre melhor, e a interface mostra um aviso
amarelo enquanto houver divisão. O programa standalone não divide dongle (a opção não existe).
Em revezamento (quando os canais não cabem), o datalink recebe 3 segundos a cada 10: a mensagem precisa caber inteira
neles, então espere cerca de **1 mensagem em 4**. Canais que precisam de mais de uma faixa de frequência (ACARS e VDL2)
ganham uma faixa por vez: com duas, cada uma é ouvida cerca de 15% do tempo. A interface sempre informa quanto.

## Revezamento no dongle do próprio programa

ACARS (perto de 131 MHz) e VDL2 (perto de 136,9 MHz) não cabem nos 2,4 MHz de um RTL-SDR. Um dongle por faixa recebe
tudo. Com um só, ligue *Revezar entre faixas de frequência* no cartão dele (Dispositivos, ou
`"allow_time_share": true`): ele passa 5 segundos em cada faixa, sozinho ou em uma aplicação hospedeira. Com duas faixas
cada uma é ouvida cerca de **metade do tempo**, com três um terço, e a mensagem cortada por uma troca de faixa se perde;
a interface avisa em vermelho enquanto durar. Sem isso o dongle fica na faixa com mais canais.

## Documentação

| Assunto | |
|---|---|
| [Compilação e testes](docs/pt/compilacao.md) | plataformas, testes, número de versão |
| [Capturas de tela](docs/pt/screenshots.md) | a interface, aba por aba |
| [Captura das transmissões que falham](docs/pt/capturas-com-falha.md) | amostras dos quadros com falha em disco, para o corpus do decodificador |
| [Canais de pacotes por satélite](docs/pt/satcom.md) | os blocos de `satcom`: demoduladores, codificação, unidades |
| [Como contribuir](CONTRIBUTING.pt.md) | padrões de código |

## Agradecimentos

O FD Datalink se apoia no trabalho de outras pessoas, e o projeto seria muito mais pobre sem elas.

- **Tomasz Lemiech ([szpajder](https://github.com/szpajder))**, autor da [libacars](https://github.com/szpajder/libacars),
  do [dumpvdl2](https://github.com/szpajder/dumpvdl2) e do [dumphfdl](https://github.com/szpajder/dumphfdl). Obrigado:
  - a libacars (MIT) é o que lemos para aprender os formatos do ARINC 622 (ADS-C, CPDLC), MIAM, avisos de mídia e OHMA,
    e o texto dos elementos de mensagem do CPDLC; o código daqui é uma implementação nova, com comentários de origem e o
    aviso de licença em [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
  - Quando perguntamos, ele autorizou generosamente que as tabelas de tipos de `src/asn1` do dumpvdl2 (geradas com o
    asn1c) fossem reimplementadas sob licença permissiva. Sem essa permissão o ADS-C versão 2 e o CPDLC versão 2 sobre
    VDL2 não estariam aqui. Usamos somente essa pasta.
  - O dumpvdl2 e o dumphfdl foram executados, como programas separados, sobre as mesmas gravações e sobre sinais
    sintéticos, e foram a referência com que nossos decodificadores de VDL2 e HFDL foram conferidos, quadro a quadro.
- **Thierry Leconte**, autor do [acarsdec](https://github.com/TLeconte/acarsdec): o decodificador de ACARS que fixou o
  padrão com que nos medimos (veja a comparação acima) e definiu o dialeto JSON que a maioria das ferramentas de ACARS
  lê. Foi executado como programa separado, nunca lido.
- **[Airframes](https://airframes.io)**: o `acars-decoder` (MIT), cuja descrição pública dos labels de mensagem
  orientou os eventos de voo, e o feed do airframes.io com o qual a saída `airframes` conversa.
- **[OpenWebRX / OpenWebRX+](https://www.openwebrx.de)**, **[KiwiSDR](http://kiwisdr.com)** e o **SpyServer da Airspy**,
  cujos protocolos públicos deixam este programa usar receptores de voluntários; e o **rtl_tcp**.
- **[Wireshark](https://www.wireshark.org)**: os textos dos módulos ASN.1 do ICAO Doc 9705 (CM, CPDLC, ULCS) usados
  para gerar as descrições de tipos do ATN vieram da árvore de código dele. Não estão incluídos neste repositório
  (detalhes em [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)).
- **[asn1c](https://github.com/vlm/asn1c)**, de Lev Walkin (BSD-2-Clause), que compilou as tabelas citadas acima.
- Os projetos **RTL-SDR**, **Airspy** e **SoapySDR**, cujas bibliotecas este programa carrega em tempo de execução; e a
  biblioteca [fd-sdr](https://github.com/jmceara/fd-sdr), que é nossa.
- **Alpine.js**, **Inter** e **JetBrains Mono**, embutidos na interface, e os módulos Go listados em
  [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

As normas por trás de tudo (ICAO, ARINC, RTCA/EUROCAE, ITU-T e ETSI) também estão listadas lá. Nenhum dos programas GPL
citados é ligado, portado ou copiado: onde são mencionados, foram usados como programas externos.

## Licença

[Apache License 2.0](LICENSE) · [avisos de terceiros](THIRD_PARTY_NOTICES.md) · [aviso legal](DISCLAIMER.pt.md)

Copyright 2026 Jonis Maurin Ceará. Componentes de terceiros mantêm as próprias licenças.

## Apoie o projeto

Se este programa é útil para você, é possível apoiar o desenvolvimento com uma doação no [Ko-fi](https://ko-fi.com/jmceara).
