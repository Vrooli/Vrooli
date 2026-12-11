import { renderWithProviders as render } from "../test-utils";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, screen, renderHook, waitFor } from "@testing-library/react";
import { useState } from "react";
import FullScreenComposer from "../components/FullScreenComposer";
import { useComposerDraft } from "../hooks/useComposerDraft";
import { resolveStagedAttachmentPaths, useComposerAttachments, type HostAttachmentPick } from "../hooks/useComposerAttachments";
import type { GateResult } from "../components/terminal/inputGate";

type SettledCb = (offset: number, ok: boolean) => void;

function makeSettlement() {
  const subs = new Set<SettledCb>();
  return {
    subscribe: (cb: SettledCb) => {
      subs.add(cb);
      return () => subs.delete(cb);
    },
    fire: (ok: boolean) => {
      for (const cb of subs) cb(1, ok);
    },
  };
}

function pngFile(name: string): File {
  return new File(["fake"], name, { type: "image/png" });
}

function videoFile(name: string): File {
  return new File(["fake"], name, { type: "video/mp4" });
}

function audioFile(name: string): File {
  return new File(["fake"], name, { type: "audio/mpeg" });
}

function textFile(name: string): File {
  return new File(["fake"], name, { type: "text/plain" });
}

interface HarnessProps {
  onInput?: (data: string, source: string) => GateResult;
  subscribe?: (cb: SettledCb) => () => void;
  resolve?: () => Promise<string[]>;
  hostPicks?: HostAttachmentPick[];
}

function AttachHarness({ onInput = () => ({ status: "sent", offset: 1 }), subscribe, resolve, hostPicks = [] }: HarnessProps) {
  const draft = useComposerDraft("sess-att");
  const att = useComposerAttachments();
  const [open, setOpen] = useState(true);
  return (
    <>
      <button data-testid="ext-open" onClick={() => setOpen(true)} />
      <button data-testid="stage-host" onClick={() => att.addHostPaths(hostPicks)} />
      <FullScreenComposer
        open={open}
        onClose={() => setOpen(false)}
        draft={draft}
        onInput={onInput as never}
        subscribeInputSettled={subscribe}
        attachments={att.attachments}
        onAttachFiles={att.addFiles}
        hostSessionId="sess-att"
        onAttachHostPaths={att.addHostPaths}
        onRemoveAttachment={att.removeFile}
        resolveAttachmentPaths={resolve ?? (async () => att.attachments.map((_, i) => `/up/${i}.png`))}
        onClearAttachments={att.clearAll}
      />
    </>
  );
}

describe("useComposerAttachments", () => {
  beforeEach(() => {
    let n = 0;
    (URL as unknown as { createObjectURL: unknown }).createObjectURL = vi.fn(() => `blob:mock/${++n}`);
    (URL as unknown as { revokeObjectURL: unknown }).revokeObjectURL = vi.fn();
  });

  it("stages images, video, audio, and text files", () => {
    const { result } = renderHook(() => useComposerAttachments());
    act(() => result.current.addFiles([pngFile("a.png"), videoFile("b.mp4"), audioFile("c.mp3"), textFile("notes.md")]));
    expect(result.current.attachments).toHaveLength(4);
    expect(result.current.attachments.map((a) => a.kind)).toEqual(["image", "video", "audio", "file"]);
  });

  it("rejects executables and reports them", () => {
    const { result } = renderHook(() => useComposerAttachments());
    let rejected: string[] = [];
    act(() => {
      rejected = result.current.addFiles([
        new File(["MZ"], "evil.exe", { type: "application/octet-stream" }),
        new File(["data"], "safe.zip", { type: "application/zip" }),
      ]);
    });
    expect(rejected).toEqual(["evil.exe"]);
    expect(result.current.attachments).toHaveLength(1);
    expect(result.current.attachments[0]?.name).toBe("safe.zip");
  });

  it("stages host paths as references, once each, without touching the file", () => {
    const { result } = renderHook(() => useComposerAttachments());
    act(() => result.current.addHostPaths([
      { path: "/home/me/Vrooli/PRD.md", isDirectory: false, sizeBytes: 18 },
      { path: "/home/me/Vrooli/docs", isDirectory: true },
    ]));
    act(() => result.current.addHostPaths([{ path: "/home/me/Vrooli/PRD.md", isDirectory: false }]));
    expect(result.current.attachments.map((a) => [a.source, a.name])).toEqual([["host", "PRD.md"], ["host", "docs"]]);
    expect(URL.createObjectURL).not.toHaveBeenCalled();
  });

  it("removes a single attachment and clears all", () => {
    const { result } = renderHook(() => useComposerAttachments());
    act(() => result.current.addFiles([pngFile("a.png"), pngFile("b.png")]));
    const firstId = result.current.attachments[0]?.id ?? "";
    act(() => result.current.removeFile(firstId));
    expect(result.current.attachments).toHaveLength(1);
    act(() => result.current.clearAll());
    expect(result.current.attachments).toHaveLength(0);
  });
});

