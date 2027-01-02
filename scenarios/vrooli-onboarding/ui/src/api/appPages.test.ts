import { create } from "@bufbuild/protobuf";
import { assert } from "vitest";
import { createRouterTransport } from "@connectrpc/connect";
import { LibraryService, ListAppsResponseSchema, SiteStatusSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { LOCAL, ownAnswer, WrongComputerError } from "./answer";
import { AppListChanged, AppPages } from "./appPages";
import { createApi } from "./library";

const page = (id = "one", nextPageToken = "next") => create(ListAppsResponseSchema, {
  computer: { target: LOCAL, id: "home", canChange: true }, revision: "one", total: 2, site: { sequence: 5n },
  apps: [{ id }], nextPageToken, unreadable: [{ id: "bad", reason: "Damaged" }], keptApps: [{ id: "saved" }],
});

describe("one app list", () => {
  it("collects the apps, reporting unreadable and retained apps only once", async () => {
    const calls: string[] = [];
    const transport = createRouterTransport((router) => router.service(LibraryService, {
      listApps({ pageToken }) {
        calls.push(pageToken);
        return pageToken ? page("two", "") : page();
      },
    }));
    const list = await createApi(transport, LOCAL).all({ shelves: [] });
    expect(calls).toEqual(["", "next"]);
    expect(list.apps.map((app) => app.id)).toEqual(["one", "two"]);
    expect(list.unreadable).toHaveLength(1);
    expect(list.kept).toHaveLength(1);
  });

  it("checks remote identity even if an answer has the expected target", () => {
    const check = ownAnswer("study");
    const answer = page();
    const computer = answer.computer;
    assert(computer);
    computer.target = "study";
    expect(() => check(answer)).toThrow(WrongComputerError);
    computer.id = "study";
    expect(check(answer)).toBe(answer);
  });

  it("refuses pages from another computer or a changed account", () => {
    for (const change of [{ id: "other" }, { canChange: false }]) {
      const pages = new AppPages(1);
      pages.add(page());
      const other = page("two", "");
      const computer = other.computer;
      assert(computer);
      Object.assign(computer, change);
      expect(() => pages.add(other)).toThrow(WrongComputerError);
    }
  });

  it.each<[string, ReturnType<typeof page>]>([
    ["duplicate", page("one", "")],
    ["empty ID", page("", "")],
    ["missing app", { ...page("two", ""), apps: [] }],
    ["changed revision", { ...page("two", ""), revision: "other" }],
    ["changed total", { ...page("two", ""), total: 3 }],
    ["missing site", { ...page("two", ""), site: undefined }],
    ["changed site", { ...page("two", ""), site: create(SiteStatusSchema, { sequence: 6n }) }],
    ["cursor after last app", page("two", "more")],
  ])("refuses a second page with %s", (_, second) => {
    const pages = new AppPages(1);
    pages.add(page());
    expect(() => pages.add(second)).toThrow(AppListChanged);
  });

  it("bounds full listings even with new cursors and a fake total", async () => {
    let calls = 0;
    const transport = createRouterTransport((router) => router.service(LibraryService, {
      listApps() {
        calls += 1;
        return { ...page(String(calls), String(calls)), total: 10_000 };
      },
    }));
    await expect(createApi(transport, LOCAL).all({ shelves: [] })).rejects.toThrow(AppListChanged);
    expect(calls).toBe(64);
  });
});
