// Ghidra drafts. A reviewer checked them against the machine code: acc_add, avg4 and crc8
// each have exactly one wrong line, and Ghidra failed on minmax and pack (no draft).

// ==== acc_add @ 10000000 size 64

void acc_add(int *a,int v)

{
  ushort uVar1;
  uint uVar2;
  
  uVar2 = a[1];
  uVar1 = *(ushort *)(a + 2);
  a[1] = uVar2 + v;
  *a = *a + (v >> 0x1f);
  *(short *)(a + 2) = (short)(uVar1 + 1);
  if ((uVar1 + 1 & 0x10000) == 0) {
    return;
  }
  *(byte *)((int)a + 0xe) = *(byte *)((int)a + 0xe) | 1;
  return;
}

// ==== avg4 @ 10000040 size 40

int avg4(short *p)

{
  uint uVar1;
  
  uVar1 = (uint)(ushort)p[1] + (uint)(ushort)*p + (uint)(ushort)p[2] + (uint)(ushort)p[3];
  return ((int)uVar1 >> 2) + (uint)((int)uVar1 < 0 && (uVar1 & 3) != 0);
}

// ==== crc8 @ 10000068 size 88

uint crc8(uchar *p,uint n)

{
  uint uVar1;
  uint uVar2;
  uint uVar3;
  int iVar4;
  
  if (n != 0) {
    uVar1 = 0xff;
    uVar2 = 0;
    do {
      iVar4 = 8;
      uVar1 = uVar1 ^ p[uVar2];
      do {
        uVar3 = uVar1 & 0x80;
        uVar1 = uVar1 << 1;
        if (uVar3 != 0) {
          uVar1 = uVar1 ^ 0x31;
        }
        iVar4 = iVar4 + -1;
      } while (iVar4 != 0);
      uVar2 = uVar2 + 1;
    } while (uVar2 != n);
    return uVar1;
  }
  return 0xff;
}

// ==== minmax @ 100000c0 size 72

void minmax(int *a,short v)

{
                    /* WARNING: Decompilation failed: no draft for this function.
                       Work from reference/asm/minmax.asm. */
}

// ==== pack @ 10000108 size 32

uint pack(uchar hi,uchar lo,uint flags)

{
                    /* WARNING: Decompilation failed: no draft for this function.
                       Work from reference/asm/pack.asm. */
}
