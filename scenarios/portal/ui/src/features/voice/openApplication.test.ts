import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { applicationRequest, desktopLaunchRequest, openApplication } from "./openApplication";

const catalog = vi.hoisted(() => ({
  listApplications: vi.fn(), resolveApplication: vi.fn(), startApplication: vi.fn(),
  isApplicationStopped: (state: string) => state === "stopped",
}));
vi.mock("../../api/applications", () => catalog);
const web = { scenario: "web-console", label: "Web Console", runtimeState: "running" };
describe("opening a Portal application", () => {
  it("resolves only a whole command against a unique owner identity", async () => {
    const signal = new AbortController().signal;
    expect(applicationRequest("Open Web Console.")).toBe("webconsole");
    expect(applicationRequest("Launch web-console")).toBe("webconsole");
    expect(applicationRequest("please explain open web console")).toBe("");
    expect(applicationRequest("open https://example.com")).toBe("");
    catalog.listApplications.mockResolvedValue({ applications: [web] });
    catalog.resolveApplication.mockResolvedValue({ application: web });
    expect(await openApplication("webconsole", signal)).toEqual({ application: web });
    expect(catalog.resolveApplication).toHaveBeenCalledWith("web-console", signal, "direct", "auto");
    expect(catalog.startApplication).not.toHaveBeenCalled();
    catalog.listApplications.mockResolvedValue({ applications: [web, { ...web, scenario: "other" }] });
    expect(await openApplication("webconsole", signal)).toBe("ambiguous");
    expect(catalog.resolveApplication).toHaveBeenCalledTimes(1);
  });
  it("never retries a rejected start or proceeds to resolution", async () => {
    catalog.resolveApplication.mockClear();
    catalog.listApplications.mockResolvedValue({ applications: [{ ...web, runtimeState: "stopped" }] });
    catalog.startApplication.mockRejectedValue(new Error("sign in"));
    await expect(openApplication("webconsole", new AbortController().signal)).rejects.toThrow("sign in");
    expect(catalog.startApplication).toHaveBeenCalledTimes(1);
    expect(catalog.resolveApplication).not.toHaveBeenCalled();
  });
});

describe("installed app handoff", () => {
  const controller = new AbortController();
  const launch = vi.fn();
  beforeEach(() => {
    vi.clearAllMocks();
    vi.stubGlobal("desktopPresentation", { launchApplication: launch });
  });
  afterEach(() => vi.unstubAllGlobals());

  it("uses an explicit installed name even offline", async () => {
    expect(desktopLaunchRequest("Launch installed Photo Editor.")).toEqual({ name: "photoeditor", installed: true });
    expect(desktopLaunchRequest("Open installed https://example.com")).toBeNull();
    launch.mockResolvedValue("accepted");
    expect(await openApplication("photoeditor", controller.signal, undefined, true)).toBe("accepted");
    expect(launch).toHaveBeenCalledWith("photoeditor");
    expect(catalog.listApplications).not.toHaveBeenCalled();
  });

  it("keeps the embedded composer when available and avoids ambiguous substitution", async () => {
    catalog.listApplications.mockResolvedValueOnce({ applications: [web] })
      .mockResolvedValueOnce({ applications: [web, { ...web, scenario: "other" }] });
    catalog.resolveApplication.mockResolvedValue({ application: web });
    expect(await openApplication("webconsole", controller.signal)).toEqual({ application: web });
    expect(await openApplication("webconsole", controller.signal)).toBe("ambiguous");
    expect(launch).not.toHaveBeenCalled();
  });

  it("never retries or starts a scenario when the installed app handoff loses its response", async () => {
    catalog.listApplications.mockResolvedValue({ applications: [] });
    launch.mockRejectedValue(new Error("lost"));
    expect(await openApplication("notes", controller.signal)).toBe("uncertain");
    expect(launch).toHaveBeenCalledTimes(1);
    expect(catalog.startApplication).not.toHaveBeenCalled();
  });

  it("does not dispatch after cancellation", async () => {
    await expect(openApplication("notes", AbortSignal.abort(), undefined, true)).rejects.toThrow();
    expect(launch).not.toHaveBeenCalled();
  });
});
