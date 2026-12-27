/* Flat image: code first, then read-only data, at a fixed base the emulator maps. */
SECTIONS {
  . = 0x10000000;
  .text : { *(.text .text.*) }
  . = ALIGN(16);
  .rodata : { *(.rodata .rodata.*) }
  . = ALIGN(16);
  .data : { *(.data .data.*) }
  .bss : { *(.bss .bss.*) }
  /DISCARD/ : { *(.comment .note.* .eh_frame .llvm_addrsig) }
}
