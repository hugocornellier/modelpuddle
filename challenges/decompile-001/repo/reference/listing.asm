; ==== ledger_init @ 0x10000000 size 44
0x10000000: li       r4, 0
0x10000004: li       r5, 1
0x10000008: stw      r4, 0(r3)
0x1000000c: stw      r5, 4(r3)
0x10000010: li       r5, 8
0x10000014: stw      r4, 8(r3)
0x10000018: stwu     r4, 0xc(r3)
0x1000001c: mtctr    r5
0x10000020: stwu     r4, 4(r3)
0x10000024: bdnz     0x10000020
0x10000028: blr      

; ==== ledger_post @ 0x1000002c size 96
0x1000002c: lwz      r6, 4(r3)
0x10000030: andi.    r5, r6, 2
0x10000034: li       r5, -1
0x10000038: bne      0x10000084
0x1000003c: lwz      r7, 0xc(r3)
0x10000040: lwz      r5, 0(r3)
0x10000044: rlwinm   r8, r7, 2, 0x1b, 0x1d
0x10000048: add      r8, r3, r8
0x1000004c: stw      r4, 0x10(r8)
0x10000050: add.     r5, r5, r4
0x10000054: lwz      r8, 8(r3)
0x10000058: addi     r4, r7, 1
0x1000005c: clrlwi   r4, r4, 0x1d
0x10000060: stw      r4, 0xc(r3)
0x10000064: addi     r4, r8, 1
0x10000068: stw      r5, 0(r3)
0x1000006c: stw      r4, 8(r3)
0x10000070: blt      0x1000007c
0x10000074: rlwinm   r4, r6, 0, 0x1f, 0x1c
0x10000078: b        0x10000080
0x1000007c: ori      r4, r6, 4
0x10000080: stw      r4, 4(r3)
0x10000084: mr       r3, r5
0x10000088: blr      

; ==== ledger_sum_recent @ 0x1000008c size 92
0x1000008c: lwz      r5, 8(r3)
0x10000090: cmpw     r4, r5
0x10000094: blt      0x1000009c
0x10000098: mr       r4, r5
0x1000009c: cmpwi    r4, 8
0x100000a0: mr       r6, r4
0x100000a4: blt      0x100000ac
0x100000a8: li       r6, 8
0x100000ac: cmpwi    r4, 1
0x100000b0: blt      0x100000e0
0x100000b4: lwz      r5, 0xc(r3)
0x100000b8: addi     r4, r3, 0x10
0x100000bc: li       r3, 0
0x100000c0: mtctr    r6
0x100000c4: addi     r5, r5, -1
0x100000c8: rlwinm   r6, r5, 2, 0x1b, 0x1d
0x100000cc: lwzx     r6, r4, r6
0x100000d0: clrlwi   r5, r5, 0x1d
0x100000d4: add      r3, r6, r3
0x100000d8: bdnz     0x100000c4
0x100000dc: blr      
0x100000e0: li       r3, 0
0x100000e4: blr      

; ==== ledger_tier @ 0x100000e8 size 84
0x100000e8: cmpwi    r3, 0
0x100000ec: blt      0x10000134
0x100000f0: cmpwi    r3, 0x64
0x100000f4: li       r4, 0
0x100000f8: blt      0x1000012c
0x100000fc: cmpwi    r3, 0x3e8
0x10000100: li       r4, 1
0x10000104: blt      0x1000012c
0x10000108: cmpwi    r3, 0x2710
0x1000010c: li       r4, 2
0x10000110: blt      0x1000012c
0x10000114: lis      r4, 1
0x10000118: ori      r4, r4, 0x86a0
0x1000011c: cmpw     r3, r4
0x10000120: li       r4, 3
0x10000124: blt      0x1000012c
0x10000128: li       r4, 4
0x1000012c: mr       r3, r4
0x10000130: blr      
0x10000134: li       r3, -1
0x10000138: blr      

; ==== ledger_toggle_lock @ 0x1000013c size 28
0x1000013c: lwz      r5, 4(r3)
0x10000140: mr       r4, r3
0x10000144: nor      r3, r5, r5
0x10000148: rlwinm   r3, r3, 0x1f, 0x1f, 0x1f
0x1000014c: xori     r5, r5, 2
0x10000150: stw      r5, 4(r4)
0x10000154: blr      

; ==== ledger_checksum @ 0x10000158 size 80
0x10000158: lwz      r5, 0(r3)
0x1000015c: lis      r4, 0x100
0x10000160: lwz      r6, 4(r3)
0x10000164: ori      r4, r4, 0x193
0x10000168: xori     r5, r5, 0x9dc5
0x1000016c: xoris    r5, r5, 0x811c
0x10000170: lwz      r7, 8(r3)
0x10000174: mullw    r5, r5, r4
0x10000178: xor      r5, r5, r6
0x1000017c: mullw    r5, r5, r4
0x10000180: xor      r6, r5, r7
0x10000184: li       r7, 8
0x10000188: addi     r5, r3, 0xc
0x1000018c: mtctr    r7
0x10000190: mullw    r3, r6, r4
0x10000194: lwzu     r6, 4(r5)
0x10000198: xor      r3, r6, r3
0x1000019c: mullw    r3, r3, r4
0x100001a0: bdnz     0x10000194
0x100001a4: blr      

