; ==== e_add @ 0x10000048 size 100
0x10000048: lwz      r6, 4(r3)
0x1000004c: srawi    r7, r4, 0x1f
0x10000050: lwz      r9, 0xc(r3)
0x10000054: li       r5, 1
0x10000058: lwz      r8, 0(r3)
0x1000005c: addc     r4, r6, r4
0x10000060: cmplw    r4, r9
0x10000064: li       r6, 1
0x10000068: bge      0x10000070
0x1000006c: li       r6, 0
0x10000070: lwz      r9, 8(r3)
0x10000074: adde     r7, r8, r7
0x10000078: cmpw     r7, r9
0x1000007c: bge      0x10000088
0x10000080: cmplw    r7, r9
0x10000084: li       r5, 0
0x10000088: beq      0x10000090
0x1000008c: mr       r6, r5
0x10000090: lbz      r5, 0x1b(r3)
0x10000094: stw      r4, 4(r3)
0x10000098: andi.    r4, r5, 0xfb
0x1000009c: rlwimi   r4, r6, 2, 0x1d, 0x1d
0x100000a0: stw      r7, 0(r3)
0x100000a4: stb      r4, 0x1b(r3)
0x100000a8: blr
