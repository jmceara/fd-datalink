# Satellite packet channels (L band): physical layer, coding and units

*[Português](../pt/satcom.md)*

`satcom/` holds the building blocks of the Aero packet channels carried by geostationary satellites. It is a
library for now: nothing in the web interface or the receiver chain uses it yet.

| Package | What it does |
|---|---|
| `satcom/phy` | BPSK (Costas loop and Gardner clock), offset QPSK (carrier loop; the symbol phase is found with `SearchOffset`) and MSK (frequency discriminator with the carrier offset removed). Soft bits out: 0 sure zero, 255 sure one, 128 no information. |
| `satcom/fec` | The 15-stage scrambler, the 64-row interleaver, the constraint-length-7 rate-1/2 convolutional code with a soft Viterbi decoder, and the CRC-16 of a unit. |
| `satcom/frame` | The unique word search (both polarities, with a tolerance), the 12-byte signalling unit with its CRC, and the message-type table of the P channel. |

## What is verified

Everything is tested on synthetic signals: a frequency offset, a phase offset, noise, a symbol-clock offset, scattered
channel errors, erasures, and a whole burst through every block (units, convolutional code, scrambler, interleaver,
errors, and back). **No live signal has been decoded**: the conventions (polynomials, seed, permutation, bit order) come
from a reading of an open-source decoder under the MIT licence and are not yet checked against a recording.

## Not done yet

The 600 to 10 500 bit/s rate table and the burst/continuous framing per channel type; the message layer (ACARS over
satellite, ADS-C, CPDLC, aircraft and satellite identification); C band; voice (it needs a codec licence and patent note
and the owner's approval first).
