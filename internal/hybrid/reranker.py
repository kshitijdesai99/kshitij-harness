"""Private loopback ONNX INT8 hybrid helper (embedder + reranker).

Only --download may access the model hub. During --serve, the HTTP parent
delegates inference to at most one active --worker child process at a time
under inference_lock so the OS reclaims 100% of the old model's RSS on role
switches.
"""
import hashlib
import hmac
import json
import math
import os
import select
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

EMBEDDING_MODEL = "onnx-community/harrier-oss-v1-0.6b-ONNX"
MODEL = "onnx-community/gte-multilingual-reranker-base"
EMBEDDING_PATTERNS = [
    "onnx/model_quantized.onnx",
    "onnx/model_quantized.onnx_data",
    "tokenizer.json",
    "tokenizer_config.json",
    "config.json",
]
RERANKER_PATTERNS = [
    "onnx/model_int8.onnx",
    "tokenizer.json",
    "tokenizer_config.json",
    "special_tokens_map.json",
    "config.json",
]
QUERY_INSTRUCTION = (
    "Instruct: Given a user request, retrieve relevant saved memories\nQuery: "
)
# Go supplies the digest of the exact embedded source, not a manually bumped tag.
REVISION = os.environ.get("KH_RERANKER_REVISION", "unmanaged")
SECRET = os.environ.pop("KH_RERANKER_SECRET", "")

MAX_BODY = 2 * 1024 * 1024
# Allow a burst of three full-budget workers: two queued, one inferring.
# Keep the Go client's 25s deadline above the combined 24s service budget.
LOCK_WAIT_SECONDS = 16
INFERENCE_SECONDS = 8
WORKER_START_SECONDS = 15
WORKER_STOP_SECONDS = 2
MAX_LENGTH = 8192
EMBED_PAD_ID = 151643
EMBED_PAD_TOKEN = "<|endoftext|>"


def signature(message):
    return hmac.new(SECRET.encode(), message.encode(), hashlib.sha256).hexdigest()


def download(cache):
    from huggingface_hub import snapshot_download
    snapshot_download(
        EMBEDDING_MODEL,
        cache_dir=cache,
        allow_patterns=EMBEDDING_PATTERNS,
    )
    snapshot_download(
        MODEL,
        cache_dir=cache,
        allow_patterns=RERANKER_PATTERNS,
    )


def _sigmoid(logit):
    if not math.isfinite(logit):
        raise ValueError("non-finite model logit")
    if logit >= 0:
        value = 1.0 / (1.0 + math.exp(-logit))
    else:
        exp_x = math.exp(logit)
        value = exp_x / (1.0 + exp_x)
    if not math.isfinite(value):
        raise ValueError("non-finite model score")
    return value


def _load_role(role, cache):
    from huggingface_hub import snapshot_download
    import onnxruntime as ort
    from tokenizers import Tokenizer

    if role == "embed":
        model_dir = snapshot_download(
            EMBEDDING_MODEL,
            cache_dir=cache,
            local_files_only=True,
            allow_patterns=EMBEDDING_PATTERNS,
        )
        model_path = os.path.join(model_dir, "onnx", "model_quantized.onnx")
        if not os.path.isfile(model_path):
            raise FileNotFoundError(model_path)
        tokenizer = Tokenizer.from_file(os.path.join(model_dir, "tokenizer.json"))
        tokenizer.enable_truncation(max_length=MAX_LENGTH)
        tokenizer.enable_padding(
            direction="right",
            pad_id=EMBED_PAD_ID,
            pad_token=EMBED_PAD_TOKEN,
        )
    elif role == "rerank":
        model_dir = snapshot_download(
            MODEL,
            cache_dir=cache,
            local_files_only=True,
            allow_patterns=RERANKER_PATTERNS,
        )
        model_path = os.path.join(model_dir, "onnx", "model_int8.onnx")
        if not os.path.isfile(model_path):
            raise FileNotFoundError(model_path)
        tokenizer = Tokenizer.from_file(os.path.join(model_dir, "tokenizer.json"))
        tokenizer.no_padding()
        tokenizer.enable_truncation(max_length=MAX_LENGTH)
    else:
        raise ValueError("unknown worker role")

    opts = ort.SessionOptions()
    opts.enable_cpu_mem_arena = False
    opts.enable_mem_pattern = False
    opts.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_BASIC
    session = ort.InferenceSession(
        model_path, sess_options=opts, providers=["CPUExecutionProvider"]
    )
    return session, tokenizer


