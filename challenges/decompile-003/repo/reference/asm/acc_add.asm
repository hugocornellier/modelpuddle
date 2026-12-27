; ==== acc_add @ 0x10000000 size 64
0x10000000: lwz      r5, 4(r3)
0x10000004: srawi    r8, r4, 0x1f
0x10000008: lhz      r6, 8(r3)
0x1000000c: lwz      r7, 0(r3)
0x10000010: addc     r4, r5, r4
0x10000014: addi     r5, r6, 1
0x10000018: stw      r4, 4(r3)
0x1000001c: adde     r6, r7, r8
0x10000020: andis.   r4, r5, 1
0x10000024: stw      r6, 0(r3)
0x10000028: sth      r5, 8(r3)
0x1000002c: beqlr    
0x10000030: lbz      r4, 0xe(r3)
0x10000034: ori      r4, r4, 1
0x10000038: stb      r4, 0xe(r3)
0x1000003c: blr
