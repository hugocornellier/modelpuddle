; ==== mv_mean @ 0x1000001c size 44
0x1000001c: lha      r5, 0(r3)
0x10000020: lha      r6, 2(r3)
0x10000024: lha      r7, 4(r3)
0x10000028: add      r4, r5, r4
0x1000002c: lha      r3, 6(r3)
0x10000030: add      r4, r4, r6
0x10000034: add      r4, r4, r7
0x10000038: add      r3, r4, r3
0x1000003c: srawi    r3, r3, 2
0x10000040: addze    r3, r3
0x10000044: blr
