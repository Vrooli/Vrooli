// Tests for classifyMicFailure — the shared getUserMedia failure contract.
//
// The historical bug this locks down: every getUserMedia failure was reported
// as "Microphone access denied", which is wrong (and unactionable) for the two
// dominant real-world cases — an insecure context on a phone, and a device held
// by another capture.

import { afterEach, describe, expect, it, vi } from "vitest";
import { classifyMicFailure } from "./types";

/** Swap window.isSecureContext / navigator.mediaDevices for one test, restoring after. */
function withEnv(
  opts: { secure?: boolean; hasMediaDevices?: boolean },
  run: () => void,
): void {
  const origSecure = Object.getOwnPropertyDescriptor(window, "isSecureContext");
  const origMedia = Object.getOwnPropertyDescriptor(navigator, "mediaDevices");
  try {
    Object.defineProperty(window, "isSecureContext", {
      configurable: true,
      value: opts.secure ?? true,
    });
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      value: (opts.hasMediaDevices ?? true)
        ? { getUserMedia: () => Promise.resolve({}) }
        : undefined,
    });
    run();
  } finally {
    if (origSecure) Object.defineProperty(window, "isSecureContext", origSecure);
    if (origMedia) Object.defineProperty(navigator, "mediaDevices", origMedia);
    else Reflect.deleteProperty(navigator as object, "mediaDevices");
  }
}

describe("classifyMicFailure", () => {
  afterEach(() => vi.restoreAllMocks());

  it("flags an insecure context (HTTP on a phone) as an HTTPS problem, not a denial", () => {
    withEnv({ secure: false, hasMediaDevices: true }, () => {
      const failure = classifyMicFailure(new TypeError("mediaDevices undefined"));
      expect(failure).toMatchObject({ code: "microphone_secure_context_required", category: "dependency", retry: false });
      expect(failure.message).toMatch(/HTTPS/i);
      expect(failure.message).not.toMatch(/access denied/i);
    });
  });

  it("flags a missing navigator.mediaDevices (iOS non-secure origin) as an HTTPS problem", () => {
    withEnv({ secure: true, hasMediaDevices: false }, () => {
      const failure = classifyMicFailure(new TypeError("cannot read getUserMedia of undefined"));
      expect(failure.code).toBe("microphone_secure_context_required");
    });
  });

  it("reports a real permission denial as access denied (secure context)", () => {
    withEnv({ secure: true, hasMediaDevices: true }, () => {
      const err = new DOMException("denied", "NotAllowedError");
      expect(classifyMicFailure(err)).toMatchObject({ code: "microphone_permission_denied", category: "authorization", retry: false });
    });
  });

  it("reports a busy device (NotReadableError) as busy/held, not denied", () => {
    withEnv({ secure: true, hasMediaDevices: true }, () => {
      const err = new DOMException("busy", "NotReadableError");
      const failure = classifyMicFailure(err);
      expect(failure).toMatchObject({ code: "microphone_device_busy", category: "dependency", retry: true });
      expect(failure.message).toMatch(/busy|held/i);
    });
  });

  it("reports a missing device (NotFoundError) distinctly", () => {
    withEnv({ secure: true, hasMediaDevices: true }, () => {
      const err = new DOMException("none", "NotFoundError");
      const failure = classifyMicFailure(err);
      expect(failure).toMatchObject({ code: "microphone_device_missing", category: "dependency", retry: false });
      expect(failure.message).toMatch(/no usable microphone/i);
    });
  });

  it("falls back to a generic retry message for unknown DOMExceptions", () => {
    withEnv({ secure: true, hasMediaDevices: true }, () => {
      const err = new DOMException("weird", "SomeNovelError");
      const failure = classifyMicFailure(err);
      expect(failure).toMatchObject({ code: "capture_start_failed", category: "internal", retry: true });
      expect(failure.message).toMatch(/try again/i);
    });
  });
});
