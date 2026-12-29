"""Progress and bounded cold reads for Klein's resident and streamed layers."""

import os
import weakref
from concurrent.futures import ThreadPoolExecutor
from functools import partial


def _mappings():
    # Discover only checkpoints already mapped by the loader. Accelerate replaces
    # CPU tensors with meta tensors, so collect offsets before enabling offload.
    try:
        with open("/proc/self/maps") as source:
            for line in source:
                if line.endswith(".safetensors\n"):
                    addresses, _, offset, _, inode, path = line.rstrip().split(None, 5)
                    start, end = (int(v, 16) for v in addresses.split("-"))
                    yield start, end, int(offset, 16), int(inode), path
    except (OSError, ValueError):
        return


def _ranges(block, mappings):
    # Merge adjacent tensors, never the gaps between nonadjacent layer weights.
    spans = []
    for tensor in block.parameters():
        if tensor.device.type != "cpu" or not tensor.is_contiguous():
            continue
        ptr = tensor.data_ptr()
        size = tensor.numel() * tensor.element_size()
        for start, end, offset, inode, path in mappings:
            if start <= ptr and ptr + size <= end:
                pos = offset + ptr - start
                spans.append((path, inode, pos, pos + size))
                break
    merged: list[tuple[str, int, int, int]] = []
    for path, inode, start, end in sorted(spans):
        if merged and merged[-1][:2] == (path, inode) and merged[-1][3] == start:
            start = merged.pop()[2]
        merged.append((path, inode, start, end))
    return merged


_CHUNK = 4 << 20
_READERS = 4


def _warm(path, inode, start, end):
    # Interleave four read lanes within each large tensor. Each task opens
    # its own descriptor, checks the mapping and holds only one 4 MiB chunk.
    try:
        with open(path, "rb") as source:
            fd = source.fileno()
            if os.fstat(fd).st_ino != inode:
                return
            for pos in range(start, end, _READERS * _CHUNK):
                os.pread(fd, min(_CHUNK, end - pos), pos)
    except OSError:
        pass  # The model loader remains responsible for actual reads.


def _prefetch(pool, spans):
    return [
        pool.submit(_warm, path, inode, offset, end)
        for path, inode, start, end in spans if end - start >= _CHUNK
        for offset in range(start, min(end, start + _READERS * _CHUNK), _CHUNK)
    ]


def _blocks(pipe, encoding):
    if encoding:
        model = getattr(getattr(pipe, "text_encoder", None), "model", None)
        blocks = list(getattr(model, "layers", ()))
    else:
        model = getattr(pipe, "transformer", None)
        blocks = list(getattr(model, "transformer_blocks", ()))
        blocks.extend(getattr(model, "single_transformer_blocks", ()))
    return blocks


def resident(pipe, emit, *, encoding):
    """Overlap a single lookahead with each admitted CUDA transfer.

    The regular .to() pass still places the VAE, shared embeddings and
    remaining small parameters. Already-resident tensors stay in place.
    Never run on a streamed grant or change parameter dtype.
    """
    blocks = _blocks(pipe, encoding)
    if not blocks:
        return
    mappings = list(_mappings())
    name = "encoder-load" if encoding else "denoiser-load"
    with ThreadPoolExecutor(max_workers=_READERS) as pool:
        pending = _prefetch(pool, _ranges(blocks[0], mappings))
        for index, block in enumerate(blocks, 1):
            emit(f"{name} {index}/{len(blocks)}")
            for task in pending:
                task.result()
            if index < len(blocks):
                pending = _prefetch(pool, _ranges(blocks[index], mappings))
            block.to("cuda")


def observe(pipe, emit, *, encoding):
    """Attach to one-shot modules without retaining the pipeline or its tensors."""
    blocks = _blocks(pipe, encoding)
    count = len(blocks)
    if not count:
        return
    pipeline = weakref.ref(pipe)
    mappings = list(_mappings())
    spans = [_ranges(block, mappings) for block in blocks]
    # Start the first block during offload setup. Then stay one block ahead,
    # overlapping file I/O with transfer and compute on the current block.
    # Later sampling passes reuse the same pages without re-reading them.
    pool = ThreadPoolExecutor(max_workers=_READERS)
    pending = _prefetch(pool, spans[0])
    step = 0

    def before(index, module, inputs):
        nonlocal step, pending
        if encoding:
            emit(f"encode-layer {index}/{count}")
        else:
            if index == 1:
                step += 1
            total = getattr(pipeline(), "num_timesteps", None)
            if isinstance(total, int) and step <= total:
                emit(f"sample-layer {step}/{total} {index}/{count}")
        if pending is None:
            return
        for task in pending:
            task.result()
        if index < count:
            pending = _prefetch(pool, spans[index])
        else:
            pending = None
            pool.shutdown()

    for index, block in enumerate(blocks, 1):
        block.register_forward_pre_hook(partial(before, index))
