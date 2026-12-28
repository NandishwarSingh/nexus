/* Program, data and stack share the 96 KB of memory. The stack grows down from the end. */
MEMORY { RAM (rwx) : ORIGIN = 0, LENGTH = 96K }
ENTRY(_start)
SECTIONS {
    .text : { *(.init) *(.text*) *(.rodata*) *(.srodata*) . = ALIGN(4); } > RAM
    .data : { *(.data*) *(.sdata*) . = ALIGN(4); _check = .; LONG(0) } > RAM   /* the CRC of all before it, put in by the Makefile */
    .bss (NOLOAD) : { . = ALIGN(4); _bss = .; *(.bss*) *(.sbss*) *(COMMON) . = ALIGN(4); _end = .; } > RAM
    _stack = ORIGIN(RAM) + LENGTH(RAM);
    ASSERT(_stack - _end >= 32K, "less than 32 KB is left for the stack")
    /DISCARD/ : { *(.eh_frame*) *(.comment*) *(.riscv.attributes*) }
}
