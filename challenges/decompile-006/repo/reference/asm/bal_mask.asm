; ==== bal_mask @ 0x100000ac size 88
0x100000ac: cmplwi   r4, 0
0x100000b0: beq      0x100000fc
0x100000b4: addi     r6, r3, -2
0x100000b8: mtctr    r4
0x100000bc: li       r3, 0
0x100000c0: li       r4, 1
0x100000c4: li       r7, 0
0x100000c8: b        0x100000dc
0x100000cc: li       r8, 0
0x100000d0: or       r3, r8, r3
0x100000d4: addi     r7, r7, 1
0x100000d8: bdz      0x100000f8
0x100000dc: lhzu     r8, 2(r6)
0x100000e0: cmplwi   r8, 0
0x100000e4: beqlr    
0x100000e8: cmplw    r8, r5
0x100000ec: ble      0x100000cc
0x100000f0: slw      r8, r4, r7
0x100000f4: b        0x100000d0
0x100000f8: blr      
0x100000fc: li       r3, 0
0x10000100: blr
