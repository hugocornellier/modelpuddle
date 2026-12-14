; ==== crc8 @ 0x10000068 size 92
0x10000068: cmplwi   r4, 0
0x1000006c: beq      0x100000bc
0x10000070: mr       r5, r3
0x10000074: li       r3, 0xff
0x10000078: li       r6, 0
0x1000007c: li       r7, 8
0x10000080: b        0x10000090
0x10000084: addi     r6, r6, 1
0x10000088: cmplw    r6, r4
0x1000008c: beqlr    
0x10000090: lbzx     r8, r5, r6
0x10000094: mtctr    r7
0x10000098: extsb    r8, r8
0x1000009c: xor      r3, r3, r8
0x100000a0: b        0x100000a8
0x100000a4: bdz      0x10000084
0x100000a8: andi.    r8, r3, 1
0x100000ac: srwi     r3, r3, 1
0x100000b0: beq      0x100000a4
0x100000b4: xori     r3, r3, 0x8c
0x100000b8: b        0x100000a4
0x100000bc: li       r3, 0xff
0x100000c0: blr
