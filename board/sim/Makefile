# make                 the design in Verilator, with the program from ../fw
# make VECTORS=1       with the program that also runs the official test vectors
# The serial link is much faster here than on the board, so a run takes seconds.
BIT ?= 8
BUILD ?= build
FW = ../fw/$(BUILD)
all: $(BUILD)/sim
$(BUILD)/sim: ../rtl/top.v ../rtl/uart.v ../vendor/picorv32.v sim.cpp
	$(MAKE) -C ../fw BUILD=$(BUILD)
	mkdir -p $(BUILD)
	verilator --cc --exe --build -j 0 -O3 --x-assign fast --x-initial fast -DSIM -GBIT=$(BIT) -CFLAGS "-O3 -DSERIAL_BIT=$(BIT)" -LDFLAGS "-s" \
		-Wno-fatal -Wno-WIDTH -Wno-CASEINCOMPLETE -Wno-UNUSED --top-module top --Mdir $(BUILD)/obj -o ../sim ../rtl/top.v ../rtl/uart.v ../vendor/picorv32.v $(CURDIR)/sim.cpp
	cp $(FW)/firmware.mem $(BUILD)/firmware.mem
	python3 -c "print('\n'.join(bytes(range(i,i+4))[::-1].hex() for i in range(0,64,4))+'\n%08x' % __import__('zlib').crc32(bytes(range(64))))" > $(BUILD)/seed.mem
clean:
	rm -rf $(BUILD)
.PHONY: all clean
