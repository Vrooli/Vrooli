import { createLogoLayers } from "./logo-layer-core.js";

const { split } = createLogoLayers();
self.onmessage = ({ data: { id, bitmap, options } }) => {
  try {
    const result = split(bitmap, options);
    self.postMessage({ id, result }, [result.rgba.buffer, result.labels.buffer]);
  } catch (error) {
    self.postMessage({ id, error: error.message });
  } finally {
    bitmap.close();
  }
};
