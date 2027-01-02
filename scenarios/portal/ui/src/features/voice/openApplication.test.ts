import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { applicationRequest, desktopLaunchRequest, openApplication } from "./openApplication";

const catalog = vi.hoisted(() => ({
  listApplications: vi.fn(), openApplicationTarget: vi.fn(),
  needsGet: (app: { state: string }) => app.state === "away",
  ApplicationNeedsGetError: class extends Error { scenario = ""; },
}));
vi.mock("../../api/applications", () => catalog);
const web = { scenario: "web-console", label: "Aquila", state: "on" };
describe("opening a Portal application", () => {
  beforeEach(() => vi.clearAllMocks());

  it("resolves only a whole command against the name on screen", async () => {
    const signal = new AbortController().signal;
    expect(applicationRequest("Open Web Console.")).toBe("webconsole");
    expect(applicationRequest("Launch web-console")).toBe("webconsole");
    expect(applicationRequest("please explain open web console")).toBe("");
    expect(applicationRequest("open https://example.com")).toBe("");
    catalog.listApplications.mockResolvedValue({ applications: [web] });
    catalog.openApplicationTarget.mockResolvedValue({ application: web });
    expect(await openApplication("aquila", signal)).toEqual({ application: web });
    expect(await openApplication("webconsole", signal)).toEqual({ application: web });
    expect(catalog.openApplicationTarget).toHaveBeenLastCalledWith("web-console", { signal, access: undefined, variant: "auto" });
    catalog.listApplications.mockResolvedValue({ applications: [web, { ...web, scenario: "other" }] });
    expect(await openApplication("aquila", signal)).toBe("ambiguous");
    expect(catalog.openApplicationTarget).toHaveBeenCalledTimes(2);
  });

  it("asks for a yes instead of adding an app that is away", async () => {
    catalog.listApplications.mockResolvedValue({ applications: [{ ...web, state: "away" }] });
    expect(await openApplication("aquila", new AbortController().signal)).toEqual({ get: "web-console" });
    expect(catalog.openApplicationTarget).not.toHaveBeenCalled();
  });

  it("does not retry a refused opening", async () => {
    catalog.listApplications.mockResolvedValue({ applications: [web] });
    catalog.openApplicationTarget.mockRejectedValue(new Error("sign in"));
    await expect(openApplication("aquila", new AbortController().signal)).rejects.toThrow("sign in");
    expect(catalog.openApplicationTarget).toHaveBeenCalledTimes(1);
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
    catalog.openApplicationTarget.mockResolvedValue({ application: web });
    expect(await openApplication("aquila", controller.signal)).toEqual({ application: web });
    expect(await openApplication("aquila", controller.signal)).toBe("ambiguous");
    expect(launch).not.toHaveBeenCalled();
  });

  it("never retries or opens a Vrooli app when the installed app handoff loses its response", async () => {
    catalog.listApplications.mockResolvedValue({ applications: [] });
    launch.mockRejectedValue(new Error("lost"));
    expect(await openApplication("notes", controller.signal)).toBe("uncertain");
    expect(launch).toHaveBeenCalledTimes(1);
    expect(catalog.openApplicationTarget).not.toHaveBeenCalled();
  });

  it("does not dispatch after cancellation", async () => {
    await expect(openApplication("notes", AbortSignal.abort(), undefined, true)).rejects.toThrow();
    expect(launch).not.toHaveBeenCalled();
  });
});
