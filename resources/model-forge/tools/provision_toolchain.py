#!/usr/bin/env python3
"""Provision Model Forge's isolated, digest-checked engine toolchain."""

from __future__ import annotations

import hashlib
import os
import shlex
import subprocess
import sys
from pathlib import Path


TOOLS = (
    ("peft-trainer", "peft_train.py", "MODEL_FORGE_PEFT_TRAINER"),
    ("audio-ctc-lora-trainer", "audio_ctc_lora_train.py", "MODEL_FORGE_AUDIO_CTC_TRAINER"),
    ("image-lora-trainer", "image_lora_train.py", "MODEL_FORGE_IMAGE_LORA_TRAINER"),
    ("heretic", "abliterate.py", "MODEL_FORGE_HERETIC"),
    ("merge-tool", "merge_adapter.py", "MODEL_FORGE_MERGE_TOOL"),
    ("eval-chat", "eval_chat_server.py", "MODEL_FORGE_EVAL_CHAT"),
    ("verify-gguf", "verify_gguf_export.py", "MODEL_FORGE_VERIFY_GGUF"),
)


def run(*args: str) -> None:
    subprocess.run(args, check=True)


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def write_wrapper(toolchain_dir: Path, name: str, script: Path) -> None:
    python = toolchain_dir / "bin" / "python"
    wrapper = toolchain_dir / "bin" / name
    expected = sha256(script)
    wrapper.write_text(
        "#!/usr/bin/env python3\n"
        "import hashlib, os, sys\n"
        f"script = {str(script)!r}\n"
        f"expected = {expected!r}\n"
        "digest = hashlib.sha256()\n"
        "with open(script, 'rb') as source:\n"
        "    for chunk in iter(lambda: source.read(1024 * 1024), b''):\n"
        "        digest.update(chunk)\n"
        "actual = digest.hexdigest()\n"
        "if actual != expected:\n"
        "    message = (\n"
        f"        {name!r} + ': tool script drift: ' + script +\n"
        "        ' changed (expected ' + expected + ', got ' + actual +\n"
        "        '); re-run tools/provision_toolchain.py and re-pin the plan'\n"
        "    )\n"
        "    print(message, file=sys.stderr)\n"
        "    raise SystemExit(3)\n"
        f"python = {str(python)!r}\n"
        "os.execv(python, [python, script, *sys.argv[1:]])\n",
        encoding="utf-8",
    )
    wrapper.chmod(0o755)


def export(name: str, value: str) -> None:
    print(f"export {name}={shlex.quote(value)}")


def main() -> int:
    here = Path(__file__).resolve().parent
    lock = here / "toolchain.lock"
    if not lock.is_file():
        print(f"toolchain.lock is missing next to {__file__}", file=sys.stderr)
        return 1

    data_root = Path(
        os.environ.get(
            "RESOURCE_DATA_DIR",
            str(Path.home() / ".local/share/vrooli/resources/model-forge"),
        )
    )
    toolchain_dir = Path(
        os.environ.get("MODEL_FORGE_TOOLCHAIN_DIR", str(data_root / "toolchain/venv"))
    )
    system_python = os.environ.get("MODEL_FORGE_SYSTEM_PYTHON", "python3")
    venv_python = toolchain_dir / "bin" / "python"

    if not venv_python.is_file():
        toolchain_dir.parent.mkdir(parents=True, exist_ok=True)
        virtualenv = subprocess.run(
            [system_python, "-m", "virtualenv", "--version"],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            check=False,
        )
        module = "virtualenv" if virtualenv.returncode == 0 else "venv"
        run(system_python, "-m", module, "--system-site-packages", str(toolchain_dir))

    run(
        str(venv_python), "-m", "pip", "install", "--quiet",
        "--disable-pip-version-check", "-r", str(lock),
    )
    run(
        str(venv_python),
        "-c",
        "import torch,transformers,peft,bitsandbytes,datasets,diffusers;"
        "print('torch',torch.__version__,'cuda',torch.cuda.is_available(),"
        "'transformers',transformers.__version__,'peft',peft.__version__,"
        "'bitsandbytes',bitsandbytes.__version__,'datasets',datasets.__version__,"
        "'diffusers',diffusers.__version__)",
    )

    for name, script_name, _ in TOOLS:
        write_wrapper(toolchain_dir, name, here / script_name)

    converter = Path(
        os.environ.get(
            "MODEL_FORGE_GGUF_CONVERTER",
            str(data_root / "toolchain/llama.cpp-b12224/convert_hf_to_gguf.py"),
        )
    )
    quantizer = Path(
        os.environ.get(
            "MODEL_FORGE_LLAMA_QUANTIZE",
            str(data_root / "toolchain/llama.cpp-b12224/build/bin/llama-quantize"),
        )
    )

    print(f"model-forge toolchain ready: {toolchain_dir}\n")
    env_lines: list[str] = []
    for name, _, variable in TOOLS:
        value = str(toolchain_dir / "bin" / name)
        env_lines.append(f"{variable}={value}")
        export(variable, value)
    if converter.is_file():
        env_lines.append(f"MODEL_FORGE_GGUF_CONVERTER={converter}")
        export("MODEL_FORGE_GGUF_CONVERTER", str(converter))
    else:
        print(
            f"# GGUF converter not found at {converter}; export "
            "MODEL_FORGE_GGUF_CONVERTER before an export",
            file=sys.stderr,
        )
    if quantizer.is_file() and os.access(quantizer, os.X_OK):
        env_lines.append(f"MODEL_FORGE_LLAMA_QUANTIZE={quantizer}")
        export("MODEL_FORGE_LLAMA_QUANTIZE", str(quantizer))
    else:
        print(
            f"# llama-quantize not built at {quantizer}; quantized GGUF export "
            "is unavailable until it is built",
            file=sys.stderr,
        )
    env_file = data_root / "toolchain" / "toolchain.env"
    env_file.parent.mkdir(parents=True, exist_ok=True)
    env_file.write_text("\n".join(env_lines) + "\n", encoding="utf-8")
    env_file.chmod(0o600)
    print(f"toolchain env: {env_file}")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except subprocess.CalledProcessError as error:
        raise SystemExit(error.returncode) from error
