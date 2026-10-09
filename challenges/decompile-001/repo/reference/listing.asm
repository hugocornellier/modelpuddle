; ==== meter_reset @ 0x10000000 size 20
0x10000000: li       r4, 0
0x10000004: stw      r4, 0(r3)
0x10000008: li       r4, 1
0x1000000c: stw      r4, 8(r3)
0x10000010: blr      

; ==== meter_add @ 0x10000014 size 52
0x10000014: lwz      r5, 8(r3)
0x10000018: andi.    r6, r5, 1
0x1000001c: beq      0x10000040
0x10000020: lwz      r6, 0(r3)
0x10000024: lwz      r7, 4(r3)
0x10000028: add      r4, r6, r4
0x1000002c: stw      r4, 0(r3)
0x10000030: cmpw     r4, r7
0x10000034: blt      0x10000040
0x10000038: ori      r4, r5, 2
0x1000003c: stw      r4, 8(r3)
0x10000040: lwz      r3, 0(r3)
0x10000044: blr      

; ==== meter_remaining @ 0x10000048 size 24
0x10000048: lwz      r4, 4(r3)
0x1000004c: lwz      r3, 0(r3)
0x10000050: subf     r3, r3, r4
0x10000054: srawi    r4, r3, 0x1f
0x10000058: andc     r3, r3, r4
0x1000005c: blr      

; ==== meter_is_full @ 0x10000060 size 12
0x10000060: lwz      r3, 8(r3)
0x10000064: rlwinm   r3, r3, 0x1f, 0x1f, 0x1f
0x10000068: blr      

; ==== meter_level @ 0x1000006c size 44
0x1000006c: lwz      r4, 0(r3)
0x10000070: cmpwi    r4, 0
0x10000074: ble      0x10000090
0x10000078: lwz      r3, 4(r3)
0x1000007c: cmpw     r4, r3
0x10000080: li       r3, 1
0x10000084: bltlr    
0x10000088: li       r3, 2
0x1000008c: blr      
0x10000090: li       r3, 0
0x10000094: blr      

