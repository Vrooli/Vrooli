# Nemotron STT

Nemotron STT serves the pinned NVIDIA Nemotron 3.5 ASR 0.6B Q8_0 weights through NeMo-Speech.cpp 0.3.0. Vrooli acquires the published runtime and the model at an immutable revision, verifies both digests, and stages the model before launch.

```bash
vrooli resource start nemotron-stt --no-reclaim
vrooli resource status nemotron-stt --no-fast
vrooli resource acceleration explain nemotron-stt
vrooli resource logs nemotron-stt
```

The loopback endpoint is exported to dependent scenarios as `NEMOTRON_STT_URL`. The default is `http://127.0.0.1:8096`. Realtime PCM16 uses `/v1/audio/transcriptions/realtime`, and complete audio uses `POST /v1/audio/transcriptions`. Readiness checks the warmed ASR engine and its exact streaming model identity, `nemotron-3.5-asr-streaming-0.6b`.

The runtime is qualified on Linux x86-64. Placement prefers Vulkan and can use CPU when the GPU is unavailable or the no-reclaim capacity broker refuses GPU placement. The activity edge holds the capacity claim active across both a complete-audio request and a realtime connection. Startup keeps model warmup and disables ASR dynamic batching, which stalls warmup on the qualified Vulkan release.

The first start downloads about 725 MiB. Subsequent starts reuse the verified artifacts. See the upstream release and model card for licensing and runtime documentation. [NeMo-Speech.cpp 0.3.0](https://github.com/NVIDIA/NeMo-Speech.cpp/releases/tag/v0.3.0) · [Pinned model card](https://huggingface.co/nvidia/nemotron-3.5-asr-streaming-0.6b/tree/1c8deaecc64b91f034d73e08dd8b64625eb3395d)