def embed_texts(session, tokenizer, texts, kind="document"):
    import numpy as np
    deadline = time.monotonic() + INFERENCE_SECONDS
    if kind == "query":
        prepared = [QUERY_INSTRUCTION + t for t in texts]
    else:
        prepared = list(texts)
    encodings = tokenizer.encode_batch(prepared)
    input_ids = np.array([enc.ids for enc in encodings], dtype=np.int64)
    attention_mask = np.array(
        [enc.attention_mask for enc in encodings], dtype=np.int64
    )
    outputs = session.run(
        ["sentence_embedding"],
        {"input_ids": input_ids, "attention_mask": attention_mask},
    )
    if time.monotonic() > deadline:
        raise TimeoutError("embedding request exceeded its time budget")
    vecs = np.asarray(outputs[0], dtype=np.float32)
    if vecs.ndim != 2 or vecs.shape[0] != len(texts) or vecs.shape[1] == 0:
        raise ValueError("invalid embedding output shape")
    if not np.all(np.isfinite(vecs)):
        raise ValueError("non-finite embedding value")
    return vecs.tolist()


def score_documents(session, tokenizer, query, documents):
    import numpy as np
    results = []
    deadline = time.monotonic() + INFERENCE_SECONDS
    # Single-pair batches keep INT8 quantization deterministic and bound RAM.
    for index, doc in enumerate(documents):
        if time.monotonic() > deadline:
            raise TimeoutError("reranking request exceeded its time budget")
        enc = tokenizer.encode(query, doc)
        input_ids = np.array([enc.ids], dtype=np.int64)
        attention_mask = np.array([enc.attention_mask], dtype=np.int64)
        token_type_ids = np.zeros_like(input_ids, dtype=np.int64)
        outputs = session.run(
            None,
            {
                "input_ids": input_ids,
                "attention_mask": attention_mask,
                "token_type_ids": token_type_ids,
            },
        )
        value = _sigmoid(float(outputs[0][0][0]))
        results.append({"index": index, "relevance_score": value})
    # An individual model call cannot be interrupted, so also reject a
    # final document that finishes after the bounded inference budget.
    if time.monotonic() > deadline:
        raise TimeoutError("reranking request exceeded its time budget")
    return sorted(results, key=lambda r: r["relevance_score"], reverse=True)


def run_worker(role, cache, stdin=None, stdout=None):
    os.environ["HF_HUB_OFFLINE"] = "1"
    os.environ["TRANSFORMERS_OFFLINE"] = "1"
    session, tokenizer = _load_role(role, cache)
    inp = sys.stdin if stdin is None else stdin
    out = sys.stdout if stdout is None else stdout
    out.write(json.dumps({"ready": True}) + "\n")
    out.flush()
    for raw in inp:
        line = raw.strip()
        if not line:
            continue
        try:
            req = json.loads(line)
            op = req.get("op")
            if role == "embed" and op == "embed":
                embeddings = embed_texts(
                    session, tokenizer, req["texts"], req.get("kind", "document")
                )
                resp = {"ok": True, "embeddings": embeddings}
            elif role == "rerank" and op == "rerank":
                results = score_documents(
                    session, tokenizer, req["query"], req["documents"]
                )
                resp = {"ok": True, "results": results}
            else:
                resp = {"ok": False, "error": "invalid worker op"}
        except Exception as exc:
            resp = {"ok": False, "error": type(exc).__name__}
        out.write(json.dumps(resp, allow_nan=False) + "\n")
        out.flush()


def _readline_timeout(stream, timeout):
    try:
        fd = stream.fileno()
    except (AttributeError, OSError, ValueError):
        return stream.readline()
    ready, _, _ = select.select([fd], [], [], timeout)
    if not ready:
        raise TimeoutError("worker response timed out")
    return stream.readline()


def _default_worker_argv(role, cache):
    script = globals().get("__file__")
    if script and os.path.isfile(script):
        return [sys.executable, "-u", script, "--worker", role, cache]
    orig = getattr(sys, "orig_argv", [])
    if "-c" in orig:
        idx = orig.index("-c")
        if idx + 1 < len(orig):
            return [sys.executable, "-u", "-c", orig[idx + 1], "--worker", role, cache]
    raise RuntimeError("unable to locate helper entrypoint for worker subprocess")


