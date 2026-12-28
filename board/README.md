# The board

An FPGA design for the [Numato Mimas A7 Mini](https://numato.com/product/mimas-a7-mini-fpga-development-board/) (XC7A35T) that holds one ML-KEM-768 key and opens capsules made for it.

A PicoRV32 runs at 100 MHz with 96 KB of block RAM and a serial port at 1 Mbaud. The program is [mlkem-native](https://github.com/pq-code-package/mlkem-native) in portable C plus a small message loop. The key comes from a 64-byte seed that sits in a block RAM of its own, so a finished design can be given a new seed without building it again.

Measured on the real board on 2026-12-28:

- 1,214 lookup tables (5.8%), 819 registers, 33.5 of 50 block RAMs, 4 DSPs. Timing is met with 1.4 ns to spare
- opening a capsule takes 0.13 s, and 100 of 100 worked. 100 of 100 changed ones gave something else
- all 35 official ML-KEM-768 test vectors pass, 25 for making keys and 10 for opening
- 10,000 broken messages didn't stop it

## Building

```bash
make -C fw                    # the program, needs gcc-riscv64-unknown-elf
make -C fw VECTORS=1 BUILD=build-vectors
vivado -mode batch -source scripts/build.tcl -tclargs fw/build/firmware.mem out/day
```

A new design holds the test seed 00, 01, ... 3f. It's public, and the hub refuses a board that has it.

## Trying it without a board

```bash
make -C sim VECTORS=1 BUILD=build-vectors
(cd sim/build-vectors && ./sim /tmp/nexus-board) &
scripts/vectors.sh /tmp/vectors
cd ../hub && NEXUS_BOARD_TEST=/tmp/nexus-board NEXUS_VECTORS=/tmp/vectors NEXUS_BOARD_SLOW=30 go test -v -short -run TestReal ./internal/board
```

The same tests run on the real board with its serial port in `NEXUS_BOARD_TEST` and no `NEXUS_BOARD_SLOW`. The vectors need the `VECTORS=1` program, and the hub refuses a board that runs it.

## Giving it a key

```bash
scripts/seal.sh out/day/top.dcp /dev/serial/by-id/usb-Numato_...-if00-port0 --try
```

`--try` puts a fresh key in the chip's memory only, so it's gone when the board loses power. Without it the key goes into the flash and stays, and whatever was in the flash is saved to a file next to `top.dcp` first.

The serial port is the first of the two the board shows. The second one is for programming.

## Messages

`N` `X`, kind, sequence number, length (2 bytes, low byte first), body, CRC-32 of everything after `NX`. An answer has the top bit of its kind set and starts with a status byte, 0 when it worked.

| Kind | Question | Answer |
|---|---|---|
| 1 | who are you | version, what the program is, SHA3-256 of the public key |
| 2 | your public key | 1184 bytes |
| 3 | open this capsule, 1088 bytes | 32 bytes |

There is no question that gives the seed or the private key. A program that is stuck is restarted by a watchdog after 1.3 seconds, and a program or seed that got damaged says nothing at all.

## Loading over JTAG

Don't compress the bitstream. While a file is loaded over JTAG this board also starts reading its flash, and a compressed file leaves out blocks that are empty, so pieces of the flash's design stay in our memory. That broke 11 of 18 loads. With an uncompressed file 67 of 67 were fine.

## Not ours

`vendor/picorv32.v` is by Claire Xenia Wolf (ISC), `vendor/mlkem-native` is by its authors (Apache-2.0, ISC or MIT). Both keep their licence files.
