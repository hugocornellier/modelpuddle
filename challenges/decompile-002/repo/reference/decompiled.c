// ==== ledger_init @ 10000000 size 44

void ledger_init(int *l)

{
  int *piVar1;
  int iVar2;
  
  *l = 0;
  l[1] = 1;
  l[2] = 0;
  piVar1 = l + 3;
  *piVar1 = 0;
  iVar2 = 8;
  do {
    piVar1 = piVar1 + 1;
    *piVar1 = 0;
    iVar2 = iVar2 + -1;
  } while (iVar2 != 0);
  return;
}

// ==== ledger_post @ 1000002c size 96

int ledger_post(int *l,int amount)

{
  int iVar1;
  uint uVar2;
  uint uVar3;
  
  uVar2 = l[1];
  iVar1 = -1;
  if ((uVar2 & 2) == 0) {
    uVar3 = l[3];
    iVar1 = *l;
    l[(uVar3 & 7) + 4] = amount;
    iVar1 = iVar1 + amount;
    l[3] = uVar3 + 1 & 7;
    *l = iVar1;
    l[2] = l[2] + 1;
    if (iVar1 < 0) {
      uVar2 = uVar2 | 4;
    }
    else {
      uVar2 = uVar2 & 0xfffffff9;
    }
    l[1] = uVar2;
  }
  return iVar1;
}

// ==== ledger_sum_recent @ 1000008c size 92

int ledger_sum_recent(int *l,int n)

{
  int iVar1;
  uint uVar2;
  uint uVar3;
  int iVar4;
  
  if (l[2] <= n) {
    n = l[2];
  }
  iVar4 = n;
  if (7 < n) {
    iVar4 = 8;
  }
  if (0 < n) {
    uVar2 = l[3];
    iVar1 = 0;
    do {
      uVar3 = uVar2 - 1;
      uVar2 = uVar3 & 7;
      iVar1 = *(int *)((int)l + (uVar3 * 4 & 0x1c) + 0x10) + iVar1;
      iVar4 = iVar4 + -1;
    } while (iVar4 != 0);
    return iVar1;
  }
  return 0;
}

// ==== ledger_tier @ 100000e8 size 84

int ledger_tier(int balance)

{
  int iVar1;
  
  if (-1 < balance) {
    iVar1 = 0;
    if ((((99 < balance) && (iVar1 = 1, 999 < balance)) && (iVar1 = 2, 9999 < balance)) &&
       (iVar1 = 3, 99999 < balance)) {
      iVar1 = 4;
    }
    return iVar1;
  }
  return -1;
}

// ==== ledger_toggle_lock @ 1000013c size 28

uint ledger_toggle_lock(int *l)

{
  uint uVar1;
  
  uVar1 = l[1];
  l[1] = uVar1 ^ 2;
  return ~uVar1 >> 1 & 1;
}

// ==== ledger_checksum @ 10000158 size 80

uint ledger_checksum(int *l)

{
  uint uVar1;
  uint *puVar2;
  int iVar3;
  
  puVar2 = (uint *)(l + 3);
  iVar3 = 8;
  uVar1 = (((*l ^ 0x811c9dc5U) * 0x1000193 ^ l[1]) * 0x1000193 ^ l[2]) * 0x1000193;
  do {
    puVar2 = puVar2 + 1;
    uVar1 = (*puVar2 ^ uVar1) * 0x1000193;
    iVar3 = iVar3 + -1;
  } while (iVar3 != 0);
  return uVar1;
}

