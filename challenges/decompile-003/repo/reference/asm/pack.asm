; ==== pack @ 0x1000010c size 48
0x1000010c: subf     r7, r3, r4
0x10000110: rlwinm   r4, r4, 0x10, 8, 0xf
0x10000114: rlwimi   r4, r3, 0x18, 0, 7
0x10000118: subfc    r3, r4, r5
0x1000011c: li       r6, 0
0x10000120: rlwinm   r3, r5, 4, 0x1c, 0x1e
0x10000124: extsb    r5, r7
0x10000128: subfze   r6, r6
0x1000012c: rlwimi   r3, r5, 4, 0x10, 0x1b
0x10000130: subf     r3, r6, r3
0x10000134: or       r3, r3, r4
0x10000138: blr
