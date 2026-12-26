"""Length-framed PNG transport shared by streaming image workers."""

import io
import struct

MAX_INPUT_PIXELS = 16_000_000

MAX_PACKET_BYTES = 16 << 20


def read_clip_packets(Image, stream):
    """Read length-prefixed PNG frames from the local video worker."""
    while header := stream.read(4):
        if len(header) != 4:
            raise ValueError("truncated clip frame length")
        size, = struct.unpack(">I", header)
        if not 0 < size <= MAX_PACKET_BYTES:
            raise ValueError("invalid clip frame length")
        data = stream.read(size)
        if len(data) != size:
            raise ValueError("truncated clip frame")
        with Image.open(io.BytesIO(data), formats=["PNG"]) as frame:
            if frame.width * frame.height > MAX_INPUT_PIXELS:
                raise ValueError("clip frame exceeds the pixel limit")
            yield frame.convert("RGB")


def write_clip_packets(frames, stream):
    for frame in frames:
        buffer = io.BytesIO()
        frame.save(buffer, "PNG", compress_level=1)
        with buffer.getbuffer() as payload:
            if len(payload) > MAX_PACKET_BYTES:
                raise ValueError("encoded clip frame exceeds the byte limit")
            stream.write(struct.pack(">I", len(payload)))
            stream.write(payload)
        stream.flush()
