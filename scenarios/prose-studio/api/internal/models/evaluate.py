"""Isolated local PEFT evaluator invoked by the admitted Studio worker.

Keep the comparison transport on an ephemeral loopback port. Only the Forge
evaluator receives the process-scoped token. The model cannot use tools.
"""

import contextlib
import hashlib
import hmac
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def verify(pin, root):
    path = Path(pin["path"])
    if path.resolve() != path or not path.is_relative_to(root) or digest(path) != pin["sha256"]:
        raise ValueError("invalid local artifact")
    return path


def readings(result):
    return {case["case_id"]: (case["base_output"], case["candidate_output"])
            for case in result["cases"]}


def check_replay(reference, actual):
    for field in ("job_id", "case_manifest_sha256", "candidate_digest", "base_digest", "grader_revision"):
        if not reference[field] or reference[field] != actual[field]:
            raise ValueError("reviewed evaluation identity changed")
    expected, served = readings(reference), readings(actual)
    if (not expected or len(expected) != len(reference["cases"]) or len(served) != len(actual["cases"])
            or expected != served):
        raise ValueError("served readings differ from the frozen comparison")
    return {"job_id": actual["job_id"], "cases_replayed": len(served),
            "different_pairs": sum(a != b for a, b in served.values()),
            "candidate_digest": actual["candidate_digest"],
            "outputs_sha256": hashlib.sha256(json.dumps(served, sort_keys=True).encode()).hexdigest()}


def evaluate(root, job_id, replay=False):
    os.umask(0o077)
    os.environ.update(HF_HUB_OFFLINE="1", TRANSFORMERS_OFFLINE="1", HF_HUB_DISABLE_TELEMETRY="1")
    os.environ["NO_PROXY"] = os.environ["no_proxy"] = "127.0.0.1"
    token = secrets.token_urlsafe(32)

    def forge(*args):
        command = list(map(str, args))
        # Go flag parsing stops at the first positional argument.
        if args[:2] == ("jobs", "get"):
            command.insert(2, "--json")
        else:
            command.append("--json")
        result = subprocess.run(
            ["resource-model-forge", *command],
            env={**os.environ, "STUDIO_EVAL_TOKEN": token},
            capture_output=True, check=True, timeout=1800,
        )
        return json.loads(result.stdout)

    record = forge("jobs", "get", "--root", root, job_id)
    plan = record["plan"]
    directory = root / "work" / "prose-studio" / job_id
    suite = directory / "suite.json"
    states = ("evaluated", "rejected") if replay else ("exported",)
    if (record["state"] not in states or record["job_id"] != job_id
            or plan["role"] != "prose.private." + job_id or suite.resolve() != suite
            or json.loads((directory / "pinned.json").read_bytes()) != plan):
        raise ValueError("unverified export")
    manifest = forge("evaluation", "suite", "digest", "--file", suite)
    inputs = json.loads(suite.read_bytes())
    if (manifest["case_manifest_sha256"] != plan["evaluation"]["case_manifest_sha256"]
            or not inputs["cases"] or any(c["grader"]["kind"] not in ("slop", "rewrite_v1", "rewrite_v2") for c in inputs["cases"])):
        raise ValueError("unverified evaluation suite")
    rights = plan["dataset_rights"]

    def check_permission():
        if digest(Path(rights["ref"])) != rights["sha256"]:
            raise ValueError("permission changed")

    check_permission()
    base = Path(plan["base"]["source"].removeprefix("file://"))
    adapter = directory / "adapter"
    for pin in plan["base"]["files"]:
        verify(pin, (root / "models").resolve())
    candidate = {}
    for pin in record["result"]["artifact"]["files"]:
        path = verify(pin, adapter)
        candidate[path.name] = pin["sha256"]
    if "adapter_config.json" not in candidate or "adapter_model.safetensors" not in candidate:
        raise ValueError("missing pinned adapter")
    import torch
    import transformers
    from peft import PeftModel

    if not torch.cuda.is_available():
        raise ValueError("CUDA unavailable")
    tokenizer = transformers.AutoTokenizer.from_pretrained(base, local_files_only=True, trust_remote_code=False)
    if not tokenizer.chat_template:
        raise ValueError("unknown conversation template")
    model = transformers.AutoModelForCausalLM.from_pretrained(
        base, local_files_only=True, use_safetensors=True, trust_remote_code=False,
        dtype=torch.bfloat16 if torch.cuda.is_bf16_supported() else torch.float16,
    )
    model = PeftModel.from_pretrained(model, adapter, local_files_only=True).to("cuda").eval()
    failures = []

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_POST(self):
            if self.path != "/v1/chat/completions" or not hmac.compare_digest(
                    self.headers.get("Authorization", ""), "Bearer " + token):
                self.send_error(403)
                return
            try:
                length = int(self.headers["Content-Length"])
                if not 0 < length < 65536:
                    raise ValueError()
                query = json.loads(self.rfile.read(length))
                arm = query["model"]
                if arm not in ("base", "candidate"):
                    raise ValueError()
                check_permission()
                prompt = tokenizer.apply_chat_template(query["messages"], tokenize=False, add_generation_prompt=True)
                encoded = tokenizer(prompt, return_tensors="pt", add_special_tokens=False).to("cuda")
                limit = query.get("max_tokens", 256)
                if limit > 1024 or encoded.input_ids.shape[1] + limit > model.config.max_position_embeddings:
                    raise ValueError()
                with torch.inference_mode(), model.disable_adapter() if arm == "base" else contextlib.nullcontext():
                    generated = model.generate(**encoded, do_sample=False, max_new_tokens=limit,
                                               pad_token_id=tokenizer.eos_token_id)
                text = tokenizer.decode(generated[0][encoded.input_ids.shape[1]:], skip_special_tokens=True)
                if not text.strip():
                    raise ValueError()
                data = json.dumps({"choices": [{"message": {"role": "assistant", "content": text}}]}).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)
            except Exception:
                failures.append(True)
                self.send_error(422)

    # Replay never overwrites recorded evidence or changes a failed gate.
    with tempfile.TemporaryDirectory(dir=directory) as scratch, HTTPServer(("127.0.0.1", 0), Handler) as server:
        result = (Path(scratch) if replay else directory) / "evaluation.json"
        server.timeout = 5
        address = "http://127.0.0.1:" + str(server.server_port)
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            output = forge("evaluation", "run", "--suite", suite, "--job", job_id, "--base-url", address,
                           "--candidate-url", address, "--base-model", "base", "--candidate-model", "candidate",
                           "--base-api-key-env", "STUDIO_EVAL_TOKEN", "--candidate-api-key-env", "STUDIO_EVAL_TOKEN",
                           "--base-digest", plan["steps"][0]["input_sha256"][0],
                           "--candidate-digest", candidate["adapter_model.safetensors"], "--concurrency", 1,
                           "--out", result)
        finally:
            server.shutdown()
            worker.join()
    if failures or len(output["cases"]) != len(inputs["cases"]):
        raise RuntimeError("incomplete evaluation")
    check_permission()
    if replay:
        print(json.dumps(check_replay(record["result"]["evaluation"], output)))
        return
    forge("evaluation", "gate", "--plan", directory / "pinned.json", "--result", result)
    check_permission()
    forge("jobs", "evaluate", "--root", root, "--id", job_id, "--result", result)


if __name__ == "__main__":
    if len(sys.argv) not in (3, 4) or (len(sys.argv) == 4 and sys.argv[3] != "--replay"):
        raise ValueError("expected ROOT JOB [--replay]")
    evaluate(Path(sys.argv[1]), sys.argv[2], len(sys.argv) == 4)
