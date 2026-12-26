import { fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { strings } from "../../consts/strings";
import { PrivateBrowserLaunch } from "./PrivateBrowserLaunch";

vi.mock("../../api/client", () => ({ API_BASE_WITH_SUFFIX: "/api/v1" }));

function nativeSession() {
  window.desktop = { auth: { getLocalSessionToken: vi.fn(async () => "fixture-local-session") } } as unknown as NonNullable<Window["desktop"]>;
}

afterEach(() => {
  delete window.desktop;
  vi.unstubAllGlobals();
});

describe("PrivateBrowserLaunch", () => {
  it("keeps the action out of shared Web Console", () => {
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    render(<PrivateBrowserLaunch open />);
    expect(screen.queryByRole("button", { name: "Source Ledger" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Device Control" })).toBeNull();
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([
    ["Device Control", "device-control"],
    ["Vrooli Memory", "vrooli-memory"],
  ])("passes native proof to the same origin and presents a one-time %s link", async (name, scenario) => {
    nativeSession();
    const url = "http://abc23.localhost:49152/_vrooli/open#ABC23";
    const fetch = vi.fn(async () => Response.json({ url }, { status: 201 }));
    vi.stubGlobal("fetch", fetch);
    render(<PrivateBrowserLaunch open />);
    fireEvent.click(await screen.findByRole("button", { name }));
    const link = await screen.findByRole("link", { name: strings.privateBrowserLaunch.openInBrowser });
    expect(link).toHaveAttribute("href", url);
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(fetch).toHaveBeenCalledWith(`${window.location.origin}/api/v1/private-browser/${scenario}`, {
      method: "POST", headers: { "X-Vrooli-Local-Session": "fixture-local-session" }, credentials: "omit", cache: "no-store", redirect: "error",
    });
  });

  it("rejects a non-local redirect destination", async () => {
    nativeSession();
    vi.stubGlobal("fetch", vi.fn(async () => Response.json({ url: "https://example.test/private" }, { status: 201 })));
    render(<PrivateBrowserLaunch open />);
    fireEvent.click(await screen.findByRole("button", { name: "Source Ledger" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.privateBrowserLaunch.createFailed);
    expect(screen.queryByRole("link")).toBeNull();
  });
});
