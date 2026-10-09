// ==== meter_reset @ 10000000 size 20

void meter_reset(int *m)

{
  *m = 0;
  m[2] = 1;
  return;
}

// ==== meter_add @ 10000014 size 52

int meter_add(int *m,int amount)

{
  int iVar1;
  
  if (((m[2] & 1U) != 0) && (iVar1 = *m, *m = iVar1 + amount, m[1] <= iVar1 + amount)) {
    m[2] = m[2] | 2;
  }
  return *m;
}

// ==== meter_remaining @ 10000048 size 24

int meter_remaining(int *m)

{
  return m[1] - *m & ~(m[1] - *m >> 0x1f);
}

// ==== meter_is_full @ 10000060 size 12

uint meter_is_full(int *m)

{
  return (uint)m[2] >> 1 & 1;
}

// ==== meter_level @ 1000006c size 44

int meter_level(int *m)

{
  if (*m < 1) {
    return 0;
  }
  if (*m < m[1]) {
    return 1;
  }
  return 2;
}

