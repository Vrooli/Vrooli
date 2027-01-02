import assert from "node:assert/strict";
import { test } from "vitest";

import { DEFAULT_FRAME_APP, nextPhotoIndex, restoreFrameApp, validateFrameImage } from "../../public/frame/frame-model.mjs";

test("last app restores only supported frame views", () => {
  assert.equal(restoreFrameApp("widgets"), "widgets");
  assert.equal(restoreFrameApp("apps"), DEFAULT_FRAME_APP);
  assert.equal(restoreFrameApp("unknown"), DEFAULT_FRAME_APP);
  assert.equal(restoreFrameApp(null), DEFAULT_FRAME_APP);
});

test("photo navigation wraps in both directions and handles empty albums", () => {
  assert.equal(nextPhotoIndex(2, 3, 1), 0);
  assert.equal(nextPhotoIndex(0, 3, -1), 2);
  assert.equal(nextPhotoIndex(99, 0, 1), 0);
});

test("local imports accept safe common image formats and bound file size", () => {
  assert.deepEqual(validateFrameImage({ type: "image/jpeg", size: 1024 }), { ok: true, reason: "accepted" });
  assert.equal(validateFrameImage({ type: "image/svg+xml", size: 50 }).reason, "unsupported_type");
  assert.equal(validateFrameImage({ type: "image/png", size: 0 }).reason, "empty_file");
  assert.equal(validateFrameImage({ type: "image/webp", size: 65 * 1024 * 1024 }).reason, "file_too_large");
});
