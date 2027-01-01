// [REQ:SEO-CONTROLS]
import { describe, expect, it, vi } from "vitest";
import { views, openSettings, inbox } from "./app/settings.js";
import { esc } from "./app/workspace.js";
import { icon, spot } from "./app/art.js";

function workspace() {
  const callbacks = [];
  const project = {
    id: "mine",
    name: "<i>Example</i>",
    url: "https://one.test",
    revision: 5,
  };
  const account = {
    name: "<script>test</script>",
    zone: "UTC",
    portrait: "snow",
    cap: 0,
    warn: 80,
  };
  const policy = {
    grant: "draft",
    exposure: "public",
    disabled: [],
    alerts: { checks: "now", reviews: "now", results: "digest", runs: "off" },
    readAt: "2025-01-01T00:00:00Z",
    quietStart: 22,
    quietEnd: 7,
  };
  return {
    project,
    projects: [project],
    deleted: [],
    records: [],
    settings: { account, policy, accountRevision: 2, policyRevision: 3 },
    esc,
    icon,
    spot,
    button: (label, fn, cls, _, attrs = "") =>
      `<button class="${cls}" data-act="${callbacks.push(fn) - 1}" ${attrs}>${label}</button>`,
    go: () => {},
    modal: (_, html) => {
      document.body.innerHTML = html;
    },
    reload: vi.fn(),
    api: vi.fn(),
    toast: vi.fn(),
    switchProject: vi.fn(),
    show(index) {
      openSettings(this, index);
      document.body.innerHTML = views.Settings(this);
    },
    press(title) {
      const el = Array.from(document.querySelectorAll("button")).find((b) =>
        b.textContent.startsWith(title),
      );
      return callbacks[el.dataset.act]();
    },
  };
}

describe("Settings", () => {
  it("renders every section using escaped workspace values and filters settings by service", async () => {
    const ctx = workspace();
    for (let n = -1; n < 9; n++) {
      ctx.show(n);
      expect(document.querySelector("h1")).toBeTruthy();
      expect(document.querySelector("script")).toBeNull();
      expect(document.querySelector("i")?.textContent).not.toBe("Example");
    }
    await Promise.resolve();
    const field = document.getElementById("find-settings");
    field.value = "Personal Planner";
    field.dispatchEvent(new Event("input"));
    const matches = document.querySelectorAll(
      "#settings-menu button:not([hidden])",
    );
    expect(matches).toHaveLength(1);
    expect(matches[0].textContent).toContain("Integrations");
  });
  it("keeps a failed edit on screen with its original revision", async () => {
    const ctx = workspace();
    ctx.show(0);
    ctx.press("Edit profile");
    document.querySelector("#display-name").value = "New name";
    ctx.api.mockRejectedValue(new Error("stale"));
    await expect(ctx.press("Save profile")).rejects.toThrow("stale");
    expect(ctx.reload).not.toHaveBeenCalled();
    expect(document.querySelector("#display-name").value).toBe("New name");
    expect(ctx.api.mock.calls[0][1].body.revision).toBe(2);
  });
  it("confirms before disconnecting and writes only this project policy", async () => {
    const ctx = workspace();
    ctx.show(4);
    ctx.press("Device Control");
    ctx.press("Disconnect");
    expect(ctx.api).not.toHaveBeenCalled();
    await ctx.press("Confirm disconnect");
    expect(ctx.api).toHaveBeenCalledWith("/api/v1/settings?project=mine", {
      method: "PUT",
      body: {
        revision: 3,
        policy: { ...ctx.settings.policy, disabled: ["device-control"] },
      },
    });
  });
  it("requires an exact name before deleting and permits recovery without an active project", async () => {
    const ctx = workspace();
    ctx.show(7);
    ctx.press("Delete project");
    await expect(ctx.press("Delete project")).rejects.toThrow("exact site");
    expect(ctx.api).not.toHaveBeenCalled();
    document.querySelector("#confirm-delete").value = ctx.project.name;
    await ctx.press("Delete project");
    expect(ctx.api).toHaveBeenCalledWith("/api/v1/projects/mine", {
      method: "DELETE",
      body: { revision: 5 },
    });
    ctx.deleted = [
      { ...ctx.project, deletedAt: new Date().toISOString(), revision: 6 },
    ];
    ctx.projects = [];
    ctx.project = null;
    ctx.show(7);
    ctx.press("<i>Example");
    ctx.api.mockResolvedValue({ id: "mine" });
    await ctx.press("Restore project");
    expect(ctx.api).toHaveBeenCalledWith("/api/v1/projects/mine/restore", {
      method: "POST",
      body: { revision: 6 },
    });
    expect(ctx.switchProject).toHaveBeenCalledWith("mine");
  });
  it("filters old results and respects quiet hours, review dates, read state, and mute", () => {
    const ctx = workspace();
    const at = "2026-01-02T01:00:00Z";
    ctx.capture = { checks: [{ status: "fail" }], observedAt: at };
    ctx.records = [
      { kind: "measurement", updatedAt: at, data: { url: "https://old.test" } },
      { kind: "measurement", updatedAt: at, data: { url: ctx.project.url } },
      {
        kind: "planning",
        key: "board",
        updatedAt: at,
        data: {
          tasks: [
            { title: "Review", day: "2026-01-02" },
            { title: "Next", day: "2026-01-04" },
          ],
        },
      },
    ];
    expect(inbox(ctx, new Date(at))).toHaveLength(3);
    expect(inbox(ctx, new Date(at)).some((x) => x.notify)).toBe(false);
    const now = new Date("2026-01-02T12:00:00Z");
    expect(inbox(ctx, now).filter((x) => x.notify)).toHaveLength(2);
    ctx.settings.policy.muted = true;
    expect(inbox(ctx, now)).toHaveLength(0);
    ctx.settings.policy.muted = false;
    ctx.settings.policy.readAt = now.toISOString();
    expect(inbox(ctx, now)).toHaveLength(0);
  });
});