class ModelRuntime:
    """Manages at most one active role worker subprocess so OS reclaims RSS."""

    def __init__(self, cache, worker_argv=None):
        self.cache = cache
        self._worker_argv = worker_argv
        self._active = None
        self._proc = None

    def close(self):
        proc = self._proc
        self._proc = None
        self._active = None
        if proc is None:
            return
        if proc.stdin is not None:
            try:
                proc.stdin.close()
            except OSError:
                pass
        try:
            proc.wait(timeout=WORKER_STOP_SECONDS)
        except subprocess.TimeoutExpired:
            try:
                proc.terminate()
                proc.wait(timeout=WORKER_STOP_SECONDS)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait(timeout=WORKER_STOP_SECONDS)
            except OSError:
                pass
        if proc.stdout is not None:
            try:
                proc.stdout.close()
            except OSError:
                pass

    def _spawn(self, role):
        self.close()
        argv = (
            self._worker_argv(role, self.cache)
            if self._worker_argv is not None
            else _default_worker_argv(role, self.cache)
        )
        env = os.environ.copy()
        env["HF_HUB_OFFLINE"] = "1"
        env["TRANSFORMERS_OFFLINE"] = "1"
        env.pop("KH_RERANKER_SECRET", None)
        proc = subprocess.Popen(
            argv,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            text=True,
            bufsize=1,
            env=env,
        )
        self._proc = proc
        self._active = role
        try:
            line = _readline_timeout(proc.stdout, WORKER_START_SECONDS)
            if not line:
                raise RuntimeError("worker exited before ready")
            ready = json.loads(line)
            if not isinstance(ready, dict) or ready.get("ready") is not True:
                raise RuntimeError("worker did not report ready")
        except Exception:
            self.close()
            raise
        return proc

    def _ensure_worker(self, role):
        if (
            self._active == role
            and self._proc is not None
            and self._proc.poll() is None
        ):
            return self._proc
        return self._spawn(role)

    def _request(self, role, payload):
        proc = self._ensure_worker(role)
        try:
            proc.stdin.write(json.dumps(payload, allow_nan=False) + "\n")
            proc.stdin.flush()
            line = _readline_timeout(proc.stdout, INFERENCE_SECONDS + 4)
            if not line:
                raise RuntimeError("worker closed stdout unexpectedly")
            resp = json.loads(line)
        except Exception:
            self.close()
            raise
        if not isinstance(resp, dict) or not resp.get("ok"):
            err = resp.get("error") if isinstance(resp, dict) else "invalid worker response"
            if err == "TimeoutError":
                raise TimeoutError("worker inference exceeded its time budget")
            raise RuntimeError(err or "worker inference failed")
        return resp

    def embed(self, texts, kind="document"):
        resp = self._request(
            "embed", {"op": "embed", "texts": list(texts), "kind": kind}
        )
        return resp["embeddings"]

    def score(self, query, documents):
        resp = self._request(
            "rerank", {"op": "rerank", "query": query, "documents": list(documents)}
        )
        return resp["results"]


