// @ts-check
import { digestAudioBlob } from "./streamIdentity";

self.addEventListener("message", /** @param {MessageEvent<Blob>} event */ ({ data }) => {
  void digestAudioBlob(data).then(
    digest => self.postMessage(digest),
    () => self.postMessage(null),
  );
}, { once: true });
