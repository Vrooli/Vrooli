import type { StreamMessage } from "./streamMessages";
import { PushableAsyncIterable } from "./pushableAsyncIterable";
import type {
  VoiceAudioChunk,
  VoiceStreamConnection,
  VoiceStreamHandlers,
  VoiceStreamStart,
} from "./transport";

export interface VoiceConnectCodec<Request, Response> {
  start(value: VoiceStreamStart): Request;
  audio(value: VoiceAudioChunk): Request;
  end(): Request;
  /** Identifies the successful admission request for this stream. */
  isStart(value: Request): boolean;
  event(value: Response, start: VoiceStreamStart): StreamMessage | null;
}

interface ConnectStreamingClient<Request, Response> {
  transcribeStream(
    requests: AsyncIterable<Request>,
    options?: { signal?: AbortSignal },
  ): AsyncIterable<Response>;
}

const MAX_BUFFERED_AUDIO_BYTES = 2 * 1024 * 1024;

/** Adapts the shared voice contract to a Connect bidirectional streaming RPC. */
export function openConnectVoiceStream<Request, Response>(
  client: ConnectStreamingClient<Request, Response>,
  codec: VoiceConnectCodec<Request, Response>,
  start: VoiceStreamStart,
  handlers: VoiceStreamHandlers,
): VoiceStreamConnection {
  let bufferedAudioBytes = 0;
  let ready = false;
  let requestOpen = true;
  let closed = false;
  let completed = false;
  let startSent = false;
  const abortController = new AbortController();
  const requests = new PushableAsyncIterable<Request>((request) => {
    if (!codec.isStart(request)) bufferedAudioBytes = Math.max(0, bufferedAudioBytes - requestBytes(request));
  });

  const notifyClose = (error?: unknown) => {
    if (closed) return;
    closed = true;
    requestOpen = false;
    handlers.onClose(error);
  };

  const fail = (error: unknown) => {
    if (closed) return;
    requestOpen = false;
    requests.finish();
    abortController.abort();
    notifyClose(error);
  };

  const requestBytes = (request: Request): number => {
    // The Portal codec puts audio bytes on audioChunk requests. Keep this helper
    // structural so the shared package does not depend on generated protobufs.
    const payload = (request as { payload?: { case?: string; value?: { audio?: Uint8Array } } }).payload;
    return payload?.case === "audioChunk" ? payload.value?.audio?.byteLength ?? 0 : 0;
  };

  try {
    const firstRequest = codec.start(start);
    if (!codec.isStart(firstRequest)) throw new Error("voice Connect codec did not create a start request");
    startSent = true;
    requests.push(firstRequest);
    void (async () => {
      try {
        for await (const response of client.transcribeStream(requests, { signal: abortController.signal })) {
          if (closed) return;
          const event = codec.event(response, start);
          if (!ready && event?.type === "status" && event.code === "session_ready") {
            ready = true;
            handlers.onReady();
          }
          if (event) {
            if (event.type === "final") completed = true;
            handlers.onEvent(event);
          }
        }
        notifyClose(completed ? undefined : new Error("voice Connect stream closed before completion"));
      } catch (error) {
        notifyClose(error);
      }
    })();
  } catch (error) {
    queueMicrotask(() => notifyClose(error));
  }

  return {
    isOpen: () => startSent && ready && requestOpen && !closed,
    sendAudio: (chunk: VoiceAudioChunk) => {
      if (!requestOpen || !ready || closed) return;
      const request = codec.audio(chunk);
      const bytes = requestBytes(request);
      if (bufferedAudioBytes + bytes > MAX_BUFFERED_AUDIO_BYTES) {
        fail(new Error("voice Connect transport backpressure limit exceeded"));
        return;
      }
      bufferedAudioBytes += bytes;
      requests.push(request);
    },
    end: () => {
      if (!requestOpen || !ready || closed) return;
      requests.push(codec.end());
      requestOpen = false;
      requests.finish();
    },
    close: () => {
      if (closed) return;
      requestOpen = false;
      requests.finish();
      abortController.abort();
      notifyClose();
    },
  };
}
