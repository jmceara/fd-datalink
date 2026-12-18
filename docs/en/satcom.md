# Satellite packet channels (L band): physical layer, coding and units

*[Português](../pt/satcom.md)*

`satcom/` holds the building blocks of the Aero packet channels carried by geostationary satellites. It is a
library for now: nothing in the web interface or the receiver chain uses it yet.

| Package | What it does |
|---|---|
| `satcom/phy` | BPSK (Costas loop and Gardner clock), offset QPSK (carrier loop; the symbol phase is found with `SearchOffset`) and MSK (frequency discriminator with the carrier offset removed). Soft bits out: 0 sure zero, 255 sure one, 128 no information. |
| `satcom/fec` | The 15-stage scrambler, the 64-row interleaver, the constraint-length-7 rate-1/2 convolutional code with a soft Viterbi decoder, and the CRC-16 of a unit. |
| `satcom/plan` | Says whether a channel can be received with a given SDR and what is missing (antenna, converter). |
| `satcom/frame` | The rate table, the frame header, channel control units, the unique word search (both polarities, with a tolerance), the 12-byte signalling unit with its CRC, and the message-type table of the P channel. |

## What is verified

Everything is tested on synthetic signals: a frequency offset, a phase offset, noise, a symbol-clock offset, scattered
channel errors, erasures, and a whole burst through every block (units, convolutional code, scrambler, interleaver,
errors, and back). **No live signal has been decoded**: the conventions (polynomials, seed, permutation, bit order) come
from a reading of an open-source decoder under the MIT licence and are not yet checked against a recording.

## Parity with the reference decoder

| Item | State |
|---|---|
| BPSK 600 and 1200 bit/s | done (synthetic) |
| OQPSK 10.5 kbit/s | done (synthetic) |
| MSK | done (synthetic) |
| 2.4, 4.8, 6, 5.25, 8.4 and 21 kbit/s | named in the rate table, not decoded (8.4 uses a punctured code) |
| Scrambler, interleaver, Viterbi, CRC-16, unique word, signalling unit | done |
| Channel control units (frequency, bit rate, spot beam) | done |
| ACARS over satellite, ADS-C, CPDLC from user data units | not done: the user-data reassembly is missing; `apps/arinc622` is the intended consumer |
| R, T and C channel logic (burst mode, assignment tracking) | not done |
| C band | planning only (`satcom/plan`): needs a down-converter and a dish |
| Voice | out: see the licence note in the project knowledge base; needs the owner's decision |
| Check against a recording | not done: no antenna or recording available |
