"""Exercise the embedded server without onnxruntime, model downloads, or fixed ports."""
import hashlib
import hmac
import http.client
import importlib.util
import io
import json
import math
import os
from pathlib import Path
import sys
import tempfile
import threading
import time
import types
import unittest
from unittest.mock import Mock, patch

spec = importlib.util.spec_from_file_location("reranker", Path(__file__).parent.parent / "reranker.py")
runtime = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runtime)


class FakeArray:
    """Minimal numpy.ndarray stand-in for stdlib-only helper tests."""
    def __init__(self, data):
        self._data = data
        if isinstance(data, list) and data and isinstance(data[0], list):
            self.ndim = 2
            self.shape = (len(data), len(data[0]))
        elif isinstance(data, list):
            self.ndim = 1
            self.shape = (len(data),)
        else:
            self.ndim = 0
            self.shape = ()

    def tolist(self):
        return [list(row) if isinstance(row, list) else row for row in self._data]


def fake_numpy():
    def isfinite(arr):
        rows = arr._data if isinstance(arr, FakeArray) else arr
        return all(math.isfinite(x) for row in rows for x in (row if isinstance(row, list) else [row]))

    def zeros_like(arr, dtype=None):
        rows = arr._data if isinstance(arr, FakeArray) else arr
        return FakeArray([[0 for _ in row] for row in rows])

    return types.SimpleNamespace(
        int64="int64",
        float32="float32",
        array=lambda data, dtype=None: FakeArray(data),
        asarray=lambda data, dtype=None: data if isinstance(data, FakeArray) else FakeArray(data),
        zeros_like=zeros_like,
        isfinite=isfinite,
        all=lambda v: bool(v),
    )


