# PowerPC decompile challenges: build tools

Decompile challenges are built from source we wrote (MIT), compiled to 32-bit big-endian
PowerPC with Homebrew LLVM, and shipped with Ghidra's pseudo-C, a Capstone listing and the
machine image the tests run under Unicorn. Nothing in a challenge comes from any third-party
binary. Anyone can rebuild the image from the source in the challenge's `secret/source/`.

    tools/ppc/build.sh challenges/decompile-001        # compile, link, image + listing + symbols
    tools/ppc/ghidra_decompile.sh challenges/decompile-001   # pseudo-C via Ghidra (headless)

Requirements: Homebrew `llvm` and `lld`, Python 3 with `unicorn` and `capstone` (tools/ppc/venv),
Ghidra (`brew install ghidra`) with `pyghidra` for the pseudo-C.
