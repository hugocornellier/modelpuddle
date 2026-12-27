; ==== e_step @ 0x10000104 size 116
0x10000104: lha      r5, 0x14(r3)
0x10000108: lhz      r8, 0x16(r3)
0x1000010c: mulhwu   r6, r5, r4
0x10000110: mullw    r7, r5, r4
0x10000114: srawi    r5, r5, 0x1f
0x10000118: mullw    r4, r5, r4
0x1000011c: add      r4, r6, r4
0x10000120: lwz      r6, 0(r3)
0x10000124: mulhwu   r9, r7, r8
0x10000128: mullw    r4, r4, r8
0x1000012c: mullw    r5, r7, r8
0x10000130: add      r7, r9, r4
0x10000134: srawi    r7, r7, 0x1f
0x10000138: srwi     r7, r7, 0x14
0x1000013c: addc     r5, r5, r7
0x10000140: lwz      r7, 4(r3)
0x10000144: adde     r4, r9, r4
0x10000148: rotlwi   r5, r5, 0x14
0x1000014c: lbz      r8, 0x1b(r3)
0x10000150: rlwimi   r5, r4, 0x14, 0, 0xb
0x10000154: srawi    r4, r4, 0xc
0x10000158: addc     r5, r7, r5
0x1000015c: adde     r4, r6, r4
0x10000160: stw      r4, 0(r3)
0x10000164: xor      r4, r6, r4
0x10000168: rlwimi   r8, r4, 5, 0x1b, 0x1b
0x1000016c: stw      r5, 4(r3)
0x10000170: stb      r8, 0x1b(r3)
0x10000174: blr