class ServerTests(unittest.TestCase):
    def setUp(self):
        runtime.Handler.draining.clear()
        runtime.Handler.runtime = None
        runtime.Handler.scorer = staticmethod(lambda q, docs: [
            {"index": i, "relevance_score": 0.5} for i in range(len(docs))])
        runtime.Handler.embedder = staticmethod(lambda texts, kind="document": [
            [1.0, 0.0] if kind == "query" else [0.0, 1.0] for _ in texts])
        self.server = runtime.ThreadingHTTPServer(("127.0.0.1", 0), runtime.Handler)
        self.thread = threading.Thread(target=self.server.serve_forever)
        self.thread.start()

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join()

    def request(self, path="/rerank", data=None, method="POST", headers=None):
        conn = http.client.HTTPConnection(*self.server.server_address, timeout=2)
        try:
            conn.request(method, path, json.dumps(data), headers or {})
            response = conn.getresponse()
            return response.status, json.loads(response.read())
        finally:
            conn.close()

    def test_health_identity_and_response_shape(self):
        status, data = self.request("/health", method="GET")
        self.assertEqual((status, data), (200, {
            "model": runtime.MODEL,
            "embedding_model": runtime.EMBEDDING_MODEL,
            "ready": True,
            "revision": runtime.REVISION,
        }))
        status, data = self.request(data={"query": "q", "documents": ["a", "b"]})
        self.assertEqual(status, 200)
        self.assertEqual(data["revision"], runtime.REVISION)
        self.assertEqual([r["index"] for r in data["results"]], [0, 1])
        self.assertEqual(data["results"][0]["relevance_score"], 0.5)

    def test_embed_endpoint_shape_kind_and_revision_fencing(self):
        embedder = Mock(side_effect=lambda texts, kind: [[1.0, 0.0] if kind == "query" else [0.0, 1.0] for _ in texts])
        runtime.Handler.embedder = staticmethod(embedder)

        status, data = self.request("/embed", data={"texts": ["hello"], "kind": "query"})
        self.assertEqual(status, 200)
        self.assertEqual(data, {
            "model": runtime.EMBEDDING_MODEL,
            "revision": runtime.REVISION,
            "embeddings": [[1.0, 0.0]],
        })
        embedder.assert_called_with(["hello"], "query")

        status, data = self.request("/embed", data={"texts": ["doc a", "doc b"]})
        self.assertEqual(status, 200)
        self.assertEqual(data["embeddings"], [[0.0, 1.0], [0.0, 1.0]])
        embedder.assert_called_with(["doc a", "doc b"], "document")

        for bad in (
            {"texts": []},
            {"texts": ["   "]},
            {"texts": [123]},
            {"texts": ["ok"], "kind": "other"},
            {"texts": ["ok"] * 129},
        ):
            with self.subTest(bad=bad):
                self.assertEqual(self.request("/embed", data=bad)[0], 400)

        for secret in ("", "kh-helper-v1:" + "f" * 64):
            with self.subTest(secret=bool(secret)), patch.object(runtime, "SECRET", secret):
                for headers, expected in (({}, 409 if secret else 200),
                                          ({"X-KH-Revision": "wrong"}, 409),
                                          ({"X-KH-Revision": runtime.REVISION}, 200)):
                    embedder.reset_mock()
                    status, data = self.request("/embed", data={"texts": ["x"], "kind": "document"}, headers=headers)
                    self.assertEqual(status, expected)
                    self.assertEqual(data["revision"], runtime.REVISION)
                    self.assertEqual(embedder.call_count, 1 if expected == 200 else 0)

    def test_revision_header_fences_managed_inference(self):
        scorer = Mock(return_value=[])
        runtime.Handler.scorer = staticmethod(scorer)
        for secret in ("", "kh-helper-v1:" + "f" * 64):
            with self.subTest(secret=bool(secret)), patch.object(runtime, "SECRET", secret):
                for headers, expected in (({}, 409 if secret else 200),
                                          ({"X-KH-Revision": "wrong"}, 409),
                                          ({"X-KH-Revision": runtime.REVISION}, 200)):
                    scorer.reset_mock()
                    status, data = self.request(data={"query": "q", "documents": ["d"]}, headers=headers)
                    self.assertEqual(status, expected)
                    self.assertEqual(data["revision"], runtime.REVISION)
                    self.assertEqual(scorer.call_count, 1 if expected == 200 else 0)

    def test_managed_shutdown_requires_secret_and_drains_inference(self):
        secret, challenge = "test-private-secret", "fresh-challenge"
        with patch.object(runtime, "SECRET", secret):
            status, health = self.request("/health", method="GET", headers={"X-KH-Challenge": challenge})
            self.assertEqual(status, 200)
            proof = hmac.new(secret.encode(), ("health:" + challenge + ":" + runtime.REVISION).encode(), hashlib.sha256).hexdigest()
            self.assertEqual(health["proof"], proof)
            for headers in ({}, {"Authorization": "Bearer é"}, {"Authorization": "Bearer " + proof}):
                self.assertEqual(self.request("/shutdown", headers=headers)[0], 403)
            # Health is an unauthenticated signing oracle: even a challenge
            # containing the shutdown prefix must not mint control authority.
            _, oracle = self.request("/health", method="GET", headers={"X-KH-Challenge": "shutdown:" + challenge})
            with patch.object(self.server, "shutdown") as rejected:
                self.assertEqual(self.request("/shutdown", headers={"Authorization": "Bearer " + oracle["proof"], "X-KH-Challenge": challenge})[0], 403)
                self.assertFalse(rejected.called)
            auth = hmac.new(secret.encode(), ("shutdown:" + challenge + ":" + runtime.REVISION).encode(), hashlib.sha256).hexdigest()
            fake_runtime = Mock()
            runtime.Handler.runtime = fake_runtime
            with patch.object(self.server, "shutdown") as shutdown:
                runtime.Handler.inference_lock.acquire()
                try:
                    self.assertEqual(self.request("/shutdown", headers={"Authorization": "Bearer " + auth, "X-KH-Challenge": challenge})[0], 200)
                    self.assertFalse(shutdown.called, "must drain active inference before shutdown")
                    self.assertFalse(fake_runtime.close.called, "must not close worker during active inference")
                    self.assertEqual(self.request(data={"query": "q", "documents": ["d"]}, headers={"X-KH-Revision": runtime.REVISION})[0], 503)
                    self.assertEqual(self.request("/embed", data={"texts": ["d"]}, headers={"X-KH-Revision": runtime.REVISION})[0], 503)
                finally:
                    runtime.Handler.inference_lock.release()
                for _ in range(100):
                    if shutdown.called:
                        break
                    time.sleep(0.01)
                self.assertTrue(shutdown.called)
                self.assertEqual(fake_runtime.close.call_count, 1)

    def test_invalid_requests(self):
        for data in [None, [], {}, {"query": "", "documents": ["d"]},
                     {"query": "q", "documents": []},
                     {"query": "q", "documents": [None]},
                     {"query": "q", "documents": ["d"] * 129}]:
            with self.subTest(data=data):
                self.assertEqual(self.request(data=data)[0], 400)
        conn = http.client.HTTPConnection(*self.server.server_address, timeout=2)
        try:
            conn.putrequest("POST", "/rerank")
            conn.putheader("Content-Length", str(runtime.MAX_BODY + 1))
            conn.endheaders()
            response = conn.getresponse()
            self.assertEqual(response.status, 413)
            response.read()
        finally:
            conn.close()
        self.assertEqual(self.request("/other")[0], 404)

    def test_inference_failure_is_sanitized(self):
        def fail(*_):
            raise ValueError("private memory contents")
        runtime.Handler.scorer = staticmethod(fail)
        status, body = self.request(data={"query": "q", "documents": ["d"]})
        self.assertEqual(status, 500)
        self.assertNotIn("private", str(body))
        self.assertTrue(runtime.Handler.inference_lock.acquire(timeout=1))
        runtime.Handler.inference_lock.release()

    def test_concurrent_callers_wait_and_health_remains_responsive(self):
        entered, release, waiting = threading.Event(), threading.Event(), threading.Event()
        class ObservedLock:
            def __init__(self): self.lock = threading.Lock()
            def acquire(self, *args, **kwargs):
                if self.lock.locked():
                    waiting.set()
                return self.lock.acquire(*args, **kwargs)
            def release(self): self.lock.release()
        def score(q, docs):
            entered.set()
            if not release.wait(2):
                raise TimeoutError("test did not release inference")
            return [{"index": 0, "relevance_score": 0.5}]
        runtime.Handler.scorer = staticmethod(score)
        responses = []
        def request():
            responses.append(self.request(data={"query": "q", "documents": ["d"]})[0])
        with patch.object(runtime.Handler, "inference_lock", ObservedLock()):
            first, second = threading.Thread(target=request), threading.Thread(target=request)
            first.start()
            try:
                self.assertTrue(entered.wait(1), "first inference did not start")
                second.start()
                self.assertTrue(waiting.wait(1), "second caller did not reach occupied lock")
                self.assertEqual(self.request("/health", method="GET")[0], 200)
            finally:
                release.set()
                first.join(2)
                if second.ident is not None:
                    second.join(2)
            self.assertFalse(first.is_alive())
            self.assertFalse(second.is_alive())
        self.assertEqual(sorted(responses), [200, 200])

    def test_three_worker_burst_completes_within_client_budget(self):
        scale = 0.025
        duration = runtime.INFERENCE_SECONDS * scale * 0.55
        barrier = threading.Barrier(3)
        responses = []
        def score(q, docs):
            time.sleep(duration)
            return [{"index": 0, "relevance_score": 0.5}]
        def request():
            barrier.wait()
            responses.append(self.request(data={"query": "q", "documents": ["d"]})[0])
        runtime.Handler.scorer = staticmethod(score)
        with patch.object(runtime, "LOCK_WAIT_SECONDS", runtime.LOCK_WAIT_SECONDS * scale):
            workers = [threading.Thread(target=request) for _ in range(3)]
            for worker in workers:
                worker.start()
            for worker in workers:
                worker.join(2)
                self.assertFalse(worker.is_alive())
        self.assertEqual(sorted(responses), [200, 200, 200])

    def test_queue_exhaustion_is_bounded_and_does_not_block_health(self):
        with patch.object(runtime, "LOCK_WAIT_SECONDS", 0.05, create=True):
            runtime.Handler.inference_lock.acquire()
            try:
                started = time.monotonic()
                self.assertEqual(self.request(data={"query": "q", "documents": ["d"]})[0], 503)
                elapsed = time.monotonic() - started
                self.assertGreaterEqual(elapsed, 0.04)
                self.assertLess(elapsed, 1)
                self.assertEqual(self.request("/health", method="GET")[0], 200)
            finally:
                runtime.Handler.inference_lock.release()

    def test_disconnected_client_does_not_raise_or_log(self):
        for error in (BrokenPipeError, ConnectionResetError):
            for stage in ("end_headers", "write"):
                with self.subTest(error=error, stage=stage):
                    handler = object.__new__(runtime.Handler)
                    handler.send_response = Mock()
                    handler.send_header = Mock()
                    handler.end_headers = Mock()
                    handler.wfile = Mock()
                    target = handler.end_headers if stage == "end_headers" else handler.wfile.write
                    target.side_effect = error("client disconnected")
                    with patch("sys.stderr") as stderr:
                        handler.reply(200, {"results": []})
                    stderr.write.assert_not_called()


