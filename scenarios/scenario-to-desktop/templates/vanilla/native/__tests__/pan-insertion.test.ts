import { beforeEach, expect, it, vi } from "vitest";
import type { BrowserWindow } from "electron";
import { installPanInsertion } from "../pan-insertion";

const mock = vi.hoisted(() => ({
    handlers: new Map<string, (event: unknown, text?: unknown) => Promise<string>>(),
    prompt: vi.fn(),
}));
vi.mock("electron", () => ({
    ipcMain: {
        handle: (name: string, handler: (event: unknown) => Promise<string>) => mock.handlers.set(name, handler),
        removeHandler: (name: string) => mock.handlers.delete(name),
    },
    dialog: { showMessageBox: mock.prompt },
}));
vi.mock("node:timers/promises", () => ({ setTimeout: () => Promise.resolve() }));

function fixture(limit = 16384) {
    const window = { minimize: vi.fn(), once: vi.fn(), isDestroyed: () => false } as unknown as BrowserWindow;
    const owner = {
        available: () => true, limit: async () => limit,
        select: vi.fn(async () => ({ id: "editor", application: "Notes", field: "Draft", expiresAt: Date.now() + 12000 })),
        release: vi.fn(async () => undefined),
        edit: vi.fn(async (_target: unknown, value: string | null) => value === null ? "undone" as const : "inserted" as const),
    };
    installPanInsertion(window, event => !!event, owner);
    const invoke = (op: string, text?: unknown, authorized = true) =>
        mock.handlers.get("native:pan-insertion:" + op)?.(authorized, text);
    return { owner, invoke };
}

beforeEach(() => mock.prompt.mockResolvedValue({ response: 1 }));

it("reviews every byte before one mutation, then requires a fresh confirmation for undo", async () => {
    const { owner, invoke } = fixture();
    const text = "a".repeat(1023) + "🙂日本語".repeat(182);
    expect(await invoke("undo")).toBe("refused");
    expect(await invoke("request", text)).toBe("inserted");
    const pages = mock.prompt.mock.calls.map(args => args.at(-1)).filter(p => p.title === "Review transcript");
    expect(pages.length).toBeGreaterThan(1);
    expect(pages.map(p => p.detail).join("")).toBe(text);
    expect(owner.edit).toHaveBeenCalledTimes(1);
    expect(owner.edit).toHaveBeenCalledWith(expect.objectContaining({ id: "editor" }), text);
    expect(await invoke("undo")).toBe("undone");
    expect(await invoke("undo")).toBe("refused");
    expect(owner.edit).toHaveBeenCalledTimes(2);
    expect(owner.edit).toHaveBeenLastCalledWith(expect.objectContaining({ id: "editor" }), null);
    expect(owner.release).toHaveBeenCalledTimes(2);
    expect(owner.select).toHaveBeenCalledTimes(2);
});

it("keeps legacy size limits, revocation and page cancellation outside the mutation boundary", async () => {
    const text = "🙂".repeat(256) + "!";
    const legacy = fixture(1024);
    expect(await legacy.invoke("request", text)).toBe("refused");
    const { owner, invoke } = fixture();
    expect(await invoke("request", text, false)).toBe("refused");
    expect(await invoke("request", text.repeat(17))).toBe("refused");
    expect(mock.prompt).not.toHaveBeenCalled();
    mock.prompt.mockResolvedValueOnce({ response: 1 }).mockResolvedValueOnce({ response: 0 });
    expect(await invoke("request", text)).toBe("cancelled");
    expect(owner.select).not.toHaveBeenCalled();
    expect(owner.edit).not.toHaveBeenCalled();
});

it("does not queue concurrent edits or arm undo after a missing acknowledgment", async () => {
    const { owner, invoke } = fixture();
    owner.edit.mockRejectedValueOnce(new Error("owner disconnected"));
    const attempt = invoke("request", "Wait.");
    expect(await invoke("request", "Wait.")).toBe("refused");
    expect(await attempt).toBe("unconfirmed");
    expect(await invoke("undo")).toBe("refused");
    expect(owner.edit).toHaveBeenCalledTimes(1);
    expect(owner.release).toHaveBeenCalledTimes(1);
});
