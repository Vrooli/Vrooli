import { afterEach, describe, expect, it, vi } from "vitest";
import { reviewVerificationHost } from "./capacity";

const endpoint = vi.hoisted(() => ({ base: "" }));
vi.mock("./api", () => ({
  get API_BASE() {
    return endpoint.base;
  },
}));

describe("Verification host desktop session", () => {
  afterEach(() => vi.unstubAllGlobals());

  it.each([
    "https://other.invalid/api/v1",
    "http://127.0.0.1:42345/api/v1",
    window.location.origin + "/apps/other/proxy/api/v1",
  ])("withholds the instance ID and session from %s", async (base) => {
    endpoint.base = base;
    const request = vi.fn();
    const getLocalSessionToken = vi.fn();
    vi.stubGlobal("fetch", request);
    vi.stubGlobal("desktop", { auth: { getLocalSessionToken } });
    const result = await reviewVerificationHost("42", new AbortController().signal);
    expect(result.title).toBe("Desktop session required");
    expect(getLocalSessionToken).not.toHaveBeenCalled();
    expect(request).not.toHaveBeenCalled();
  });

  it("confines the session to the exact read and refuses redirects", async () => {
    endpoint.base = window.location.origin + "/api/v1";
    const request = vi.fn().mockRejectedValue(new TypeError("redirect"));
    const getLocalSessionToken = vi.fn().mockResolvedValue("test-proof");
    vi.stubGlobal("fetch", request);
    vi.stubGlobal("desktop", { auth: { getLocalSessionToken } });
    await expect(
      reviewVerificationHost("42", new AbortController().signal),
    ).rejects.toThrow("redirect");
    expect(request).toHaveBeenCalledOnce();
    expect(request).toHaveBeenCalledWith(
      endpoint.base + "/preflight/capacity?offer_id=website-verification&instance_id=42",
      expect.objectContaining({
        cache: "no-store",
        redirect: "error",
        credentials: "omit",
        headers: { "X-Vrooli-Local-Session": "test-proof" },
      }),
    );
  });

  it("sends nothing after the operator changes targets during the session read", async () => {
    endpoint.base = window.location.origin + "/api/v1";
    const request = vi.fn();
    const read = new AbortController();
    const getLocalSessionToken = vi.fn().mockResolvedValue("test-proof");
    vi.stubGlobal("fetch", request);
    vi.stubGlobal("desktop", { auth: { getLocalSessionToken } });
    const result = reviewVerificationHost("42", read.signal);
    read.abort();
    await expect(result).rejects.toMatchObject({ name: "AbortError" });
    expect(getLocalSessionToken).toHaveBeenCalledOnce();
    expect(request).not.toHaveBeenCalled();
  });
});