class Handler(BaseHTTPRequestHandler):
    scorer = None
    embedder = None
    runtime = None
    inference_lock = threading.Lock()
    draining = threading.Event()

    def setup(self):
        super().setup()
        self.connection.settimeout(10)

    def log_message(self, *_):
        pass  # Never log queries or memory contents.

    def reply(self, status, data):
        body = json.dumps(data, allow_nan=False).encode()
        try:
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Connection", "close")
            self.end_headers()
            self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError):
            pass  # Canceled clients must not generate server tracebacks.

    def do_GET(self):
        if self.path != "/health":
            return self.reply(404, {"error": "not found"})
        data = {
            "model": MODEL,
            "embedding_model": EMBEDDING_MODEL,
            "ready": True,
            "revision": REVISION,
        }
        challenge = self.headers.get("X-KH-Challenge", "")
        if SECRET and 0 < len(challenge) <= 128:
            data["proof"] = signature("health:" + challenge + ":" + REVISION)
        self.reply(200, data)

    def shutdown_managed(self):
        challenge = self.headers.get("X-KH-Challenge", "")
        auth = self.headers.get("Authorization", "")
        if (not SECRET or not 0 < len(challenge) <= 128 or
                not hmac.compare_digest(auth.encode(), ("Bearer " + signature(
                    "shutdown:" + challenge + ":" + REVISION)).encode())):
            return self.reply(403, {"error": "managed authentication required"})
        if not self.draining.is_set():
            self.draining.set()
            # Do not terminate an active model call or accept more inference.
            def drain():
                with self.inference_lock:
                    if self.runtime is not None:
                        self.runtime.close()
                    self.server.shutdown()
            threading.Thread(target=drain, daemon=True).start()
        self.reply(200, {"stopping": True})

    def _read_json_body(self):
        try:
            length = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            return None, (400, {"error": "invalid content length"})
        if length <= 0 or length > MAX_BODY:
            return None, (413, {"error": "request size out of bounds"})
        try:
            data = json.loads(self.rfile.read(length))
        except (ValueError, TypeError, UnicodeDecodeError):
            return None, (400, {"error": "invalid JSON request body"})
        if not isinstance(data, dict):
            return None, (400, {"error": "expected JSON object"})
        return data, None

    def _check_revision(self):
        revision = self.headers.get("X-KH-Revision")
        if (revision is not None and revision != REVISION) or (SECRET and revision != REVISION):
            self.reply(409, {"error": "helper revision mismatch", "revision": REVISION})
            return False
        return True

    def _handle_embed(self):
        if not self._check_revision():
            return
        data, err = self._read_json_body()
        if err is not None:
            return self.reply(*err)
        texts = data.get("texts")
        kind = data.get("kind", "document")
        if (not isinstance(texts, list) or not 1 <= len(texts) <= 128 or
                any(not isinstance(t, str) or not t.strip() for t in texts) or
                kind not in ("query", "document")):
            return self.reply(400, {"error": "expected 1..128 non-empty texts and kind query|document"})
        if self.draining.is_set():
            return self.reply(503, {"error": "local helper is stopping"})
        if not self.inference_lock.acquire(timeout=LOCK_WAIT_SECONDS):
            return self.reply(503, {"error": "local helper is busy"})
        try:
            if self.draining.is_set():
                return self.reply(503, {"error": "local helper is stopping"})
            try:
                embeddings = self.embedder(texts, kind)
            except Exception:
                return self.reply(500, {"error": "local embedding inference failed"})
            self.reply(200, {
                "model": EMBEDDING_MODEL,
                "revision": REVISION,
                "embeddings": embeddings,
            })
        finally:
            self.inference_lock.release()

    def _handle_rerank(self):
        if not self._check_revision():
            return
        data, err = self._read_json_body()
        if err is not None:
            return self.reply(*err)
        query, docs = data.get("query"), data.get("documents")
        if (not isinstance(query, str) or not query.strip() or
                not isinstance(docs, list) or not 1 <= len(docs) <= 128 or
                any(not isinstance(d, str) for d in docs)):
            return self.reply(400, {"error": "expected query and 1..128 document strings"})
        if self.draining.is_set():
            return self.reply(503, {"error": "local reranker is stopping"})
        if not self.inference_lock.acquire(timeout=LOCK_WAIT_SECONDS):
            return self.reply(503, {"error": "local reranker is busy"})
        try:
            if self.draining.is_set():
                return self.reply(503, {"error": "local reranker is stopping"})
            try:
                results = self.scorer(query, docs)
            except Exception:
                return self.reply(500, {"error": "local reranker inference failed"})
            self.reply(200, {"model": MODEL, "revision": REVISION, "results": results})
        finally:
            self.inference_lock.release()

    def do_POST(self):
        if self.path == "/shutdown":
            return self.shutdown_managed()
        if self.path == "/embed":
            return self._handle_embed()
        if self.path == "/rerank":
            return self._handle_rerank()
        return self.reply(404, {"error": "not found"})


if __name__ == "__main__":
    args = sys.argv[1:]
    if len(args) == 2 and args[0] == "--download":
        download(args[1])
    elif len(args) == 3 and args[0] == "--worker":
        run_worker(args[1], args[2])
    elif len(args) == 2 and args[0] == "--serve":
        cache = args[1]
        os.environ["HF_HUB_OFFLINE"] = "1"
        os.environ["TRANSFORMERS_OFFLINE"] = "1"
        # Bind before serving: competing processes cannot bind twice.
        server = ThreadingHTTPServer(("127.0.0.1", 11435), Handler)
        rt = None
        rt = ModelRuntime(cache)
        Handler.scorer = staticmethod(rt.score)
        Handler.embedder = staticmethod(rt.embed)
        Handler.runtime = rt
        try:
            server.serve_forever()
        finally:
            if rt is not None:
                rt.close()
            server.server_close()
    else:
        raise SystemExit("unknown mode")
