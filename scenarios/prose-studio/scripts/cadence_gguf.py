"""Expose separate tensor views for Ollama 0.30.10. Only for the pinned GGUF.

llama.cpp conversion/qwen.py merges QKV + gate and beta + alpha by
concatenating rows. The older loader expects individual descriptors.
Keep the original quantized data intact and split only the index.
"""
from pathlib import Path
import shutil
import struct


def split_index(src, dst):
    header = src.read(12 * 1024 * 1024)
    if struct.unpack_from("<4sIQQ", header) != (b"GGUF", 3, 379, 47):
        raise ValueError("Unexpected Cadence GGUF revision")
    offset = header.index(struct.pack("<Q", 13) + b"output.weight")
    result = bytearray(header[:offset])
    added = 0
    for _ in range(379):
        start = offset
        size, = struct.unpack_from("<Q", header, offset)
        offset += 8
        name = header[offset:offset + size]
        offset += size
        dims, = struct.unpack_from("<I", header, offset)
        offset += 16 + 8 * dims
        if name.endswith(b".ssm_beta_alpha.weight"):
            parts = [(b"ssm_beta", 32), (b"ssm_alpha", 32)]
        elif name.endswith(b".attn_qkv_gate.weight"):
            parts = [(b"attn_qkv", 8192), (b"attn_gate", 4096)]
        else:
            result.extend(header[start:offset])
            continue
        ndim, cols, rows, dtype, pos = struct.unpack_from("<IQQIQ", header, offset - 32)
        if (ndim, cols, rows) != (2, 4096, sum(n for _, n in parts)):
            raise ValueError(name)
        # F32, F16, Q8_0, Q4_K, Q5_K and Q6_K bytes per 4096-element row.
        stride = {0: 16384, 1: 8192, 8: 4352, 12: 2304, 13: 2816, 14: 3360}[dtype]
        for suffix, count in parts:
            key = name.rsplit(b".", 2)[0] + b"." + suffix + b".weight"
            result.extend(struct.pack("<Q", len(key)) + key)
            result.extend(struct.pack("<IQQIQ", ndim, cols, count, dtype, pos))
            pos += stride * count
        added += 1
    if added != 48:
        raise ValueError("Unexpected fused tensor count")
    struct.pack_into("<Q", result, 8, 379 + added)
    dst.write(result)
    dst.write(bytes(-len(result) % 32))
    src.seek(offset + (-offset % 32))
    shutil.copyfileobj(src, dst, 8 * 1024 * 1024)


if __name__ == "__main__":
    with Path("cadence.gguf").open("rb") as source, Path("cadence-split.gguf").open("wb") as target:
        split_index(source, target)
