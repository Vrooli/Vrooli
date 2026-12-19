import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { fetchScenarioLink } from "../../api/notifications";
import { studioDestination, useStudioLaunch } from "./useStudioLaunch";

vi.mock("../../api/notifications", () => ({ fetchScenarioLink: vi.fn() }));
vi.mock("../../api/client", () => ({ API_BASE_WITH_SUFFIX: "/api/v1" }));

const root = "https://device-control.example.test/";
const id = "2151a60b-d1d5-4d4a-9206-456b5fcff9a1";

function Panel({ onFailure = vi.fn(), enabled = true, target }: { onFailure?: () => void; enabled?: boolean; target?: string }) {
  const studio = useStudioLaunch(enabled, target ? { id: target, kind: "browser" } : undefined, onFailure);
  return studio ? <button disabled={studio.pending} onClick={studio.open}>Studio</button> : null;
}

afterEach(() => {
  delete window.desktop;
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.mocked(fetchScenarioLink).mockReset();
});

describe("Device Control handoff", () => {
  it("uses a credential-free canonical picker, device or browser destination", () => {
    expect(studioDestination(root)).toBe(root + "live");
    expect(studioDestination(root, { kind: "browser", id })).toBe(root + "devices/" + id);
    expect(studioDestination(root, { kind: "device", id: "android:desk" })).toBe(root + "devices/android%3Adesk");
    expect(studioDestination(root, { source: "active-run", kind: "browser", id })).toBeUndefined();
    for (const bad of ["../private", "device/../../private", "hidden?key=value", "session#tab"]) {
      expect(studioDestination(root, { kind: "device", id: bad })).toBeUndefined();
    }
    for (const bad of ["javascript:alert(1)", "http://remote.test", root + "?token=test", root + "redirect", root + "#session", "https://a:b@external.test", window.location.origin]) {
      expect(studioDestination(bad)).toBeUndefined();
    }
  });

  it("opens only on a user gesture and never transfers control or an agent identity", async () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    vi.mocked(fetchScenarioLink).mockResolvedValue(root);
    const view = render(<Panel enabled={false} />);
    expect(fetchScenarioLink).not.toHaveBeenCalled();
    view.rerender(<Panel target={id} />);
    const action = await screen.findByRole("button");
    expect(open).not.toHaveBeenCalled();
    fireEvent.click(action);
    expect(open).toHaveBeenCalledWith(root + "devices/" + id, "_blank", "noopener,noreferrer");
    expect(fetchScenarioLink).toHaveBeenCalledWith("device-control");
  });

  it("requests one private link only on click, without falling back to a shared origin", async () => {
    const getLocalSessionToken = vi.fn(async () => "local-proof");
    window.desktop = { auth: { getLocalSessionToken } } as unknown as NonNullable<Window["desktop"]>;
    const link = "http://abc23.localhost:49152/_vrooli/open#ABC23";
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const fetch = vi.fn(async () => Response.json({ url: link }, { status: 201 }));
    vi.stubGlobal("fetch", fetch);
    render(<Panel />);
    expect(getLocalSessionToken).not.toHaveBeenCalled();
    const action = await screen.findByRole("button");
    fireEvent.click(action);
    fireEvent.click(action);
    await waitFor(() => expect(open).toHaveBeenCalledWith(link, "_blank", "noopener,noreferrer"));
    expect(fetch).toHaveBeenCalledOnce();
    expect(fetch).toHaveBeenCalledWith(window.location.origin + "/api/v1/private-browser/device-control", expect.objectContaining({
      method: "POST", headers: { "X-Vrooli-Local-Session": "local-proof" }, credentials: "omit", redirect: "error",
    }));
    expect(fetchScenarioLink).not.toHaveBeenCalled();
  });

  it("cancels an outstanding link if the workspace closes", async () => {
    window.desktop = { auth: { getLocalSessionToken: async () => "local-proof" } } as unknown as NonNullable<Window["desktop"]>;
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    let resolve!: (r: Response) => void;
    const fetch = vi.fn(() => new Promise<Response>((done) => { resolve = done; }));
    vi.stubGlobal("fetch", fetch);
    const view = render(<Panel />);
    fireEvent.click(await screen.findByRole("button"));
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce());
    view.unmount();
    resolve(Response.json({ url: "http://abc23.localhost:49152/_vrooli/open#ABC23" }, { status: 201 }));
    await new Promise(done => setTimeout(done, 0));
    expect(open).not.toHaveBeenCalled();
  });
});
