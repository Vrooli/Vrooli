import { expect, vi } from "vitest";

/** The mic owner logs a synchronous warning on an unexpected loss of input. */
export function endMicrophoneTrack(track: EventTarget, owner: string) {
  const warning = vi.spyOn(console, "warn").mockImplementation(() => {});
  try {
    track.dispatchEvent(new Event("ended"));
    expect(warning).toHaveBeenCalledExactlyOnceWith(
      "[mic] track ended owner=%s id=%s", owner, expect.stringMatching(new RegExp("^mic-" + owner + "-")),
    );
  } finally {
    warning.mockRestore();
  }
}
