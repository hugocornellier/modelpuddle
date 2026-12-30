#!/usr/bin/env python3
"""peak-memory-from-log.py: true peak memory of llama.cpp models, from the engine's own log.

usage: python3 ops/peak-memory-from-log.py --summary ~/.puddle/bench/summary.jsonl
           [--num-ctx 65536] [--context N] [--projector SHA12=BYTES ...] [--all] ENGINE_LOG... > peak.tsv

Ollama up to v0.40.26 reads a loaded model's memory from llama-server's "buffer size" lines and
keeps only the LAST line of each kind, so GET /api/ps reads too low for a model whose weights or
caches come in several buffers (fixed after v0.40.26 by ollama/ollama#20886, whose rules this
follows: weights, KV caches and recurrent state add up, the compute buffer counts once at its
largest). The log says nothing about a model's name. So each load is tied to a model by the wrong
figure: worked out from the log the old way, to the byte, and looked up among the readings the
bench runs recorded. A load no run recorded, or that two models share, is reported and left out.
For a model whose own context is shorter than --num-ctx, --context is the one it was loaded with.

Output is the file `modelpuddle-server admin import-peak-memory` takes, one line per model: its
largest true reading. Models that /api/ps had right are left out unless --all. A vision projector
on the GPU is not in the buffer lines: give its size with --projector (its blob's first 12
digits, as in the log's --mmproj) to add it; one without a size is named on stderr.
"""
import argparse
import collections
import json
import re
import sys

MIB = 1 << 20
BUFFER = re.compile(r"([A-Za-z_]\w*):\s+(\S+)\s+(layer input|rotation|h_nextn|model|KV|RS|compute|output)\s+buffer size\s*=\s*([\d.]+)\s*MiB")
ADDS_UP = {"model", "KV", "RS", "rotation"}


def on_gpu(backend):
    return not (backend in ("CPU", "BLAS") or backend.startswith("CPU_") or backend.endswith("_Host"))


def loads(lines):
    """Every model load in the log: context, projector, the /api/ps figure and the true one."""
    load = None
    for line in lines:
        if "--model" in line and "--port" in line:
            if load:
                yield finish(load)
            ctx = re.search(r" -c (\d+)", line)
            projector = re.search(r"--mmproj \S*sha256-(\w{12})", line)
            model = re.search(r"--model \S*sha256-(\w{12})", line)
            at = re.search(r"time=(\d{4}-\d\d-\d\d)T(\d\d:\d\d:\d\d)", line)
            load = {"ctx": int(ctx[1]) if ctx else 0, "blob": model[1] if model else "?",
                    "projector": projector[1] if projector else None,
                    "projector_gpu": False, "at": " ".join(at.groups()) if at else "", "sum": {}, "last": {}}
        elif load is not None:
            if "mtmd_backends: using " in line and on_gpu(line.split("using ")[1].split()[0]):
                load["projector_gpu"] = True
            m = BUFFER.search(line) if "buffer size" in line else None
            if m:
                key, size = m.groups()[:3], int(float(m[4]) * MIB)
                old = load["sum"].get(key, 0)
                load["last"][key] = size
                load["sum"][key] = old + size if key[2] in ADDS_UP else max(old, size) if key[2] == "compute" else size
    if load:
        yield finish(load)


def finish(load):
    for kind in ("sum", "last"):
        load[kind] = sum(v for k, v in load[kind].items() if on_gpu(k[1]))
    return load


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--summary", required=True)
    p.add_argument("--num-ctx", type=int, default=65536)
    p.add_argument("--context", type=int)
    p.add_argument("--projector", action="append", default=[], metavar="SHA12=BYTES")
    p.add_argument("--all", action="store_true")
    p.add_argument("logs", nargs="+")
    a = p.parse_args()
    context = a.context or a.num_ctx
    projectors = {k: int(v) for k, v in (x.split("=") for x in a.projector)}

    recorded = collections.defaultdict(set)
    with open(a.summary) as f:
        for line in f:
            run = json.loads(line)
            m = run.get("engine_memory")
            if m and m["context_length"] == context and m.get("runner") != "mlx":
                recorded[m["size_bytes"]].add((run["model"], "" if m.get("quantization_level") == "unknown" else m.get("quantization_level", "")))

    best, shown, missing = {}, collections.Counter(), set()
    for path in a.logs:
        with open(path, errors="replace") as f:
            for load in loads(f):
                if load["ctx"] != context or not load["sum"]:
                    continue
                models = recorded.get(load["last"], ())
                if len(models) != 1:
                    print(f"left out: {load['blob']} loaded {load['at']}, {load['last']} bytes: {len(models)} models recorded that", file=sys.stderr)
                    continue
                model = next(iter(models))
                shown[model] = max(shown[model], load["last"])
                size = load["sum"]
                if load["projector"] and load["projector_gpu"]:
                    size += projectors.get(load["projector"], 0)
                    if load["projector"] not in projectors:
                        missing.add((model[0], load["projector"]))
                if model not in best or size > best[model][0]:
                    best[model] = (size, load["at"])
    for model, blob in sorted(missing):
        print(f"{model}: projector {blob} is not counted, give --projector {blob}=BYTES", file=sys.stderr)
    for (model, quant), (size, at) in sorted(best.items()):
        if a.all or size > shown[model, quant]:
            print(f"# {model}: /api/ps said {shown[model, quant] / 1e9:.1f} GB, true {size / 1e9:.1f} GB")
            print(at, model, size, size, context, quant, a.num_ctx, sep="\t")


if __name__ == "__main__":
    main()
