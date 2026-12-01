; ==== track_check @ 0x10000000 size 36
0x10000000: cmpwi    r5, 0
0x10000004: blelr    
0x10000008: addi     r4, r4, -1
0x1000000c: mtctr    r5
0x10000010: lbzu     r5, 1(r4)
0x10000014: rotlwi   r3, r3, 5
0x10000018: xor      r3, r3, r5
0x1000001c: bdnz     0x10000010
0x10000020: blr      

; ==== track_put @ 0x10000024 size 184
0x10000024: mflr     r0
0x10000028: stwu     r1, -0x20(r1)
0x1000002c: stw      r0, 0x24(r1)
0x10000030: stw      r30, 0x18(r1)
0x10000034: mr       r30, r3
0x10000038: lwz      r3, 0(r3)
0x1000003c: stw      r29, 0x14(r1)
0x10000040: mr       r29, r5
0x10000044: subf     r3, r3, r5
0x10000048: slwi     r5, r3, 1
0x1000004c: srawi    r3, r3, 0x1f
0x10000050: xor      r5, r5, r3
0x10000054: cmplwi   r5, 0x80
0x10000058: li       r3, 0
0x1000005c: stw      r28, 0x10(r1)
0x10000060: blt      0x10000080
0x10000064: addi     r6, r4, -1
0x10000068: ori      r7, r5, 0x80
0x1000006c: addi     r3, r3, 1
0x10000070: cmplwi   r5, 0x3fff
0x10000074: stbu     r7, 1(r6)
0x10000078: srwi     r5, r5, 7
0x1000007c: bgt      0x10000068
0x10000080: stbx     r5, r4, r3
0x10000084: addi     r28, r3, 1
0x10000088: lwz      r3, 4(r30)
0x1000008c: mr       r5, r28
0x10000090: bl       0x10000000  ; track_check
0x10000094: lhz      r4, 8(r30)
0x10000098: stw      r3, 4(r30)
0x1000009c: addi     r3, r4, 1
0x100000a0: andis.   r4, r3, 1
0x100000a4: stw      r29, 0(r30)
0x100000a8: sth      r3, 8(r30)
0x100000ac: beq      0x100000bc
0x100000b0: lbz      r3, 0xa(r30)
0x100000b4: ori      r3, r3, 2
0x100000b8: stb      r3, 0xa(r30)
0x100000bc: mr       r3, r28
0x100000c0: lwz      r30, 0x18(r1)
0x100000c4: lwz      r29, 0x14(r1)
0x100000c8: lwz      r28, 0x10(r1)
0x100000cc: lwz      r0, 0x24(r1)
0x100000d0: addi     r1, r1, 0x20
0x100000d4: mtlr     r0
0x100000d8: blr      

; ==== track_get @ 0x100000dc size 244
0x100000dc: mflr     r0
0x100000e0: stwu     r1, -0x20(r1)
0x100000e4: stw      r0, 0x24(r1)
0x100000e8: li       r6, 0
0x100000ec: stw      r27, 0xc(r1)
0x100000f0: li       r27, 0
0x100000f4: stw      r28, 0x10(r1)
0x100000f8: mr       r28, r5
0x100000fc: stw      r30, 0x18(r1)
0x10000100: mr       r30, r3
0x10000104: li       r3, 0
0x10000108: addi     r5, r4, -1
0x1000010c: stw      r26, 8(r1)
0x10000110: stw      r29, 0x14(r1)
0x10000114: lbzu     r7, 1(r5)
0x10000118: addi     r29, r6, 1
0x1000011c: extsb.   r26, r7
0x10000120: clrlwi   r7, r7, 0x19
0x10000124: slw      r7, r7, r3
0x10000128: or       r27, r7, r27
0x1000012c: bge      0x10000140
0x10000130: cmplwi   r6, 4
0x10000134: addi     r3, r3, 7
0x10000138: mr       r6, r29
0x1000013c: blt      0x10000114
0x10000140: lwz      r3, 4(r30)
0x10000144: mr       r5, r29
0x10000148: bl       0x10000000  ; track_check
0x1000014c: cmpwi    r26, 0
0x10000150: stw      r3, 4(r30)
0x10000154: blt      0x10000194
0x10000158: lwz      r3, 0(r30)
0x1000015c: clrlwi   r5, r27, 0x1f
0x10000160: lhz      r6, 8(r30)
0x10000164: srwi     r4, r27, 1
0x10000168: neg      r5, r5
0x1000016c: xor      r4, r4, r5
0x10000170: add      r3, r3, r4
0x10000174: addi     r4, r6, 1
0x10000178: stw      r3, 0(r30)
0x1000017c: stw      r3, 0(r28)
0x10000180: andis.   r3, r4, 1
0x10000184: li       r3, 2
0x10000188: sth      r4, 8(r30)
0x1000018c: bne      0x1000019c
0x10000190: b        0x100001a8
0x10000194: li       r29, 0
0x10000198: li       r3, 1
0x1000019c: lbz      r4, 0xa(r30)
0x100001a0: or       r3, r4, r3
0x100001a4: stb      r3, 0xa(r30)
0x100001a8: mr       r3, r29
0x100001ac: lwz      r30, 0x18(r1)
0x100001b0: lwz      r29, 0x14(r1)
0x100001b4: lwz      r28, 0x10(r1)
0x100001b8: lwz      r27, 0xc(r1)
0x100001bc: lwz      r26, 8(r1)
0x100001c0: lwz      r0, 0x24(r1)
0x100001c4: addi     r1, r1, 0x20
0x100001c8: mtlr     r0
0x100001cc: blr      

