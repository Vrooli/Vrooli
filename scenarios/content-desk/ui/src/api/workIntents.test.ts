import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { getMarketingWorkIntentSnapshot } from "./workIntents";

describe("api/workIntents.getMarketingWorkIntentSnapshot", () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);
  });

  afterEach(() => vi.unstubAllGlobals());

  it("reads the authenticated owner projection without caching", async () => {
    fetchSpy.mockResolvedValueOnce(new Response(JSON.stringify({ contract: "marketing.work-intent", version: 1, items: [] }), { status: 200 }));

    const snapshot = await getMarketingWorkIntentSnapshot();

    expect(snapshot.contract).toBe("marketing.work-intent");
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/api\/v1\/marketing\/work-intents$/);
    expect(init).toMatchObject({ cache: "no-store", headers: { Accept: "application/json" } });
  });
});
