"""Run a locally cached Dust model to write a Sand3D 3D asset program.

Usage (with the Python 3.12 torch + transformers runtime):
  python dust_generate.py --model <dir> --image view.png --form parts --out-program program.py --out-receipt receipt.json
  python dust_generate.py --model <dir> --text "A round teapot ..." --form parts --out-program program.py --out-receipt receipt.json

Dust weights are CC-BY-NC-4.0 (non-commercial). The pipeline records the route
license in every asset manifest; use --license-policy commercial to exclude it.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import re
import time
from pathlib import Path


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with open(path, "rb") as stream:
        for block in iter(lambda: stream.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def prepare_view(image_path: Path, out_path: Path) -> dict:
    from PIL import Image

    img = Image.open(image_path).convert("RGBA")
    background = Image.new("RGBA", img.size, (255, 255, 255, 255))
    img = Image.alpha_composite(background, img).convert("RGB")
    width, height = img.size
    area = width * height
    scale = min(1.0, (512.0 * 512.0 / area) ** 0.5) if area > 0 else 1.0
    target_w = max(32, int((width * scale) // 32) * 32)
    target_h = max(32, int((height * scale) // 32) * 32)
    target_w = min(target_w, 512)
    target_h = min(target_h, 512)
    img = img.resize((target_w, target_h), Image.LANCZOS)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    img.save(out_path)
    return {"source": str(image_path), "prepared": str(out_path), "width": target_w, "height": target_h}


def strip_fences(text: str) -> str:
    text = text.strip()
    fenced = re.search(r"```(?:python)?\s*(.*?)```", text, re.S)
    if fenced:
        text = fenced.group(1)
    return text.strip() + "\n"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--model", required=True, help="Local Dust model directory")
    parser.add_argument("--image", action="append", default=[])
    parser.add_argument("--text", default="")
    parser.add_argument("--form", choices=("parts", "flat"), default="parts")
    parser.add_argument("--joints", action="store_true")
    parser.add_argument("--largest-dimension-mm", type=float, default=0)
    parser.add_argument("--max-new-tokens", type=int, default=2048)
    parser.add_argument("--temperature", type=float, default=0.0)
    parser.add_argument("--seed", type=int, default=0)
    parser.add_argument("--out-program", required=True)
    parser.add_argument("--out-receipt", required=True)
    parser.add_argument("--work-dir", default="")
    parser.add_argument("--device-map", default="auto")
    args = parser.parse_args()

    started = time.time()
    receipt = {
        "schema": "vrooli.asset-3d.dust-generation/v1",
        "status": "failed",
        "model": {"path": args.model, "license": "CC-BY-NC-4.0", "license_use": "non-commercial research weights"},
        "form": args.form,
        "joints": bool(args.joints),
        "largest_dimension_mm": args.largest_dimension_mm if args.largest_dimension_mm > 0 else None,
        "temperature": args.temperature,
        "seed": args.seed,
    }
    try:
        if not args.image and not args.text.strip():
            raise ValueError("supply --image and/or --text")
        if args.image and args.text.strip():
            raise ValueError("Dust takes images or text, not both")
        import torch
        from PIL import Image
        from transformers import AutoProcessor, Qwen3_5ForConditionalGeneration

        model_dir = Path(args.model)
        config_path = model_dir / "config.json"
        weights_path = model_dir / "model.safetensors"
        if not config_path.is_file() or not weights_path.is_file():
            raise FileNotFoundError(f"Dust model must be a local directory with config.json and model.safetensors: {model_dir}")
        receipt["model"].update({
            "id": model_dir.name,
            "config_sha256": sha256_file(config_path),
            "weights_bytes": weights_path.stat().st_size,
            "weights_sha256": sha256_file(weights_path),
            "torch": torch.__version__,
            "cuda_available": bool(torch.cuda.is_available()),
        })

        work_dir = Path(args.work_dir) if args.work_dir else Path(args.out_program).parent / ".dust-work"
        work_dir.mkdir(parents=True, exist_ok=True)
        header_obj = {"task": "generate", "lang": "sand3d", "version": "1.x.x", "form": args.form, "joints": bool(args.joints)}
        if args.largest_dimension_mm and args.largest_dimension_mm > 0:
            header_obj["largest_dimension"] = int(round(args.largest_dimension_mm))
        header = json.dumps(header_obj, separators=(",", ":"), ensure_ascii=False)

        processor = AutoProcessor.from_pretrained(str(model_dir), local_files_only=True)
        model = Qwen3_5ForConditionalGeneration.from_pretrained(
            str(model_dir),
            torch_dtype=torch.bfloat16 if torch.cuda.is_available() else torch.float32,
            device_map=args.device_map,
            local_files_only=True,
        )
        model.eval()
        prepared = []
        pil_images = []
        for index, image_path in enumerate(args.image, start=1):
            record = prepare_view(Path(image_path), work_dir / f"view_{index}.png")
            prepared.append(record)
            pil_images.append(Image.open(record["prepared"]).convert("RGB"))
        receipt["views"] = prepared

        if pil_images:
            content = [{"type": "text", "text": header + "\n\n"}]
            for index in range(len(pil_images)):
                content.append({"type": "image", "url": f"file://{prepared[index]['prepared']}"})
                if index < len(pil_images) - 1:
                    content.append({"type": "text", "text": "\n"})
            messages = [
                {"role": "system", "content": "You are a Sandflow 3D model."},
                {"role": "user", "content": content},
            ]
            prompt_text = processor.apply_chat_template(messages, tokenize=False, add_generation_prompt=True)
            inputs = processor(text=prompt_text, images=pil_images, return_tensors="pt")
        else:
            user = header + "\n\n" + args.text.strip()
            messages = [
                {"role": "system", "content": "You are a Sandflow 3D model."},
                {"role": "user", "content": user},
            ]
            prompt_text = processor.apply_chat_template(messages, tokenize=False, add_generation_prompt=True)
            inputs = processor(text=prompt_text, return_tensors="pt")
        inputs = {key: value.to(model.device) if hasattr(value, "to") else value for key, value in inputs.items()}
        receipt["input_tokens"] = int(inputs["input_ids"].shape[-1])
        receipt["prompt_sha256"] = hashlib.sha256(prompt_text.encode("utf-8")).hexdigest()

        generate_started = time.time()
        with torch.no_grad():
            output = model.generate(
                **inputs,
                max_new_tokens=args.max_new_tokens,
                do_sample=args.temperature > 0,
                temperature=args.temperature if args.temperature > 0 else 1.0,
                top_p=0.95 if args.temperature > 0 else 1.0,
            )
        generated = output[0][inputs["input_ids"].shape[-1]:]
        program_raw = processor.decode(generated, skip_special_tokens=True)
        program = strip_fences(program_raw)
        out_program = Path(args.out_program)
        out_program.parent.mkdir(parents=True, exist_ok=True)
        out_program.write_text(program, encoding="utf-8")
        elapsed = time.time() - generate_started
        receipt.update({
            "status": "ok",
            "output_tokens": int(len(generated)),
            "generation_latency_s": round(elapsed, 2),
            "tokens_per_s": round(len(generated) / elapsed, 2) if elapsed > 0 else None,
            "program": str(out_program),
            "program_sha256": hashlib.sha256(program.encode("utf-8")).hexdigest(),
            "program_lines": len(program.splitlines()),
            "latency_s": round(time.time() - started, 2),
            "device_map": args.device_map,
        })
    except Exception as exc:  # noqa: BLE001
        receipt.update({"status": "failed", "error": f"{type(exc).__name__}: {exc}", "latency_s": round(time.time() - started, 2)})
    Path(args.out_receipt).parent.mkdir(parents=True, exist_ok=True)
    Path(args.out_receipt).write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(receipt))
    return 0 if receipt["status"] == "ok" else 1


if __name__ == "__main__":
    raise SystemExit(main())
