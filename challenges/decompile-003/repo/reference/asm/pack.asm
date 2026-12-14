; ==== pack @ 0x10000108 size 32
0x10000108: subf     r6, r3, r4
0x1000010c: extsb    r6, r6
0x10000110: rotlwi   r5, r5, 4
0x10000114: rlwimi   r5, r6, 4, 0x10, 0x1b
0x10000118: rlwimi   r5, r4, 0x10, 8, 0xf
0x1000011c: rlwimi   r5, r3, 0x18, 0, 7
0x10000120: mr       r3, r5
0x10000124: blr
