import { digestAudioBlob } from "./streamIdentity";

self.addEventListener("message", ({ data }: MessageEvent<Blob>) => {
  void digestAudioBlob(data).then(
    digest => self.postMessage(digest),
    () => self.postMessage(null),
  );
}, { once: true });
