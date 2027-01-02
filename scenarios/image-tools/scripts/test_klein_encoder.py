"""CPU parity check for the provisioned image-tools Python environment."""

import gc
import sys
import weakref
import unittest
from pathlib import Path


class KleinEncoderTest(unittest.TestCase):
    def test_intermediate_states_match_unmodified_qwen(self):
        try:
            import torch
            from diffusers import Flux2KleinPipeline
            from transformers import Qwen3Config, Qwen3ForCausalLM
        except ImportError:
            self.skipTest("requires the image-tools diffusion environment")

        sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "api/internal/sidecar/py"))
        try:
            from image_tools_sidecar import _stream_layers
            from image_tools_sidecar._diffusers import _trim_klein_encoder
        finally:
            sys.path.pop(0)

        # Keep the real depth, residuals and final norm, with tiny random
        # weights. No checkpoint, tokenizer, network access or GPU required.
        config = Qwen3Config(num_hidden_layers=36, hidden_size=64, vocab_size=1024,
                             intermediate_size=128, num_attention_heads=4, num_key_value_heads=2, head_dim=16)
        with torch.no_grad(), torch.random.fork_rng(devices=[]):
            torch.random.default_generator.manual_seed(2)
            encoder = Qwen3ForCausalLM(config).eval()
            class Pipe:
                encode_prompt = Flux2KleinPipeline.encode_prompt

            pipe = Pipe()
            pipe.text_encoder = encoder
            ids = torch.randint(0, config.vocab_size, (2, 32))
            mask = torch.ones_like(ids)
            mask[0, 15:] = 0

            def features():
                out = encoder(input_ids=ids, attention_mask=mask, use_cache=False, output_hidden_states=True)
                return torch.stack([out.hidden_states[i] for i in (9, 18, 27)])

            expected = features()
            _trim_klein_encoder(pipe, torch)
            self.assertEqual(len(encoder.model.layers), 27)
            events = []
            _stream_layers.observe(pipe, events.append, encoding=True)
            torch.testing.assert_close(features(), expected, rtol=0, atol=0)
            self.assertEqual(len(events), 27)

            model_ref = weakref.ref(encoder)
            weight_ref = weakref.ref(next(encoder.parameters()))
            del encoder, pipe
            gc.collect()
            self.assertIsNone(model_ref())
            self.assertIsNone(weight_ref())


if __name__ == "__main__":
    unittest.main()
