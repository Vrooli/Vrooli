import type { BrowserWindow, MenuItemConstructorOptions } from "electron";
import { EventEmitter } from "node:events";
import { describe, expect, it, vi } from "vitest";
import { installEditingMenu } from "../editing-menu";

const { show, popup } = vi.hoisted(() => {
    const popup = vi.fn();
    return { show: vi.fn((_items: MenuItemConstructorOptions[]) => ({ popup })), popup };
});
vi.mock("electron", () => ({ Menu: { buildFromTemplate: show } }));

function windowFixture() {
    const webContents = new EventEmitter();
    const window = { webContents, isDestroyed: () => false };
    installEditingMenu(window as unknown as BrowserWindow);
    return window;
}

describe("native editing", () => {
    it("offers only selection and copy for a read-only view", () => {
        const window = windowFixture();
        window.webContents.emit("context-menu", {}, {
            isEditable: false, editFlags: { canSelectAll: true, canCopy: false },
            get selectionText(): never { throw new Error("selection inspected"); },
        });
        expect(show).toHaveBeenLastCalledWith([{ role: "copy", enabled: false }, { role: "selectAll", enabled: true }]);
        expect(popup).toHaveBeenLastCalledWith({ window });
    });
    it("respects native editing restrictions and a cancelled event", () => {
        show.mockClear();
        const window = windowFixture();
        const params = { isEditable: true, editFlags: { canCut: false, canCopy: false, canPaste: true } };
        window.webContents.emit("context-menu", { defaultPrevented: true }, params);
        expect(show).not.toHaveBeenCalled();
        window.webContents.emit("context-menu", {}, params);
        expect(show).toHaveBeenCalledWith(expect.arrayContaining([
            { role: "cut", enabled: false }, { role: "copy", enabled: false }, { role: "paste", enabled: true },
        ]));
    });
});
