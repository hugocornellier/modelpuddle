#!/usr/bin/python3 -I
# fake-ollama: a tiny stand-in for the Ollama HTTP API, for testing the pilot pipeline end to end
# (ops/pilot/e2e.sh) without loading a model. It serves one model and answers /api/chat from a
# canned script: SCRIPT is JSON {"model": "name:tag", "seeds": {"<seed>": [turn, ...],
# "default": [...]}}, where turn k answers the request that already holds k assistant messages.
# A turn is {"tool_calls": [{"name": ..., "arguments": {...}}]} or {"content": "..."}.
# Every request is logged as one JSON line to LOG.
#
#   fake-ollama.py PORT SCRIPT LOG
import http.server, json, sys, threading, time

PORT, SCRIPT, LOG = int(sys.argv[1]), sys.argv[2], sys.argv[3]
with open(SCRIPT) as f:
    script = json.load(f)
MODEL = script["model"]
DIGEST = "f" * 64
DETAILS = {"format": "gguf", "family": "fake", "families": ["fake"], "parameter_size": "1.0B",
           "quantization_level": "Q4_K_M"}
lock = threading.Lock()


def log(entry):
    with lock, open(LOG, "a") as f:
        f.write(json.dumps(entry) + "\n")


def now():
    return time.strftime("%Y-%m-%dT%H:%M:%S.000000000Z", time.gmtime())


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def send(self, obj, code=200):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def body(self):
        n = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(n) if n else b""
        try:
            return json.loads(raw or b"{}")
        except ValueError:
            return {}

    def do_HEAD(self):
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_GET(self):
        log({"method": "GET", "path": self.path, "host": self.headers.get("Host")})
        if self.path == "/" :
            body = b"Ollama is running"
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        elif self.path.startswith("/api/version"):
            self.send({"version": "0.40.18"})
        elif self.path.startswith("/api/tags"):
            self.send({"models": [{"name": MODEL, "model": MODEL, "modified_at": now(), "size": 1 << 30,
                                   "digest": DIGEST, "details": DETAILS}]})
        elif self.path.startswith("/api/ps"):
            self.send({"models": [{"name": MODEL, "model": MODEL, "size": 1 << 30, "digest": DIGEST,
                                   "details": DETAILS, "expires_at": now(), "size_vram": 1 << 30,
                                   "context_length": 65536}]})
        else:
            self.send({"error": "not found"}, 404)

    def do_POST(self):
        req = self.body()
        entry = {"method": "POST", "path": self.path, "host": self.headers.get("Host"), "model": req.get("model")}
        if self.path.startswith("/api/show"):
            log(entry)
            self.send({"license": "", "modelfile": "", "parameters": "", "template": "{{ .Prompt }}",
                       "details": DETAILS, "model_info": {"general.architecture": "fake",
                                                          "general.parameter_count": 1000000000},
                       "capabilities": ["completion", "tools"], "modified_at": now()})
        elif self.path.startswith("/api/generate"):
            log(entry)
            self.send({"model": MODEL, "created_at": now(), "response": "", "done": True, "done_reason": "unload"})
        elif self.path.startswith("/api/chat"):
            msgs = req.get("messages") or []
            seed = str((req.get("options") or {}).get("seed"))
            turns = script["seeds"].get(seed, script["seeds"]["default"])
            k = sum(1 for m in msgs if m.get("role") == "assistant")
            turn = turns[min(k, len(turns) - 1)]
            entry.update({"seed": seed, "turn": k, "messages": len(msgs), "tools": len(req.get("tools") or []),
                          "num_ctx": (req.get("options") or {}).get("num_ctx")})
            log(entry)
            message = {"role": "assistant", "content": turn.get("content", "")}
            if turn.get("tool_calls"):
                message["tool_calls"] = [{"function": {"index": i, "name": c["name"], "arguments": c["arguments"]}}
                                         for i, c in enumerate(turn["tool_calls"])]
            lines = [{"model": MODEL, "created_at": now(), "message": message, "done": False},
                     {"model": MODEL, "created_at": now(), "message": {"role": "assistant", "content": ""},
                      "done": True, "done_reason": "stop", "total_duration": 50000000, "load_duration": 1000000,
                      "prompt_eval_count": 100 * (k + 1), "prompt_eval_duration": 20000000,
                      "eval_count": 40, "eval_duration": 30000000}]
            body = b"".join(json.dumps(l).encode() + b"\n" for l in lines)
            self.send_response(200)
            self.send_header("Content-Type", "application/x-ndjson")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        else:
            log(entry)
            self.send({"error": "not found"}, 404)


http.server.ThreadingHTTPServer.allow_reuse_address = True
http.server.ThreadingHTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
