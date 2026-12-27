; ==== avg4 @ 0x10000040 size 40
0x10000040: lha      r4, 0(r3)
0x10000044: lha      r5, 2(r3)
0x10000048: lha      r6, 4(r3)
0x1000004c: lha      r3, 6(r3)
0x10000050: add      r4, r5, r4
0x10000054: add      r4, r4, r6
0x10000058: add      r3, r4, r3
0x1000005c: srawi    r3, r3, 2
0x10000060: addze    r3, r3
0x10000064: blr
