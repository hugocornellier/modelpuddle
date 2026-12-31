# Notice

This challenge folder contains C++ source code from SimulationCraft and work made from it. Everything in this
folder is licensed under the GNU General Public License, version 3 (GPL-3.0-only). The full text is in
[LICENSE](LICENSE). The rest of the ModelPuddle repository keeps its own license (MIT).

- Source project: SimulationCraft, https://github.com/simulationcraft/simc
- Commit: `b456fe1573fba7f6bed6eeaf079013d539c21462` (branch `midnight`, 2026-12-31)
- Taken on: 2026-12-31
- Copyright: the SimulationCraft authors. The header comments of the original files are kept.

## Files taken

| Path in SimulationCraft | Path here | SHA-256 |
| --- | --- | --- |
| `engine/util/timespan.hpp` | `repo/cpp/timespan.hpp` | `448e2c36e66c1b0fb8a709dc91dfcd7551bf195ddb937236b29f0705784d3105` |
| `engine/util/timespan.cpp` | `repo/cpp/timespan.cpp` | `2aa8f30382d860f736780cdc18e1b9200e55bc2ab74198d5128f1b074dfae5e7` |
| `COPYING` | `LICENSE` | `8ceb4b9ee5adedde47b31e975c1d90c73ad27b6b165a1dcd80c7c545eb65b903` |

`secret/oracle/fetch.sh` also downloads `engine/config.hpp`, `engine/util/format.hpp` and SimulationCraft's copy
of the fmt library (`engine/lib/fmt/`: `base.h`, `format.h`, `format-inl.h`, `format.cpp`) to build the program
that prints the expected values. Those files are not part of this folder.

## Changes made to the C++

None. Both C++ files are byte for byte the originals; only their folder is different.

## What is under GPL-3.0

- the C++ source in `repo/cpp/`;
- the Rust starting code in `repo/src/`, whose API follows the C++;
- the Rust reference answer and the other ports in `secret/` (`solution.patch`, `alt-fixes/`, `invalid-fixes/`);
- the tests in `tests/public/` and `secret/tests/grade/`, and the program in `secret/oracle/`;
- any port made from this C++ source, including the ports that models write for this challenge.
