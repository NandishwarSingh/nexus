# make            the program for the board
# make VECTORS=1  the same with two more questions, for running the official test vectors
CROSS ?= riscv64-unknown-elf-
BUILD ?= build
KEM = ../vendor/mlkem-native/mlkem
CFLAGS = -march=rv32im -mabi=ilp32 -mno-div -O3 -ffreestanding -fno-builtin -fno-tree-loop-distribute-patterns -fdata-sections -ffunction-sections \
	-Wall -Wextra -Werror -std=c11 -Iinclude -I$(KEM) -DMLK_CONFIG_FILE='"$(CURDIR)/config.h"' -DPATIENCE=$(PATIENCE) $(if $(VECTORS),-DVECTORS)
PATIENCE ?= 2000000

all: $(BUILD)/firmware.mem
$(BUILD)/firmware.elf: start.S main.c config.h link.ld
	mkdir -p $(BUILD)
	$(CROSS)gcc $(CFLAGS) -nostdlib -Wl,--gc-sections -Wl,--no-warn-rwx-segments -T link.ld -o $@ start.S main.c $(KEM)/mlkem_native.c -lgcc
	$(CROSS)size $@
$(BUILD)/firmware.mem: $(BUILD)/firmware.elf
	$(CROSS)objcopy -O binary $< $(BUILD)/firmware.bin
	python3 -c "import zlib; b=open('$(BUILD)/firmware.bin','rb').read()[:-4]; assert len(b)%4==0; b+=zlib.crc32(b).to_bytes(4,'little'); print('\n'.join(b[i:i+4][::-1].hex() for i in range(0,len(b),4)))" > $@
clean:
	rm -rf $(BUILD)
.PHONY: all clean
