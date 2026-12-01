// ==== track_check @ 10000000 size 36

uint track_check(uint check,uchar *p,int n)

{
  byte *pbVar1;
  
  if (n < 1) {
    return check;
  }
  pbVar1 = p + -1;
  do {
    pbVar1 = pbVar1 + 1;
    check = (check << 5 | check >> 0x1b) ^ (uint)*pbVar1;
    n = n + -1;
  } while (n != 0);
  return check;
}

// ==== track_put @ 10000024 size 184

int track_put(int *t,uchar *out,int value)

{
  bool bVar1;
  ushort uVar2;
  int iVar3;
  uint uVar4;
  byte *pbVar5;
  
  uVar4 = (value - *t) * 2 ^ value - *t >> 0x1f;
  iVar3 = 0;
  if (0x7f < uVar4) {
    pbVar5 = out + -1;
    do {
      iVar3 = iVar3 + 1;
      bVar1 = 0x3fff < uVar4;
      pbVar5 = pbVar5 + 1;
      *pbVar5 = (byte)uVar4 | 0x80;
      uVar4 = uVar4 >> 7;
    } while (bVar1);
  }
  out[iVar3] = (uchar)uVar4;
  uVar4 = track_check(t[1],out,iVar3 + 1);
  uVar2 = *(ushort *)(t + 2);
  t[1] = uVar4;
  *t = value;
  *(short *)(t + 2) = (short)(uVar2 + 1);
  if ((uVar2 + 1 & 0x10000) != 0) {
    *(byte *)((int)t + 10) = *(byte *)((int)t + 10) | 2;
  }
  return iVar3 + 1;
}

// ==== track_get @ 100000dc size 244

int track_get(int *t,uchar *in,int *value)

{
  bool bVar1;
  ushort uVar2;
  uint uVar3;
  uint uVar4;
  int iVar5;
  byte bVar6;
  byte *pbVar7;
  uint uVar8;
  uint n;
  
  uVar8 = 0;
  uVar3 = 0;
  pbVar7 = in + -1;
  uVar4 = 0;
  do {
    pbVar7 = pbVar7 + 1;
    bVar6 = *pbVar7;
    n = uVar4 + 1;
    uVar8 = (bVar6 & 0x7f) << (uVar3 & 0x3f) | uVar8;
    if (-1 < (char)bVar6) break;
    bVar1 = uVar4 < 4;
    uVar3 = uVar3 + 7;
    uVar4 = n;
  } while (bVar1);
  uVar4 = track_check(t[1],in,n);
  t[1] = uVar4;
  if ((char)bVar6 < '\0') {
    n = 0;
    bVar6 = 1;
  }
  else {
    uVar2 = *(ushort *)(t + 2);
    iVar5 = *t + (uVar8 >> 1 ^ -(uVar8 & 1));
    *t = iVar5;
    *value = iVar5;
    bVar6 = 2;
    *(short *)(t + 2) = (short)(uVar2 + 1);
    if ((uVar2 + 1 & 0x10000) == 0) {
      return n;
    }
  }
  *(byte *)((int)t + 10) = *(byte *)((int)t + 10) | bVar6;
  return n;
}

