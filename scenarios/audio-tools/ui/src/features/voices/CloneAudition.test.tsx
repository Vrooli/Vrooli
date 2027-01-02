import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Outlet, Route, Routes } from "react-router-dom";
import type { AppNavigationGuard } from "../../components/AppShell";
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

    fireEvent(window, new Event("pagehide"));
    expect(request.signal?.aborted).toBe(true);
    expect(ObjectTestURL.revokeObjectURL).toHaveBeenCalledWith("blob:fixture");
    expect(fetch).toHaveBeenNthCalledWith(3, expect.stringMatching(/\/approval$/), expect.objectContaining({
      method: "DELETE", keepalive: true, headers: { "X-Vrooli-Clone-Attempt": attempt },
    }));

    await act(() => { completeApproval(Response.json(grant, { status: 201 })); return held; });
    expect(screen.queryByText(strings.cloneAudition.approved)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.cloneAudition.run })).toBeDisabled();
    expect(fetch).toHaveBeenNthCalledWith(4, expect.stringMatching(/\/approval$/), expect.objectContaining({
      method: "DELETE", headers: { "X-Vrooli-Clone-Receipt": grant.receipt },
    }));
  });
});

describe("One-use voice preview", () => {
  const copy = strings.cloneAudition;
  const control = (name: string) => screen.getByRole("button", { name });
  const text = "Test <tone> & playback.";
  const reference = new File([new Uint8Array(960_044)], "synthetic.wav", { type: "audio/wav" });
  const approved = () => Response.json(grant, { status: 201 });
  const wav = () => new Response(new Uint8Array(64), { headers: { "Content-Type": "audio/wav" } });

  async function begin(approval: Response, render?: Response | Promise<Response>, revoked = 204) {
    const request = vi.fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(approval);
    if (render) request.mockReturnValueOnce(Promise.resolve(render));
    request.mockResolvedValue(new Response(null, { status: revoked }));
    vi.stubGlobal("fetch", request);
    vi.stubGlobal("URL", ObjectTestURL);
    renderWithProviders(<CloneAudition />);
    const picker = await screen.findByLabelText(copy.reference);
    fireEvent.change(picker, { target: { files: [reference] } });
    await userEvent.setup().click(control(copy.authorize));
    return request;
  }

  it("sends the approved sample once, escapes captions, and retires both objects when cleared", async () => {
    ObjectTestURL.createObjectURL.mockReturnValueOnce("blob:reference").mockReturnValueOnce("blob:output");
    const request = await begin(approved(), wav());
    await screen.findByText(copy.approved);
    const script = screen.getByRole("textbox");
    fireEvent.change(script, { target: { value: "  " } });
    expect(control(copy.run)).toBeDisabled();
    fireEvent.change(script, { target: { value: text } });
    fireEvent.click(control(copy.run));
    expect(script).toBeDisabled();
    expect(control(copy.run)).toBeDisabled();
    const output = await screen.findByLabelText(copy.previewOutput);
    expect(output).toHaveAttribute("src", "blob:output");
    expect(screen.queryByLabelText(copy.preview)).toBeNull();
    expect(ObjectTestURL.revokeObjectURL).toHaveBeenCalledWith("blob:reference");
    expect(request).toHaveBeenNthCalledWith(3, expect.stringMatching(/\/tts\/voice-clone$/), expect.objectContaining({
      method: "POST", body: reference, credentials: "same-origin", cache: "no-store", redirect: "error",
      headers: { "Content-Type": "audio/wav", "X-Vrooli-Clone-Receipt": grant.receipt,
        "X-Vrooli-Clone-Reference": grant.referenceId, "X-Vrooli-Clone-Text": encodeURIComponent(text) },
    }));
    expect(request).toHaveBeenNthCalledWith(4, expect.stringMatching(/\/approval$/), expect.objectContaining({
      method: "DELETE", headers: { "X-Vrooli-Clone-Receipt": grant.receipt },
    }));
    fireEvent.change(script, { target: { value: "New script" } });
    expect(decodeURIComponent(output.querySelector("track")?.src ?? "")).toContain("Test &lt;tone&gt; &amp; playback.");
    expect(control(copy.run)).toBeDisabled();
    expect(control(copy.authorize)).toBeDisabled();
    fireEvent.click(control(copy.clear));
    expect(screen.queryByLabelText(copy.previewOutput)).toBeNull();
    expect(ObjectTestURL.revokeObjectURL).toHaveBeenCalledWith("blob:output");
    expect(script).toHaveValue("");
    expect(request).toHaveBeenCalledTimes(4);
  });

  it("rejects files outside the sample bounds without requesting approval", async () => {
    const request = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", request);
    vi.stubGlobal("URL", ObjectTestURL);
    renderWithProviders(<CloneAudition />);
    const picker = await screen.findByLabelText(copy.reference);
    for (const size of [240_043, 960_045]) {
      const file = new File([new Uint8Array(size)], "invalid.wav", { type: "audio/wav" });
      fireEvent.change(picker, { target: { files: [file] } });
      expect(screen.getByRole("status")).toHaveTextContent(copy.approvalFailed);
      expect(control(copy.authorize)).toBeDisabled();
    }
    fireEvent.change(picker, { target: { files: [] } });
    expect(screen.queryByRole("status")).toBeNull();
    expect(request).toHaveBeenCalledTimes(1);
    expect(ObjectTestURL.createObjectURL).not.toHaveBeenCalled();
  });

  it.each([
    new Response(null, { status: 403 }),
    Response.json({ ...grant, receipt: "truncated" }, { status: 201 }),
    Response.json({ ...grant, referenceId: null }, { status: 201 }),
    Response.json({ ...grant, expiresAt: 0 }, { status: 201 }),
  ])("revokes an unconfirmed attempt and keeps synthesis locked (case %#)", async response => {
    const request = await begin(response);
    await screen.findByText(copy.approvalFailed);
    const attempt = new Headers(request.mock.calls[1]?.[1]?.headers).get("X-Vrooli-Clone-Attempt");
    expect(attempt).toBeTruthy();
    expect(request).toHaveBeenNthCalledWith(3, expect.stringMatching(/\/approval$/), expect.objectContaining({
      method: "DELETE", headers: { "X-Vrooli-Clone-Attempt": attempt },
    }));
    expect(control(copy.authorize)).toBeEnabled();
    expect(control(copy.run)).toBeDisabled();
  });

  it.each([Response.json({ error: "unexpected media" }), new Response(null, { status: 403 })])(
    "consumes the approval on synthesis refusal or unexpected media (case %#)", async response => {
      const request = await begin(approved(), response);
      await screen.findByText(copy.approved);
      fireEvent.change(screen.getByRole("textbox"), { target: { value: text } });
      fireEvent.click(control(copy.run));
      await screen.findByText(copy.renderFailed);
      expect(request).toHaveBeenLastCalledWith(expect.stringMatching(/\/approval$/), expect.objectContaining({
        method: "DELETE", headers: { "X-Vrooli-Clone-Receipt": grant.receipt },
      }));
      expect(screen.queryByLabelText(copy.previewOutput)).toBeNull();
      expect(screen.queryByLabelText(copy.preview)).toBeNull();
      expect(control(copy.run)).toBeDisabled();
    },
  );

  it("retires a pending approval before shell navigation even when revocation goes offline", async () => {
    const unregister = vi.fn();
    const registerBeforePageChange = vi.fn<AppNavigationGuard["registerBeforePageChange"]>(() => unregister);
    const guard: AppNavigationGuard = { registerBeforePageChange, shouldDelayPageChange: () => false };
    let deliver!: (value: Response) => void;
    const pending = new Promise<Response>(resolve => { deliver = resolve; });
    const request = vi.fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockReturnValueOnce(pending)
      .mockRejectedValue(new Error("offline"));
    vi.stubGlobal("fetch", request);
    vi.stubGlobal("URL", ObjectTestURL);
    const view = renderWithProviders(
      <Routes>
        <Route element={<Outlet context={guard} />}>
          <Route index element={<CloneAudition />} />
        </Route>
      </Routes>,
    );
    fireEvent.change(await screen.findByLabelText(copy.reference), { target: { files: [reference] } });
    fireEvent.click(control(copy.authorize));
    const leave = registerBeforePageChange.mock.lastCall?.[0];
    expect(leave).toBeDefined();
    act(() => { expect(leave?.()).toBe(false); });
    expect(request.mock.calls[1]?.[1]?.signal?.aborted).toBe(true);
    expect(screen.queryByLabelText(copy.preview)).toBeNull();
    await act(() => { deliver(approved()); return pending; });
    expect(request).toHaveBeenLastCalledWith(expect.stringMatching(/\/approval$/), expect.objectContaining({
      method: "DELETE", keepalive: true, headers: { "X-Vrooli-Clone-Receipt": grant.receipt },
    }));
    expect(screen.queryByText(copy.approved)).toBeNull();
    expect(control(copy.run)).toBeDisabled();
    view.unmount();
    expect(unregister).toHaveBeenCalledOnce();
  });

  it("aborts a render on history navigation and never plays its late result", async () => {
    let complete!: (audio: Response) => void;
    const rendering = new Promise<Response>(resolve => { complete = resolve; });
    const request = await begin(approved(), rendering);
    await screen.findByText(copy.approved);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: text } });
    fireEvent.click(control(copy.run));
    const signal = request.mock.calls[2]?.[1]?.signal;
    const initial = window.location.href;
    try {
      fireEvent(window, new PopStateEvent("popstate"));
      expect(signal?.aborted).toBe(false);
      window.history.replaceState(null, "", "/studio");
      fireEvent(window, new PopStateEvent("popstate"));
      expect(signal?.aborted).toBe(true);
      expect(screen.getByRole("textbox")).toHaveValue("");
      await act(() => { complete(wav()); return rendering; });
      expect(ObjectTestURL.createObjectURL).toHaveBeenCalledTimes(1);
      expect(screen.queryByLabelText(copy.previewOutput)).toBeNull();
      expect(request).toHaveBeenCalledTimes(4);
    } finally {
      window.history.replaceState(null, "", initial);
    }
  });

  it.each([[403, copy.revoked], [503, copy.revokeFailed]] as const)(
    "clears the local preview and reports the revocation outcome on HTTP %i", async (status, expected) => {
      await begin(approved(), undefined, status);
      await screen.findByText(copy.approved);
      fireEvent.click(control(copy.clear));
      expect(control(copy.clear)).toBeDisabled();
      await screen.findByText(expected);
      expect(screen.queryByLabelText(copy.preview)).toBeNull();
      expect(control(copy.authorize)).toBeDisabled();
    },
  );
});
