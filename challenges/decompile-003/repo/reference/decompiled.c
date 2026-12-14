// Ghidra drafts. A reviewer checked them against the machine code: avg4 and crc8 each have
// exactly one wrong line, and Ghidra failed on acc_add, minmax and pack (no draft).
// Types: char, short and int are signed; uchar, ushort and uint are unsigned.

// ==== acc_add @ 10000000 size 64

void acc_add(int *a,int v)

{
                    /* WARNING: Decompilation failed: no draft for this function.
                       Work from reference/asm/acc_add.asm. */
}

// ==== avg4 @ 10000040 size 40

int avg4(short *p)

{
  uint uVar1;
  
  uVar1 = (uint)(ushort)p[1] + (uint)(ushort)*p + (uint)(ushort)p[2] + (uint)(ushort)p[3];
  return ((int)uVar1 >> 2) + (uint)((int)uVar1 < 0 && (uVar1 & 3) != 0);
}

// ==== crc8 @ 10000068 size 92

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
        uVar3 = uVar1 & 1;
        uVar1 = uVar1 >> 1;
        if (uVar3 != 0) {
          uVar1 = uVar1 ^ 0x8c;
        }
        iVar4 = iVar4 + -1;
      } while (iVar4 != 0);
      uVar2 = uVar2 + 1;
    } while (uVar2 != n);
    return uVar1;
  }
  return 0xff;
}

// ==== minmax @ 100000c4 size 72

void minmax(int *a,short v)

{
                    /* WARNING: Decompilation failed: no draft for this function.
                       Work from reference/asm/minmax.asm. */
}

// ==== pack @ 1000010c size 48

uint pack(uchar hi,uchar lo,uint flags)

{
                    /* WARNING: Decompilation failed: no draft for this function.
                       Work from reference/asm/pack.asm. */
}