class ModelTests(unittest.TestCase):
    def _make_model_env(self, tmp):
        root = Path(tmp)
        embed_dir = root / "embed"
        rerank_dir = root / "rerank"
        (embed_dir / "onnx").mkdir(parents=True)
        (rerank_dir / "onnx").mkdir(parents=True)
        (embed_dir / "onnx" / "model_quantized.onnx").write_bytes(b"")
        (embed_dir / "tokenizer.json").write_text("{}")
        (rerank_dir / "onnx" / "model_int8.onnx").write_bytes(b"")
        (rerank_dir / "tokenizer.json").write_text("{}")

        calls = []

        def snapshot_download(repo_id, **kwargs):
            calls.append(("snapshot_download", repo_id, kwargs))
            return str(embed_dir if repo_id == runtime.EMBEDDING_MODEL else rerank_dir)

        class FakeTokenizer:
            def __init__(self, path):
                self.path = path
                self.padding = None
                self.no_pad = False
                self.truncation = None

            @classmethod
            def from_file(cls, path):
                tok = cls(path)
                calls.append(("tokenizer", path, tok))
                return tok

            def enable_truncation(self, **kwargs):
                self.truncation = kwargs

            def enable_padding(self, **kwargs):
                self.padding = kwargs

            def no_padding(self):
                self.no_pad = True

            def encode_batch(self, texts):
                calls.append(("encode_batch", list(texts)))
                return [types.SimpleNamespace(ids=[1, 2], attention_mask=[1, 1]) for _ in texts]

            def encode(self, query, doc):
                calls.append(("encode", query, doc))
                return types.SimpleNamespace(ids=[10, 20], attention_mask=[1, 1])

        sessions = []

        class FakeSessionOptions:
            enable_cpu_mem_arena = True
            enable_mem_pattern = True
            graph_optimization_level = None

        class FakeSession:
            def __init__(self, model_path, sess_options=None, providers=None):
                self.model_path = model_path
                self.sess_options = sess_options
                self.providers = providers
                sessions.append(self)
                calls.append(("session", model_path, providers))

            def run(self, output_names, feed):
                calls.append(("run", self.model_path, output_names, sorted(feed.keys())))
                if self.model_path.endswith("model_quantized.onnx"):
                    batch = len(feed["input_ids"]._data)
                    return [FakeArray([[0.6, 0.8] for _ in range(batch)])]
                # Return deterministic logits for GTE reranker.
                return [[[-2.0 if len([c for c in calls if c[0] == "run" and c[1].endswith("model_int8.onnx")]) == 1 else 2.0]]]

        ort = types.SimpleNamespace(
            SessionOptions=FakeSessionOptions,
            GraphOptimizationLevel=types.SimpleNamespace(ORT_ENABLE_BASIC="basic"),
            InferenceSession=FakeSession,
        )
        modules = {
            "huggingface_hub": types.SimpleNamespace(snapshot_download=snapshot_download),
            "tokenizers": types.SimpleNamespace(Tokenizer=FakeTokenizer),
            "onnxruntime": ort,
            "numpy": fake_numpy(),
        }
        return modules, calls, sessions

    def test_download_is_explicit(self):
        calls = []
        hub = types.SimpleNamespace(snapshot_download=lambda *a, **kw: calls.append((a, kw)))
        with patch.dict("sys.modules", huggingface_hub=hub):
            runtime.download("/private/cache")
        self.assertEqual(len(calls), 2)
        self.assertEqual(calls[0][0], (runtime.EMBEDDING_MODEL,))
        self.assertEqual(calls[0][1]["cache_dir"], "/private/cache")
        self.assertEqual(calls[0][1]["allow_patterns"], runtime.EMBEDDING_PATTERNS)
        self.assertIn("onnx/model_quantized.onnx", calls[0][1]["allow_patterns"])
        self.assertIn("onnx/model_quantized.onnx_data", calls[0][1]["allow_patterns"])
        self.assertEqual(calls[1][0], (runtime.MODEL,))
        self.assertEqual(calls[1][1]["cache_dir"], "/private/cache")
        self.assertEqual(calls[1][1]["allow_patterns"], runtime.RERANKER_PATTERNS)
        self.assertIn("onnx/model_int8.onnx", calls[1][1]["allow_patterns"])

    def test_loading_is_offline_and_scores_gte_sigmoid(self):
        with tempfile.TemporaryDirectory() as tmp:
            modules, calls, sessions = self._make_model_env(tmp)
            with patch.dict("sys.modules", modules):
                session, tokenizer = runtime._load_role("rerank", "/cache")
                results = runtime.score_documents(
                    session, tokenizer, "find my preference", ["memory a", "memory b"]
                )
                # A final slow document must not return stale scores after the budget;
                # neither may another document start after it expires.
                for documents in (["memory a"], ["memory a", "memory b"]):
                    with patch.object(runtime.time, "monotonic", side_effect=[0, 0, runtime.INFERENCE_SECONDS + 1]):
                        with self.assertRaises(TimeoutError):
                            runtime.score_documents(session, tokenizer, "find my preference", documents)

            # Results are sorted descending by sigmoid(logit): doc 1 (+2.0) before doc 0 (-2.0).
            self.assertEqual([r["index"] for r in results], [1, 0])
            self.assertAlmostEqual(results[0]["relevance_score"], 1.0 / (1.0 + math.exp(-2.0)), places=6)
            self.assertAlmostEqual(results[1]["relevance_score"], math.exp(-2.0) / (1.0 + math.exp(-2.0)), places=6)

            downloads = [c for c in calls if c[0] == "snapshot_download"]
            self.assertEqual(len(downloads), 1)
            self.assertEqual(downloads[0][1], runtime.MODEL)
            self.assertTrue(downloads[0][2]["local_files_only"])
            self.assertEqual(downloads[0][2]["cache_dir"], "/cache")
            self.assertEqual(downloads[0][2]["allow_patterns"], runtime.RERANKER_PATTERNS)
            self.assertTrue(tokenizer.no_pad)
            self.assertEqual(tokenizer.truncation, {"max_length": runtime.MAX_LENGTH})
            self.assertEqual(len(sessions), 1)
            self.assertFalse(sessions[0].sess_options.enable_cpu_mem_arena)
            self.assertFalse(sessions[0].sess_options.enable_mem_pattern)
            self.assertEqual(sessions[0].sess_options.graph_optimization_level, "basic")
            self.assertEqual(sessions[0].providers, ["CPUExecutionProvider"])

    def test_embed_prefixes_query_and_right_pads(self):
        with tempfile.TemporaryDirectory() as tmp:
            modules, calls, sessions = self._make_model_env(tmp)
            with patch.dict("sys.modules", modules):
                session, tokenizer = runtime._load_role("embed", "/cache")
                self.assertEqual(tokenizer.padding, {
                    "direction": "right",
                    "pad_id": runtime.EMBED_PAD_ID,
                    "pad_token": runtime.EMBED_PAD_TOKEN,
                })
                self.assertEqual(tokenizer.truncation, {"max_length": runtime.MAX_LENGTH})
                self.assertEqual(len(sessions), 1)

                q_vecs = runtime.embed_texts(session, tokenizer, ["find tests"], kind="query")
                self.assertEqual(q_vecs, [[0.6, 0.8]])

                d_vecs = runtime.embed_texts(session, tokenizer, ["doc one", "doc two"], kind="document")
                self.assertEqual(d_vecs, [[0.6, 0.8], [0.6, 0.8]])

            downloads = [c for c in calls if c[0] == "snapshot_download"]
            self.assertEqual(len(downloads), 1)
            self.assertEqual(downloads[0][1], runtime.EMBEDDING_MODEL)
            self.assertTrue(downloads[0][2]["local_files_only"])
            self.assertEqual(downloads[0][2]["allow_patterns"], runtime.EMBEDDING_PATTERNS)
            batches = [c[1] for c in calls if c[0] == "encode_batch"]
            self.assertEqual(batches[0], [runtime.QUERY_INSTRUCTION + "find tests"])
            self.assertEqual(batches[1], ["doc one", "doc two"])

    def test_run_worker_protocol_for_embed_and_rerank(self):
        with tempfile.TemporaryDirectory() as tmp:
            modules, _, _ = self._make_model_env(tmp)
            with patch.dict("sys.modules", modules):
                embed_in = io.StringIO(
                    json.dumps({"op": "embed", "texts": ["hello"], "kind": "query"}) + "\n"
                    + json.dumps({"op": "rerank", "query": "q", "documents": ["d"]}) + "\n"
                )
                embed_out = io.StringIO()
                runtime.run_worker("embed", "/cache", stdin=embed_in, stdout=embed_out)
                lines = [json.loads(l) for l in embed_out.getvalue().splitlines()]
                self.assertEqual(lines[0], {"ready": True})
                self.assertEqual(lines[1], {"ok": True, "embeddings": [[0.6, 0.8]]})
                self.assertFalse(lines[2]["ok"])

                rerank_in = io.StringIO(
                    json.dumps({"op": "rerank", "query": "q", "documents": ["a", "b"]}) + "\n"
                )
                rerank_out = io.StringIO()
                runtime.run_worker("rerank", "/cache", stdin=rerank_in, stdout=rerank_out)
                lines = [json.loads(l) for l in rerank_out.getvalue().splitlines()]
                self.assertEqual(lines[0], {"ready": True})
                self.assertTrue(lines[1]["ok"])
                self.assertEqual([r["index"] for r in lines[1]["results"]], [1, 0])

    def test_runtime_reuses_and_replaces_worker_subprocess_on_switch(self):
        worker_script = (
            "import json, os, sys\n"
            "role = sys.argv[1]\n"
            "pid = os.getpid()\n"
            "print(json.dumps({'ready': True}), flush=True)\n"
            "for line in sys.stdin:\n"
            "    req = json.loads(line)\n"
            "    if req['op'] == 'embed':\n"
            "        print(json.dumps({'ok': True, 'embeddings': [[float(pid), 1.0 if req.get('kind') == 'query' else 0.0] for _ in req['texts']]}), flush=True)\n"
            "    elif req['op'] == 'rerank':\n"
            "        print(json.dumps({'ok': True, 'results': [{'index': i, 'relevance_score': float(pid)} for i in range(len(req['documents']))]}), flush=True)\n"
        )
        rt = runtime.ModelRuntime(
            "/cache",
            worker_argv=lambda role, cache: [sys.executable, "-u", "-c", worker_script, role, cache],
        )
        try:
            self.assertIsNone(rt._proc)
            self.assertIsNone(rt._active)

            # First embed spawns an embed worker.
            v1 = rt.embed(["hello"], kind="query")
            pid1 = int(v1[0][0])
            self.assertEqual(v1[0][1], 1.0)
            self.assertEqual(rt._active, "embed")
            self.assertEqual(rt._proc.pid, pid1)

            # Second embed reuses the warm embed worker.
            v2 = rt.embed(["doc"], kind="document")
            self.assertEqual(int(v2[0][0]), pid1)
            self.assertEqual(v2[0][1], 0.0)

            # Switching to rerank reaps pid1 before spawning pid2.
            r1 = rt.score("q", ["d"])
            pid2 = int(r1[0]["relevance_score"])
            self.assertNotEqual(pid2, pid1)
            self.assertEqual(rt._active, "rerank")
            with self.assertRaises(ProcessLookupError):
                os.kill(pid1, 0)

            # Switching back to embed reaps pid2 before spawning pid3.
            v3 = rt.embed(["again"], kind="document")
            pid3 = int(v3[0][0])
            self.assertNotEqual(pid3, pid2)
            self.assertEqual(rt._active, "embed")
            with self.assertRaises(ProcessLookupError):
                os.kill(pid2, 0)
        finally:
            rt.close()

        self.assertIsNone(rt._proc)
        self.assertIsNone(rt._active)
        with self.assertRaises(ProcessLookupError):
            os.kill(pid3, 0)


if __name__ == "__main__":
    unittest.main()
