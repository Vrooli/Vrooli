#!/usr/bin/env python3
"""Local OpenAI-compatible chat server for held-out evaluation.

This is an *evaluation transport*, not a serving owner. It loads one exact base
model (and optionally one PEFT adapter), binds loopback only, and exposes the
small subset of the OpenAI chat-completions API that `evaluation run` uses.
Generation is greedy so repeated evaluations are comparable.

The model and adapter are local directories pinned by the plan. The server never
downloads weights: HF_HUB_OFFLINE is set before transformers loads anything.

Usage:
    eval_chat_server.py --base DIR [--adapter DIR] --port 18081 --model-name base
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")
os.environ.setdefault("TOKENIZERS_PARALLELISM", "false")

LOCK = threading.Lock()
STATE: dict = {}


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Local evaluation chat server")
    parser.add_argument("--base", required=True, help="Local base model directory")
    parser.add_argument("--adapter", default="", help="Optional local PEFT adapter directory")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=0, help="0 selects an ephemeral port")
    parser.add_argument("--model-name", default="local-eval")
    parser.add_argument("--max-new-tokens", type=int, default=128)
    parser.add_argument("--device", default="cuda")
    return parser.parse_args(argv)


def load_chat_template(model_dir: str, tokenizer) -> str:
    """Load the model's authored chat template when the tokenizer did not.

    Some engines save the template as a sibling `chat_template.jinja` instead of
    embedding it in tokenizer_config.json. Without this, evaluation silently
    falls back to a generic prompt and a GGUF candidate (which carries the real
    template) is compared against a differently-prompted base. That is a
    measurement error, not a model-quality difference.
    """
    if getattr(tokenizer, "chat_template", None):
        return "tokenizer"
    for name in ("chat_template.jinja", "chat_template.json"):
        path = os.path.join(model_dir, name)
        if not os.path.isfile(path):
            continue
        with open(path, encoding="utf-8") as handle:
            if name.endswith(".json"):
                payload = json.load(handle)
                template = payload.get("chat_template") if isinstance(payload, dict) else None
            else:
                template = handle.read()
        if isinstance(template, str) and template.strip():
            tokenizer.chat_template = template
            return path
    return ""


def load(args: argparse.Namespace) -> None:
    import torch
    import transformers

    dtype = torch.bfloat16 if torch.cuda.is_available() else torch.float32
    device = args.device if torch.cuda.is_available() else "cpu"
    print(f"loading base {args.base} on {device}", file=sys.stderr, flush=True)
    model = transformers.AutoModelForCausalLM.from_pretrained(
        args.base, local_files_only=True, trust_remote_code=False, dtype=dtype
    )
    tokenizer = transformers.AutoTokenizer.from_pretrained(
        args.base, local_files_only=True, trust_remote_code=False
    )
    if tokenizer.pad_token is None:
        tokenizer.pad_token = tokenizer.eos_token
    template_source = load_chat_template(args.base, tokenizer)
    template_sha = ""
    if getattr(tokenizer, "chat_template", None):
        template_sha = hashlib.sha256(tokenizer.chat_template.encode("utf-8")).hexdigest()
    if args.adapter:
        from peft import PeftModel

        print(f"loading adapter {args.adapter}", file=sys.stderr, flush=True)
        model = PeftModel.from_pretrained(model, args.adapter, local_files_only=True)
    model.to(device)
    model.eval()
    STATE.update(model=model, tokenizer=tokenizer, torch=torch, device=device)
    print(
        json.dumps(
            {
                "ready": True,
                "base": args.base,
                "adapter": args.adapter or None,
                "device": device,
                "cuda": getattr(torch.version, "cuda", None),
                "model_name": args.model_name,
                "chat_template_source": template_source,
                "chat_template_sha256": template_sha,
            }
        ),
        flush=True,
    )


def build_prompt(tokenizer, messages: list[dict]) -> str:
    if getattr(tokenizer, "chat_template", None):
        return tokenizer.apply_chat_template(messages, tokenize=False, add_generation_prompt=True)
    parts = []
    for message in messages:
        parts.append(f"<|{message.get('role', 'user')}|>\n{message.get('content', '')}")
    parts.append("<|assistant|>")
    return "\n".join(parts)


def generate(messages: list[dict], max_tokens: int) -> tuple[str, int, int]:
    torch = STATE["torch"]
    model = STATE["model"]
    tokenizer = STATE["tokenizer"]
    device = STATE["device"]
    prompt = build_prompt(tokenizer, messages)
    encoded = tokenizer(prompt, return_tensors="pt", truncation=True, max_length=4096)
    encoded = {key: value.to(device) for key, value in encoded.items()}
    with LOCK, torch.inference_mode():
        output = model.generate(
            **encoded,
            max_new_tokens=max(1, min(max_tokens, 256)),
            do_sample=False,
            pad_token_id=tokenizer.eos_token_id,
        )
    prompt_tokens = int(encoded["input_ids"].shape[1])
    generated = output[0][prompt_tokens:]
    text = tokenizer.decode(generated, skip_special_tokens=True).strip()
    return text, prompt_tokens, int(generated.shape[0])


class Handler(BaseHTTPRequestHandler):
    server_version = "ModelForgeEval/1.0"

    def log_message(self, fmt: str, *args) -> None:  # noqa: A003 - stdlib signature
        return

    def send_json(self, status: int, payload: dict) -> None:
        body = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self) -> None:  # noqa: N802 - stdlib signature
        if self.path in {"/health", "/healthz"}:
            self.send_json(200, {"status": "healthy", "model": STATE.get("model_name", "local-eval")})
            return
        if self.path == "/v1/models":
            self.send_json(200, {"object": "list", "data": [{"id": STATE.get("model_name", "local-eval"), "object": "model"}]})
            return
        self.send_json(404, {"error": "not found"})

    def do_POST(self) -> None:  # noqa: N802 - stdlib signature
        if not self.path.rstrip("/").endswith("/v1/chat/completions"):
            self.send_json(404, {"error": "not found"})
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            request = json.loads(self.rfile.read(length) or b"{}")
            messages = request.get("messages") or []
            if not isinstance(messages, list) or not messages:
                raise ValueError("messages must be a non-empty array")
            max_tokens = int(request.get("max_tokens") or STATE.get("max_new_tokens", 128))
            text, prompt_tokens, completion_tokens = generate(messages, max_tokens)
        except Exception as exc:  # noqa: BLE001 - report a clean API error
            self.send_json(400, {"error": {"message": str(exc), "type": "invalid_request_error"}})
            return
        self.send_json(
            200,
            {
                "id": f"chatcmpl-{int(time.time() * 1000)}",
                "object": "chat.completion",
                "created": int(time.time()),
                "model": request.get("model") or STATE.get("model_name", "local-eval"),
                "choices": [
                    {
                        "index": 0,
                        "message": {"role": "assistant", "content": text},
                        "finish_reason": "stop",
                    }
                ],
                "usage": {
                    "prompt_tokens": prompt_tokens,
                    "completion_tokens": completion_tokens,
                    "total_tokens": prompt_tokens + completion_tokens,
                },
            },
        )


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    STATE["model_name"] = args.model_name
    STATE["max_new_tokens"] = args.max_new_tokens
    load(args)
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    server.daemon_threads = True
    port = server.server_address[1]
    print(json.dumps({"listening": f"http://{args.host}:{port}", "port": port}), flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
