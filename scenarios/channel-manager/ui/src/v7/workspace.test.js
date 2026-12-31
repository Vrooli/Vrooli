import { describe, it, expect, vi } from "vitest";
import { writer } from "./workspace";
import { request } from "./request";
import { campaignView, mergeCampaign, switchCampaign } from "./campaigns";
vi.mock("./request", () => ({ request: vi.fn() }));

describe("CHANMGR-P0-029 workspace durability", () => {
  it("commits approval before the receipt, using the returned revision", async () => {
    const queue = writer(0, vi.fn());
    request
      .mockResolvedValueOnce({ revision: 1 })
      .mockResolvedValueOnce({ revision: 2 });
    const finished = queue.push({ status: "Scheduled" });
    queue.push({ status: "Published" });
    expect(queue.dirty()).toBe(true);
    await finished;
    expect(
      request.mock.calls.map(([, options]) => JSON.parse(options.body)),
    ).toEqual([
      { revision: 0, state: { status: "Scheduled" } },
      { revision: 1, state: { status: "Published" } },
    ]);
    expect(queue.dirty()).toBe(false);
  });
  it("keeps pending data on conflict and stops writing", async () => {
    request.mockClear();
    const report = vi.fn(),
      queue = writer(4, report);
    request.mockRejectedValueOnce({ status: 409 });
    await queue.push({ text: "mine" });
    await queue.push({ text: "latest" });
    expect(request).toHaveBeenCalledTimes(1);
    expect(queue.latest().text).toBe("latest");
    expect(report).toHaveBeenLastCalledWith({ error: { status: 409 } });
  });
  it("retains history, conversations and observations through a campaign switch", () => {
    const data = {
      name: "One",
      posts: [{ id: 2 }],
      msgs: [{ from: 2 }],
      checks: [{ id: 2 }],
    };
    const second = switchCampaign(data, { name: "Two" });
    expect(campaignView(second).posts).toEqual([]);
    const changed = mergeCampaign(second, {
      posts: [{ id: 3 }],
      msgs: [],
      checks: [],
    });
    const back = switchCampaign(changed, changed.campaigns[0]);
    expect(back.posts).toHaveLength(2);
    expect(campaignView(back)).toMatchObject(data);
  });
});
it("accepts a correction after server validation rejects an edit", async () => {
  const queue = writer(8, vi.fn());
  request
    .mockRejectedValueOnce({ status: 422 })
    .mockResolvedValueOnce({ revision: 9 });
  await queue.push({ caption: "" });
  await queue.push({ caption: "Revised" });
  expect(queue.dirty()).toBe(false);
  expect(JSON.parse(request.mock.calls.at(-1)[1].body)).toEqual({
    revision: 8,
    state: { caption: "Revised" },
  });
});
