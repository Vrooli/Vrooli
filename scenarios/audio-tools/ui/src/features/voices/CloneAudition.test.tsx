import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { CloneAudition } from "./CloneAudition";

const grant = { receipt: "a".repeat(43), referenceId: "reference-1", expiresAt: "2099-01-01T00:00:00Z" };

class ObjectTestURL extends URL {
  static createObjectURL = vi.fn(() => "blob:fixture");
  static revokeObjectURL = vi.fn();
}

beforeEach(() => {
  vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

describe("CloneAudition", () => {
  it("hides the controls when the authenticated lab endpoint is absent", async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 404 }));
    vi.stubGlobal("fetch", fetch);
    renderWithProviders(<CloneAudition />);
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
    expect(screen.queryByText(strings.cloneAudition.title)).not.toBeInTheDocument();
  });

  it("requires independent approval and clears the owned preview on explicit revoke", async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(Response.json(grant, { status: 201 }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetch);
    vi.stubGlobal("URL", ObjectTestURL);
    const user = userEvent.setup();
    renderWithProviders(<CloneAudition />);
    expect(await screen.findByText(strings.cloneAudition.title)).toBeInTheDocument();
    const file = new File([new Uint8Array(240_044)], "fixture.wav", { type: "audio/wav" });
    await user.upload(screen.getByLabelText(strings.cloneAudition.reference), file);
    await user.type(screen.getByRole("textbox", { name: strings.cloneAudition.text }), "Listen.");
    expect(screen.getByRole("button", { name: strings.cloneAudition.run })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: strings.cloneAudition.authorize }));
    expect(await screen.findByText(strings.cloneAudition.approved)).toBeInTheDocument();
    expect(fetch).toHaveBeenNthCalledWith(2, expect.stringMatching(/\/approval$/), expect.objectContaining({
      body: file, cache: "no-store", headers: expect.objectContaining({ "X-Vrooli-Clone-Intent": "self-voice-once" }),
    }));
    await user.click(screen.getByRole("button", { name: strings.cloneAudition.clear }));
    expect(await screen.findByText(strings.cloneAudition.revoked)).toBeInTheDocument();
    expect(screen.queryByLabelText(strings.cloneAudition.preview)).not.toBeInTheDocument();
    expect(ObjectTestURL.revokeObjectURL).toHaveBeenCalledWith("blob:fixture");
    expect(fetch).toHaveBeenNthCalledWith(3, expect.stringMatching(/\/approval$/), expect.objectContaining({
      method: "DELETE", headers: { "X-Vrooli-Clone-Receipt": grant.receipt },
    }));
  });

  it("aborts and revokes a pending approval on page hide and discards a late result", async () => {
    let completeApproval: (result: Response) => void = () => {};
    const held = new Promise<Response>((resolve) => { completeApproval = resolve; });
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockReturnValueOnce(held)
      .mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetch);
    vi.stubGlobal("URL", ObjectTestURL);
    const user = userEvent.setup();
    renderWithProviders(<CloneAudition />);
    const file = new File([new Uint8Array(240_044)], "fixture.wav", { type: "audio/wav" });
    await user.upload(await screen.findByLabelText(strings.cloneAudition.reference), file);
    await user.click(screen.getByRole("button", { name: strings.cloneAudition.authorize }));
    const request = fetch.mock.calls[1]?.[1] as RequestInit;
    const attempt = new Headers(request.headers).get("X-Vrooli-Clone-Attempt");
    expect(attempt).toBeTruthy();

    act(() => window.dispatchEvent(new Event("pagehide")));
    expect(request.signal?.aborted).toBe(true);
    expect(ObjectTestURL.revokeObjectURL).toHaveBeenCalledWith("blob:fixture");
    expect(fetch).toHaveBeenNthCalledWith(3, expect.stringMatching(/\/approval$/), expect.objectContaining({
      method: "DELETE", keepalive: true, headers: { "X-Vrooli-Clone-Attempt": attempt },
    }));

    await act(async () => completeApproval(Response.json(grant, { status: 201 })));
    expect(screen.queryByText(strings.cloneAudition.approved)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.cloneAudition.run })).toBeDisabled();
    expect(fetch).toHaveBeenNthCalledWith(4, expect.stringMatching(/\/approval$/), expect.objectContaining({
      method: "DELETE", headers: { "X-Vrooli-Clone-Receipt": grant.receipt },
    }));
  });
});