describe("resolveStagedAttachmentPaths", () => {
  it("passes host paths through and uploads only device files, keeping attachment order", async () => {
    const { result } = renderHook(() => useComposerAttachments());
    act(() => result.current.addFiles([pngFile("a.png")]));
    act(() => result.current.addHostPaths([{ path: "/home/me/notes.md", isDirectory: false }]));
    act(() => result.current.addFiles([pngFile("b.png")]));
    const upload = vi.fn(async (file: File) => `/uploads/${file.name}`);
    const paths = await resolveStagedAttachmentPaths(result.current.attachments, upload, vi.fn());
    expect(paths).toEqual(["/uploads/a.png", "/home/me/notes.md", "/uploads/b.png"]);
    expect(upload).toHaveBeenCalledTimes(2);
  });

  it("clears every spinner and rethrows when an upload fails", async () => {
    const { result } = renderHook(() => useComposerAttachments());
    act(() => result.current.addFiles([pngFile("a.png")]));
    const setStatus = vi.fn();
    await expect(resolveStagedAttachmentPaths(result.current.attachments, async () => { throw new Error("boom"); }, setStatus)).rejects.toThrow("boom");
    expect(setStatus).toHaveBeenLastCalledWith(result.current.attachments[0]?.id, "staged");
  });
});

