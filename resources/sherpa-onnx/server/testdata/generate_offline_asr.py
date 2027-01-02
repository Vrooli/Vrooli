"""Generate the synthetic CTC and TDT ONNX fixtures without dependencies."""

import pathlib, struct

def varint(value):
    out = bytearray()
    while value > 127:
        out.append(128 | (value & 127))
        value >>= 7
    out.append(value)
    return bytes(out)

def field(number, value):
    if isinstance(value, int):
        return varint(number << 3) + varint(value)
    if isinstance(value, str):
        value = value.encode()
    return varint((number << 3) | 2) + varint(len(value)) + value

def value_info(name, dtype, dims):
    shape = b"".join(field(1, field(1 if isinstance(dim, int) else 2, dim)) for dim in dims)
    return field(1, name) + field(2, field(1, field(1, dtype) + field(2, shape)))

steps = 128
tensor = b"".join(field(1, dim) for dim in (1, steps, 2))
tensor += field(2, 1) + field(8, "logits") + field(9, struct.pack("<ff", -1, 0) * steps)
graph = field(2, "synthetic_blank_ctc") + field(5, tensor)
graph += field(11, value_info("features", 1, (1, 80, "frames")))
graph += field(11, value_info("lengths", 7, (1,)))
graph += field(12, value_info("logits", 1, (1, steps, 2)))
model = field(1, 8) + field(7, graph) + field(8, field(2, 13))
for key, value in (("vocab_size", "2"), ("subsampling_factor", "1"), ("normalize_type", "")):
    model += field(14, field(1, key) + field(2, value))
root = pathlib.Path(__file__).resolve().parent
directory = root / "offline-ctc"
directory.mkdir(exist_ok=True)
(directory / "model.int8.onnx").write_bytes(model)
(directory / "tokens.txt").write_text("a 0\n<blk> 1\n")


def graph(name, inputs, outputs, metadata=()):
    body = field(2, name)
    for value, dtype, dims, content in outputs:
        tensor = b"".join(field(1, dim) for dim in dims)
        tensor += field(2, dtype) + field(8, value) + field(9, content)
        body += field(5, tensor)
    body += b"".join(field(11, value_info(*info)) for info in inputs)
    body += b"".join(field(12, value_info(*info[:3])) for info in outputs)
    model = field(1, 8) + field(7, body) + field(8, field(2, 13))
    return model + b"".join(field(14, field(1,key) + field(2,value)) for key,value in metadata)

root = root / "offline-tdt"
root.mkdir(exist_ok=True)
zero = struct.pack("<f",0)
one = struct.pack("<q",1)
(root/"encoder.int8.onnx").write_bytes(graph("fixture_encoder",
    [("features",1,(1,128,"frames")),("lengths",7,(1,))],
    [("encoded",1,(1,1,1),zero),("encoded_lengths",7,(1,),one)],
    [("vocab_size","1"),("subsampling_factor","8"),("normalize_type",""),
     ("pred_rnn_layers","1"),("pred_hidden","1"),("feat_dim","128"),("url","synthetic-tdt")]))
(root/"decoder.int8.onnx").write_bytes(graph("fixture_decoder",
    [("targets",6,(1,1)),("lengths",6,(1,)),("state0",1,(1,1,1)),("state1",1,(1,1,1))],
    [("decoded",1,(1,1,1),zero),("decoded_lengths",7,(1,),one),
     ("state0_out",1,(1,1,1),zero),("state1_out",1,(1,1,1),zero)]))
for filename, token_logits in (
    ("joiner.int8.onnx", (-1, 0)),
    ("emit-token.onnx", (0, -1)),
):
    (root / filename).write_bytes(graph(
        "fixture_joiner",
        [("encoded", 1, (1, 1, 1)), ("decoded", 1, (1, 1, 1))],
        [("logits", 1, (1, 1, 1, 4), struct.pack("<ffff", *token_logits, -1, 0))],
    ))
(root/"tokens.txt").write_text("a 0\n<blk> 1\n")
