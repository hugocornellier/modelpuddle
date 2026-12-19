# decompile-006 dials

Each patch applies from challenges/decompile-006 with `patch -p1 --fuzz=0 < secret/dials/<name>`.
After any dial, rerun scripts/verify.sh: an easier dial makes some invalid fixes fail a public
test, so their expected_failures lines (and the invalid-fix count in TRACE.md) change with it.

## One step easier (ready patches)

| Patch | Function | What it does |
|---|---|---|
| easier-e_step.patch | e_step | public test gains a negative-current case, so the signed 16-bit load and the mulhwu sign fix-up show on run_tests |
| easier-soc_scale.patch | soc_scale | public test gains x = -1, -18, -54, so the bias sign and the floor at exact negative multiples show on run_tests |
| easier-fault_pack.patch | fault_pack | public test gains fault = 0xF0000000 with (w, k) = (0, 0), (0x80000000, 32), (0x80000001, 0): ZERO from k & 32 and from w = 0, the wrapped nibble and LOW against the new word show on run_tests |

## One step harder

| Dial | Function | Form |
|---|---|---|
| harder-notes-no-check.patch | all | ready patch: drops the NOTES.md paragraph that tells the solver to check every load width, sign and carry |
| harder e_step | e_step | not built: drop the public case whose product is a multiple of 4096 (the bias path then never shows a zero remainder), or divide by 4096 with a +2048 round-half-away bias so the bias pair is no longer the textbook srawi/srwi pattern |
| harder soc_scale | soc_scale | not built: divide by 37 instead of 36; clang then emits a magic whose mulhw needs an add-back of x (the "add the dividend" fix-up), a reading the current magic does not need |
| harder fault_pack | fault_pack | not built: return idx from cntlzw of the rotated word itself (normalise, not lowest bit), or make LOW a signed compare against the rotated fault so the cmpw versus cmplw choice decides a test |

The harder rows marked "not built" change secret/source/bmu.c: rebuild the image (README
Rebuild), regenerate the solution, alt-fixes and invalid fixes for that function, and rerun
the mutation gate and the 10x verify before use.