describe("FullScreenComposer — staged attachments", () => {
  beforeEach(() => {
    try {
      window.localStorage.clear();
    } catch {
      /* no-op */
    }
    let n = 0;
    (URL as unknown as { createObjectURL: unknown }).createObjectURL = vi.fn(() => `blob:mock/${++n}`);
    (URL as unknown as { revokeObjectURL: unknown }).revokeObjectURL = vi.fn();
  });

  it("offers this device and the host computer from the attach menu", () => {
    render(<AttachHarness />);
    fireEvent.click(screen.getByTestId("composer-attach"));
    expect(screen.getByTestId("composer-attach-upload")).toBeTruthy();
    expect(screen.getByTestId("composer-attach-host")).toBeTruthy();
  });

  it("routes the upload source to the file input", () => {
    render(<AttachHarness />);
    fireEvent.click(screen.getByTestId("composer-attach"));
    const files = screen.getByTestId("composer-file-input") as HTMLInputElement;
    const clickSpy = vi.spyOn(files, "click");
    fireEvent.click(screen.getByTestId("composer-attach-upload"));
    expect(clickSpy).toHaveBeenCalled();
  });

  it("shows host attachments with a host badge and their full path in the preview", () => {
    render(<AttachHarness hostPicks={[{ path: "/home/me/Vrooli/PRD.md", isDirectory: false }]} />);
    fireEvent.click(screen.getByTestId("stage-host"));
    expect(screen.getByTestId(/composer-attachment-host-badge-/)).toBeTruthy();
    fireEvent.click(screen.getByTestId(/composer-attachment-preview-/));
    expect(screen.getByTestId("composer-attachment-host-path").textContent).toBe("/home/me/Vrooli/PRD.md");
  });

  it("stages picked files into the review tray", () => {
    render(<AttachHarness />);
    expect(screen.queryByTestId("composer-attachment-tray")).toBeNull();
    const input = screen.getByTestId("composer-file-input") as HTMLInputElement;
    act(() => fireEvent.change(input, { target: { files: [pngFile("a.png")] } }));
    expect(screen.getByTestId("composer-attachment-tray")).toBeTruthy();
  });

  it("shows a warning when a file is rejected as an executable", () => {
    render(<AttachHarness />);
    const input = screen.getByTestId("composer-file-input") as HTMLInputElement;
    act(() => fireEvent.change(input, { target: { files: [new File(["MZ"], "evil.exe", { type: "application/octet-stream" })] } }));
    expect(screen.getByTestId("composer-attach-error")).toBeTruthy();
    expect(screen.queryByTestId("composer-attachment-tray")).toBeNull();
  });

  it("opens a staged image in a full-size preview", async () => {
    render(<AttachHarness />);
    const input = screen.getByTestId("composer-file-input") as HTMLInputElement;
    act(() => fireEvent.change(input, { target: { files: [pngFile("a.png")] } }));

    fireEvent.click(screen.getByTestId(/composer-attachment-preview-/));
    expect(screen.getByTestId("composer-attachment-preview")).toBeTruthy();
    expect(screen.getByTestId("composer-attachment-preview").querySelector("img")?.getAttribute("src")).toBe("blob:mock/1");

    fireEvent.click(screen.getByTestId("composer-attachment-preview.backdrop"));
    await waitFor(() => expect(screen.queryByTestId("composer-attachment-preview")).toBeNull());
  });

  it("renders a video attachment with a video element", () => {
    render(<AttachHarness />);
    const input = screen.getByTestId("composer-file-input") as HTMLInputElement;
    act(() => fireEvent.change(input, { target: { files: [videoFile("clip.mp4")] } }));
    fireEvent.click(screen.getByTestId(/composer-attachment-preview-/));
    const dialog = screen.getByTestId("composer-attachment-preview");
    expect(dialog.querySelector("video")).toBeTruthy();
  });

  it("composes ONE payload = text + resolved paths in order, then clears on ok", async () => {
    const onInput = vi.fn(() => ({ status: "sent" as const, offset: 1 }));
    const settlement = makeSettlement();
    const resolve = vi.fn(async () => ["/up/a.png", "/up/b.png"]);
    render(<AttachHarness onInput={onInput} subscribe={settlement.subscribe} resolve={resolve} />);

    fireEvent.change(screen.getByTestId("composer-input"), { target: { value: "look at these" } });
    const input = screen.getByTestId("composer-file-input") as HTMLInputElement;
    act(() => fireEvent.change(input, { target: { files: [pngFile("a.png"), pngFile("b.png")] } }));

    await act(async () => {
      fireEvent.click(screen.getByTestId("composer-send"));
    });

    expect(resolve).toHaveBeenCalledTimes(1);
    expect(onInput).toHaveBeenCalledWith("look at these /up/a.png /up/b.png", "bulk_text");

    act(() => settlement.fire(true));
    // Minimized + attachments cleared: reopen shows an empty tray.
    await waitFor(() => expect(screen.queryByTestId("full-screen-composer")).toBeNull());
    fireEvent.click(screen.getByTestId("ext-open"));
    expect(screen.queryByTestId("composer-attachment-tray")).toBeNull();
  });

  it("keeps attachments + text and shows error when upload fails", async () => {
    const onInput = vi.fn(() => ({ status: "sent" as const, offset: 1 }));
    const resolve = vi.fn(async () => {
      throw new Error("upload boom");
    });
    render(<AttachHarness onInput={onInput} resolve={resolve} />);

    fireEvent.change(screen.getByTestId("composer-input"), { target: { value: "with pic" } });
    const input = screen.getByTestId("composer-file-input") as HTMLInputElement;
    act(() => fireEvent.change(input, { target: { files: [pngFile("a.png")] } }));

    await act(async () => {
      fireEvent.click(screen.getByTestId("composer-send"));
    });

    // Nothing sent, error surfaced, attachments + text preserved.
    expect(onInput).not.toHaveBeenCalled();
    expect(screen.getByTestId("composer-error")).toBeTruthy();
    expect(screen.getByTestId("composer-attachment-tray")).toBeTruthy();
    expect((screen.getByTestId("composer-input") as HTMLTextAreaElement).value).toBe("with pic");
  });

  it("prompts to discard when minimizing with staged files", async () => {
    render(<AttachHarness />);
    const input = screen.getByTestId("composer-file-input") as HTMLInputElement;
    act(() => fireEvent.change(input, { target: { files: [pngFile("a.png")] } }));

    // Escape does NOT immediately close — it prompts.
    act(() => fireEvent.keyDown(window, { key: "Escape" }));
    expect(screen.getByTestId("composer-discard-dialog")).toBeTruthy();
    expect(screen.getByTestId("composer-discard-confirm")).toHaveAttribute("data-tone", "destructive");
    expect(screen.getByTestId("full-screen-composer")).toBeTruthy();

    // Keep editing dismisses the prompt, composer stays open.
    fireEvent.click(screen.getByTestId("composer-discard-cancel"));
    await waitFor(() => expect(screen.queryByTestId("composer-discard-dialog")).toBeNull());
    expect(screen.getByTestId("full-screen-composer")).toBeTruthy();

    // Escape with the prompt open cancels the topmost surface (the prompt),
    // never the composer underneath it.
    act(() => fireEvent.keyDown(window, { key: "Escape" }));
    expect(screen.getByTestId("composer-discard-dialog")).toBeTruthy();
    act(() => fireEvent.keyDown(window, { key: "Escape" }));
    await waitFor(() => expect(screen.queryByTestId("composer-discard-dialog")).toBeNull());
    expect(screen.getByTestId("full-screen-composer")).toBeTruthy();

    // Discard clears + closes.
    act(() => fireEvent.keyDown(window, { key: "Escape" }));
    fireEvent.click(screen.getByTestId("composer-discard-confirm"));
    await waitFor(() => expect(screen.queryByTestId("full-screen-composer")).toBeNull());
  });

  it("traps focus in the discard prompt (topmost trap wins over the drawer's)", async () => {
    render(<AttachHarness />);
    const input = screen.getByTestId("composer-file-input") as HTMLInputElement;
    act(() => fireEvent.change(input, { target: { files: [pngFile("a.png")] } }));
    act(() => fireEvent.keyDown(window, { key: "Escape" }));

    const dialog = screen.getByTestId("composer-discard-dialog");
    // Cancel is auto-focused on open.
    await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId("composer-discard-cancel")));
    // Tab from the confirm (last control) wraps inside the dialog, not into
    // the composer drawer behind it.
    screen.getByTestId("composer-discard-confirm").focus();
    fireEvent.keyDown(screen.getByTestId("composer-discard-confirm"), { key: "Tab" });
    expect(dialog.contains(document.activeElement)).toBe(true);
  });
});
