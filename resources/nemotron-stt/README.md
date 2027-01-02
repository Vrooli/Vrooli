# Nemotron STT

Nemotron STT serves the pinned NVIDIA Nemotron 3.5 ASR 0.6B Q8_0 and Nemotron 3 Diarization Q8_0 weights through NeMo-Speech.cpp 0.3.0. Vrooli acquires the published runtime and both models at immutable revisions, verifies all digests, and stages the models before launch. The optional diarization capability supports transcript word labels and standalone speaker-turn segmentation.

```bash
vrooli resource start nemotron-stt --no-reclaim
vrooli resource status nemotron-stt --no-fast
vrooli resource acceleration explain nemotron-stt
vrooli resource logs nemotron-stt
```

The loopback endpoint is exported to dependent scenarios as `NEMOTRON_STT_URL`. The default is `http://127.0.0.1:8096`. Realtime PCM16 uses `/v1/audio/transcriptions/realtime`, and complete audio uses `POST /v1/audio/transcriptions`. Readiness checks the warmed ASR engine, its exact streaming model identity (`nemotron-3.5-asr-streaming-0.6b`), and the advertised speaker-diarization capability.

The runtime is qualified on Linux x86-64. Placement prefers Vulkan and can use CPU when the GPU is unavailable or the no-reclaim capacity broker refuses GPU placement. The activity edge holds the capacity claim active across both a complete-audio request and a realtime connection. Startup keeps model warmup and disables ASR dynamic batching, which stalls warmup on the qualified Vulkan release.

The first start downloads about 827 MiB, including the runtime and both model artifacts. The combined ASR and diarization data files are 848,560,480 bytes; their reserved fresh-install peak is 1,079,393,521 bytes including bounded runtime and staging overhead. Subsequent starts reuse the verified artifacts. Diarization labels speaker turns and transcript words; it does not isolate a voice, denoise audio, or improve ASR recognition. Quiet, whispered, distorted, and noisy-public audio still require separate product-path quality qualification. See the upstream release and model cards for licensing and runtime documentation. [NeMo-Speech.cpp 0.3.0](https://github.com/NVIDIA/NeMo-Speech.cpp/releases/tag/v0.3.0) · [ASR model card](https://huggingface.co/nvidia/nemotron-3.5-asr-streaming-0.6b/tree/1c8deaecc64b91f034d73e08dd8b64625eb3395d) · [Diarization model card](https://huggingface.co/nvidia/Nemotron-3-Diarization/tree/52a432672732425e4c19765b9fec9b5810e6f4ba)
